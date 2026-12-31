package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/compose"
	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/log"
	"github.com/google/uuid"
	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/callback"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	agentmodel "github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/tool"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/automation"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/internal/i18n"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gen"
	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	aiMessagePersistTimeout  = 30 * time.Second
	aiMessageRunTimeout      = 9 * time.Minute
	aiGeneratedFileDirectory = "ai/generated"
	aiGeneratedFileMaxSize   = 20 << 20
)

// errAiMessageStopped 标识用户停止或会话删除触发的生成终止。
var errAiMessageStopped = errors.New("AI message generation stopped")

// AiMessageCase 管理 AI 助手消息数据。
type AiMessageCase struct {
	*biz.BaseCase
	tx                data.Transaction
	aiMessageRepo     *data.AiMessageRepository
	aiMemoryJobRepo   *data.AiMemoryJobRepository
	aiApprovalRepo    *data.AiToolApprovalRepository
	aiSessionCase     *AiSessionCase
	aiMemoryCase      *AiMemoryCase
	baseUserCase      *BaseUserCase
	aiRuntime         *ai.Runtime
	aiPluginCase      *AiPluginCase
	aiToolCase        *AiToolCase
	aiFileCase        *AiFileCase
	automationCase    *AiAutomationCase
	aiKnowledgeEngine *ai.KnowledgeEngine
}

// NewAiMessageCase 创建 AI 助手消息业务实例。
func NewAiMessageCase(
	baseCase *biz.BaseCase,
	tx data.Transaction,
	aiMessageRepo *data.AiMessageRepository,
	aiMemoryJobRepo *data.AiMemoryJobRepository,
	aiApprovalRepo *data.AiToolApprovalRepository,
	aiSessionCase *AiSessionCase,
	aiMemoryCase *AiMemoryCase,
	baseUserCase *BaseUserCase,
	aiRuntime *ai.Runtime,
	aiKnowledgeEngine *ai.KnowledgeEngine,
	aiPluginCase *AiPluginCase,
	aiFileCase *AiFileCase,
	aiToolCase *AiToolCase,
) *AiMessageCase {
	c := &AiMessageCase{
		BaseCase:          baseCase,
		tx:                tx,
		aiMessageRepo:     aiMessageRepo,
		aiMemoryJobRepo:   aiMemoryJobRepo,
		aiApprovalRepo:    aiApprovalRepo,
		aiSessionCase:     aiSessionCase,
		aiMemoryCase:      aiMemoryCase,
		baseUserCase:      baseUserCase,
		aiRuntime:         aiRuntime,
		aiKnowledgeEngine: aiKnowledgeEngine,
		aiPluginCase:      aiPluginCase,
		aiFileCase:        aiFileCase,
		aiToolCase:        aiToolCase,
	}
	return c
}

// ListAiMessage 清理过期生成和审批后查询指定会话的消息列表。
func (c *AiMessageCase) ListAiMessage(ctx context.Context, req *basev1.ListAiMessageRequest) (*basev1.ListAiMessageResponse, error) {
	session, err := c.aiSessionCase.FindCurrentUserSessionByRawID(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	if err = c.expireAiMessageRuns(ctx, session); err != nil {
		return nil, err
	}

	query := c.aiMessageRepo.Query(ctx).AiMessage
	opts := make([]repository.QueryOption, 0, 3)
	opts = append(opts, repository.Where(query.TenantID.Eq(session.TenantID)))
	opts = append(opts, repository.Where(query.SessionID.Eq(session.ID)))
	opts = append(opts, repository.Order(query.CreatedAt.Asc(), query.ID.Asc()))
	var list []*models.AiMessage
	list, err = c.aiMessageRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}

	messages := make([]*basev1.AiMessage, 0, len(list))
	for _, item := range list {
		messages = append(messages, c.ToDTO(item))
	}
	return &basev1.ListAiMessageResponse{Messages: messages}, nil
}

// UpdateAiMessage 更新当前用户消息文本并重新生成同一轮助手输出。
func (c *AiMessageCase) UpdateAiMessage(ctx context.Context, req *basev1.UpdateAiMessageRequest) (*basev1.SendAiMessageResponse, error) {
	content := req.GetContent()
	if content == "" {
		return nil, errorsx.InvalidArgument("消息内容不能为空")
	}
	message, session, err := c.findCurrentUserMessage(ctx, req.GetSessionId(), req.GetMessageId())
	if err != nil {
		return nil, err
	}
	if session.AutomationRunID > 0 {
		return nil, errorsx.PermissionDenied("自动化结果只读，请使用继续讨论")
	}
	err = c.ensureLastAiMessage(ctx, session.TenantID, session.ID, message.ID)
	if err != nil {
		return nil, err
	}
	if message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING) || message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL) {
		return nil, errorsx.StateConflict("助手回复仍在生成中", "ai_message", strconv.Itoa(int(message.Status)), strconv.Itoa(int(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)))
	}
	return c.regenerateAiMessage(ctx, session, message, content)
}

// DeleteAiMessage 删除当前用户当前会话下的单轮消息。
func (c *AiMessageCase) DeleteAiMessage(ctx context.Context, req *basev1.DeleteAiMessageRequest) error {
	message, session, err := c.findCurrentUserMessage(ctx, req.GetSessionId(), req.GetMessageId())
	if err != nil {
		return err
	}
	if session.AutomationRunID > 0 {
		return errorsx.PermissionDenied("自动化结果只读，请删除整个结果会话")
	}
	return c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var txErr error
		if txErr = c.aiSessionCase.lockAiSession(txCtx, session); txErr != nil {
			return txErr
		}
		query := c.aiMessageRepo.Query(txCtx).AiMessage
		var result gen.ResultInfo
		result, txErr = query.WithContext(txCtx).Where(query.TenantID.Eq(message.TenantID), query.ID.Eq(message.ID), query.Status.Neq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING))).Delete()
		if txErr != nil {
			return txErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("正在执行的消息不能删除")
		}
		events := c.aiMessageRepo.Query(txCtx).AiMessageEvent
		_, txErr = events.WithContext(txCtx).Where(events.TenantID.Eq(session.TenantID), events.SessionID.Eq(session.ID), events.MessageID.Eq(message.ID), events.UserID.Eq(session.UserID)).Delete()
		if txErr != nil {
			return txErr
		}
		approval := c.aiApprovalRepo.Query(txCtx).AiToolApproval
		_, txErr = approval.WithContext(txCtx).Where(approval.MessageID.Eq(message.ID), approval.Status.Eq(aiRunPending)).UpdateSimple(approval.Status.Value(aiRunRejected), approval.CheckpointData.Value([]byte{}))
		return txErr
	})
}

// SendAiMessage 发送用户消息并生成 AI 助手回复。
func (c *AiMessageCase) SendAiMessage(ctx context.Context, req *basev1.SendAiMessageRequest) (*basev1.SendAiMessageResponse, error) {
	session, message, content, attachments, aiAttachments, history, userName, err := c.prepareNewAiMessage(ctx, req)
	if err != nil {
		return nil, err
	}

	ctx, _, err = c.startAiMessageEvents(ctx, session, message, nil)
	if err != nil {
		return nil, err
	}
	callback.EmitActivity(ctx, callback.Activity{ID: "reasoning:0", Phase: "reasoning", Status: "running"})
	startAt := time.Now()
	input := ai.ParseInputContent(message.InputContent)
	var reply *ai.Response
	reply, err = c.generateAiReply(ctx, session, message.ID, userName, content, input, req.GetAction(), attachments, aiAttachments, history, nil)
	finishAt := time.Now()
	durationMs := durationMilliseconds(startAt, finishAt)
	firstTokenMs := durationMs
	if err != nil {
		log.Error(fmt.Sprintf("AI message generation failed: %v", err))
		failedReply := c.buildAiFailedReply(ctx, reply, err, input.ProviderName, input.ModelName)
		err = c.finishAiMessage(ctx, session, message, failedReply, firstTokenMs, durationMs, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED))
		if err != nil {
			return nil, err
		}
		return &basev1.SendAiMessageResponse{
			Messages: []*basev1.AiMessage{c.ToDTO(message)},
			Session:  c.aiSessionCase.ToDTO(session),
		}, nil
	}

	if err = c.finishAiMessage(ctx, session, message, reply, firstTokenMs, durationMs, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err != nil {
		return nil, err
	}
	return &basev1.SendAiMessageResponse{
		Messages: []*basev1.AiMessage{c.ToDTO(message)},
		Session:  c.aiSessionCase.ToDTO(session),
	}, nil
}

// StreamAiMessage 发送用户消息并流式返回单助手回复。
func (c *AiMessageCase) StreamAiMessage(ctx context.Context, req *basev1.SendAiMessageRequest, emitter dto.AiStreamEmitter) error {
	if emitter == nil {
		return errorsx.Internal("AI助手流式响应未初始化")
	}
	session, message, content, attachments, aiAttachments, history, userName, err := c.prepareNewAiMessage(ctx, req)
	if err != nil {
		return err
	}

	messageID := strconv.FormatInt(message.ID, 10)
	ctx, emitter, err = c.startAiMessageEvents(ctx, session, message, emitter)
	if err != nil {
		return err
	}
	callback.EmitActivity(ctx, callback.Activity{ID: "reasoning:0", Phase: "reasoning", Status: "running"})
	startAt := time.Now()
	input := ai.ParseInputContent(message.InputContent)
	answerStarted := false
	var firstTokenMs int32
	reply, runErr := c.generateAiReply(ctx, session, message.ID, userName, content, input, req.GetAction(), attachments, aiAttachments, history, func(delta string) {
		if delta == "" {
			return
		}
		if firstTokenMs == 0 {
			firstTokenMs = durationMilliseconds(startAt, time.Now())
		}
		if !answerStarted {
			answerStarted = true
			callback.EmitActivity(ctx, callback.Activity{ID: "answer", Phase: "answering", Status: "running"})
		}
		emitErr := emitter.EmitAiStream(dto.AiStreamEventDelta, dto.AiStreamPayload{
			SessionID: req.GetSessionId(),
			MessageID: messageID,
			Delta:     delta,
		})
		if emitErr != nil {
			log.Error(fmt.Sprintf("StreamAiMessage EmitDelta %v", emitErr))
		}
	})

	finishAt := time.Now()
	durationMs := durationMilliseconds(startAt, finishAt)
	if firstTokenMs == 0 && durationMs > 0 {
		firstTokenMs = durationMs
	}
	status := int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)
	if runErr != nil {
		log.Error(fmt.Sprintf("StreamAiMessage RunStream %v", runErr))
		reply = c.buildAiFailedReply(ctx, reply, runErr, input.ProviderName, input.ModelName)
		status = int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)
	}

	saveErr := c.finishAiMessage(ctx, session, message, reply, firstTokenMs, durationMs, status)
	if saveErr != nil {
		log.Error(fmt.Sprintf("StreamAiMessage SaveReply %v", saveErr))
		_ = emitter.EmitAiStream(dto.AiStreamEventError, dto.AiStreamPayload{
			SessionID: req.GetSessionId(),
			MessageID: messageID,
		})
		return nil
	}

	event := dto.AiStreamEventFinish
	if status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED) {
		event = dto.AiStreamEventError
	}
	if message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL) {
		event = dto.AiStreamEventApprovalRequired
	}
	emitErr := emitter.EmitAiStream(event, dto.AiStreamPayload{
		SessionID: req.GetSessionId(),
		MessageID: messageID,
		Messages:  []*basev1.AiMessage{c.ToDTO(message)},
		Session:   c.aiSessionCase.ToDTO(session),
	})
	if emitErr != nil {
		log.Error(fmt.Sprintf("StreamAiMessage EmitFinish %v", emitErr))
	}
	return nil
}

// RetryAiUserMessage 重试失败的 AI 助手消息。
func (c *AiMessageCase) RetryAiUserMessage(ctx context.Context, req *basev1.RetryAiUserMessageRequest) (*basev1.SendAiMessageResponse, error) {
	message, session, err := c.findCurrentUserMessage(ctx, req.GetSessionId(), req.GetMessageId())
	if err != nil {
		return nil, err
	}
	if message.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED) {
		return nil, errorsx.StateConflict("只能重试失败的消息", "ai_message", strconv.Itoa(int(message.Status)), strconv.Itoa(int(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)))
	}
	return c.regenerateAiMessage(ctx, session, message, "")
}

// RegenerateAiMessage 重新生成指定 AI 助手消息。
func (c *AiMessageCase) RegenerateAiMessage(ctx context.Context, req *basev1.RegenerateAiMessageRequest) (*basev1.SendAiMessageResponse, error) {
	message, session, err := c.findCurrentUserMessage(ctx, req.GetSessionId(), req.GetMessageId())
	if err != nil {
		return nil, err
	}
	if message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING) || message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL) {
		return nil, errorsx.StateConflict("助手回复仍在生成中", "ai_message", strconv.Itoa(int(message.Status)), strconv.Itoa(int(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)))
	}
	return c.regenerateAiMessage(ctx, session, message, "")
}

// StopAiMessage 停止当前用户正在生成的 AI 助手消息。
func (c *AiMessageCase) StopAiMessage(ctx context.Context, req *basev1.StopAiMessageRequest) (*basev1.SendAiMessageResponse, error) {
	message, session, err := c.findCurrentUserMessage(ctx, req.GetSessionId(), req.GetMessageId())
	if err != nil {
		return nil, err
	}
	if message.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING) {
		return nil, errorsx.StateConflict("消息不在生成中，无需停止", "ai_message", strconv.Itoa(int(message.Status)), strconv.Itoa(int(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)))
	}
	if execution, ok := c.aiSessionCase.aiRuns.Load(message.ID); ok {
		execution.(*dto.AiExecution).Cancel(errAiMessageStopped)
	} else if err = c.stopGeneratingAiMessage(ctx, session, message); err != nil {
		return nil, err
	}
	return &basev1.SendAiMessageResponse{
		Messages: []*basev1.AiMessage{c.ToDTO(message)},
		Session:  c.aiSessionCase.ToDTO(session),
	}, nil
}

// stopGeneratingAiMessage 在进程内找不到运行时按生成版本直接终止消息并过期未完成运行。
func (c *AiMessageCase) stopGeneratingAiMessage(ctx context.Context, session *models.AiSession, message *models.AiMessage) error {
	var updated *models.AiMessage
	var err error
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err = c.aiSessionCase.lockAiSession(txCtx, session); err != nil {
			return err
		}
		previous := ai.ParseOutputContent(message.OutputContent)
		output := ai.MarshalReplyContent(&ai.Response{Content: c.aiRuntime.LocalizeMessage(txCtx, "system.ai.chat.error.generation_stopped", nil, "The generation was stopped before completion."), Fallback: true, BlocksJSON: ai.AppendReplyBlocks(previous.BlocksJSON, dto.AiReplyErrorBlock{Type: "reply_error", Code: "REPLY_STOPPED"})})
		query := c.aiMessageRepo.Query(txCtx).AiMessage
		var result gen.ResultInfo
		result, err = query.WithContext(txCtx).
			Where(query.TenantID.Eq(session.TenantID), query.ID.Eq(message.ID), query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)), query.UpdatedAt.Eq(message.UpdatedAt)).
			UpdateSimple(query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)), query.OutputContent.Value(output))
		if err != nil {
			return err
		}
		if result.RowsAffected == 1 {
			approval := c.aiApprovalRepo.Query(txCtx).AiToolApproval
			runs := approval.WithContext(txCtx).Where(approval.TenantID.Eq(session.TenantID), approval.SessionID.Eq(session.ID), approval.UserID.Eq(session.UserID), approval.MessageID.Eq(message.ID), approval.Status.In(aiRunRunning, aiRunPending))
			_, err = runs.UpdateSimple(approval.Status.Value(aiRunExpired), approval.CheckpointData.Value([]byte{}))
			if err != nil {
				return err
			}
		}
		// 已并发进入终态时不重复置失败，统一回读最新消息作为响应快照。
		updated, err = c.aiMessageRepo.FindByID(txCtx, message.ID)
		return err
	})
	if err != nil {
		return err
	}
	if updated != nil {
		*message = *updated
	}
	return nil
}

// ToDTO 转换消息模型到接口对象。
func (c *AiMessageCase) ToDTO(model *models.AiMessage) *basev1.AiMessage {
	if model == nil {
		return nil
	}

	return toAiMessageDTO(model)
}

// prepareNewAiMessage 清理过期生成和审批，校验请求并创建新一轮消息记录。
func (c *AiMessageCase) prepareNewAiMessage(ctx context.Context, req *basev1.SendAiMessageRequest) (*models.AiSession, *models.AiMessage, string, []*basev1.AiAttachment, []ai.Attachment, []ai.Message, string, error) {
	session, err := c.aiSessionCase.FindCurrentUserSessionByRawID(ctx, req.GetSessionId())
	if err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}
	if session.AutomationRunID > 0 && automation.ExecutionFromContext(ctx).RunID != session.AutomationRunID {
		return nil, nil, "", nil, nil, nil, "", errorsx.PermissionDenied("自动化结果只读，请使用继续讨论")
	}
	if err = c.expireAiMessageRuns(ctx, session); err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}

	content := req.GetContent()
	action := req.GetAction()
	attachments := ai.NormalizeAttachments(req.GetAttachments())
	if content == "" && len(attachments) == 0 && action == nil {
		return nil, nil, "", nil, nil, nil, "", errorsx.InvalidArgument("消息内容不能为空")
	}
	_, err = c.ensureAiActionCurrent(ctx, session, action)
	if err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}
	var aiAttachments []ai.Attachment
	aiAttachments, err = c.buildAiAttachments(attachments)
	if err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}
	var userName string
	userName, err = c.baseUserCase.FindUserNameByID(ctx, session.UserID)
	if err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}
	var history []ai.Message
	history, err = c.buildHistory(ctx, session.TenantID, session.ID)
	if err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}
	selection := agentmodel.ModelOption{}
	if c.aiRuntime != nil {
		selection, err = c.aiRuntime.SelectModel(req.GetProviderId(), req.GetModelName())
		if err != nil {
			return nil, nil, "", nil, nil, nil, "", errorsx.InvalidArgument("AI供应商或模型选择无效").WithCause(err)
		}
	} else if req.GetProviderId() != 0 || req.GetModelName() != "" {
		return nil, nil, "", nil, nil, nil, "", errorsx.InvalidArgument("AI供应商或模型选择无效")
	}

	inputContent := ai.InputContentPayload{
		Kind:             ai.KindText,
		Content:          ai.BuildUserContent(content, attachments, c.localizedAttachmentPrompt(ctx)),
		ProviderID:       selection.ProviderID,
		ProviderName:     selection.ProviderName,
		ModelName:        selection.ModelName,
		KnowledgeBaseIDs: req.GetKnowledgeBaseIds(),
	}
	if req.GetShortcutKey() != "" {
		var prompt string
		prompt, err = c.aiToolCase.resolveShortcutPrompt(ctx, session.Terminal, req)
		if err != nil {
			return nil, nil, "", nil, nil, nil, "", err
		}
		if prompt != "" {
			inputContent.ShortcutPrompt = &prompt
		}
	}
	if c.aiRuntime != nil && action != nil && c.aiRuntime.IsFixedFlowEntryAction(session.Terminal, action.GetFlow(), action.GetType()) {
		inputContent.FixedFlow = true
	}
	message := &models.AiMessage{
		TenantID:      session.TenantID,
		SessionID:     session.ID,
		UserID:        session.UserID,
		OutputContent: ai.MarshalEmptyOutputContent(),
		Attachments:   ai.MarshalAttachments(attachments),
		Tools:         "[]",
		Token:         ai.MarshalTokenUsage(ai.TokenUsage{}),
		FirstTokenMs:  0,
		DurationMs:    0,
		Status:        int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING),
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var txErr error
		if txErr = c.aiSessionCase.lockAiSession(txCtx, session); txErr != nil {
			return txErr
		}
		if txErr = c.ensureAiSessionIdle(txCtx, session.TenantID, session.ID); txErr != nil {
			return txErr
		}
		if strings.HasPrefix(action.GetFlow(), ai.ManagedShortcutFlowPrefix) {
			inputContent.ShortcutResult, txErr = c.ensureAiActionCurrent(txCtx, session, action)
			if txErr != nil {
				return txErr
			}
			inputContent.ShortcutAction = &basev1.AiAction{Flow: action.GetFlow(), Step: action.GetStep(), Type: action.GetType()}
		}
		message.InputContent = ai.MarshalInputContentPayload(inputContent)
		message.CreatedAt = time.Now().Truncate(time.Millisecond)
		if txErr = c.aiMessageRepo.Create(txCtx, message); txErr != nil {
			return txErr
		}
		// 以实际落库的时间为生成版本，避免数据库精度转换造成失配。
		message, txErr = c.aiMessageRepo.FindByID(txCtx, message.ID)
		if txErr != nil {
			return txErr
		}
		defaultSummary := c.aiRuntime.LocalizeMessage(ctx, "base.ai.session.default_summary", nil, "New conversation")
		attachmentSummary := c.aiRuntime.LocalizeMessage(ctx, "base.ai.session.attachment_summary", map[string]any{"Count": len(attachments)}, fmt.Sprintf("%d attachment(s)", len(attachments)))
		summary := ai.BuildDynamicSummary(content, attachments, defaultSummary, attachmentSummary)
		return c.aiSessionCase.UpdateSessionSummary(txCtx, session, summary)
	})
	if err != nil {
		return nil, nil, "", nil, nil, nil, "", err
	}
	if inputContent.ShortcutPrompt != nil {
		content = inputContent.ModelContent()
	}
	return session, message, content, attachments, aiAttachments, history, userName, nil
}

// ensureAiSessionIdle 确认会话没有正在生成或等待确认的消息，调用方须持有会话锁。
func (c *AiMessageCase) ensureAiSessionIdle(ctx context.Context, tenantID int64, sessionID int64) error {
	query := c.aiMessageRepo.Query(ctx).AiMessage
	active, err := query.WithContext(ctx).Where(query.TenantID.Eq(tenantID), query.SessionID.Eq(sessionID), query.Status.In(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING), int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL))).Count()
	if err != nil {
		return err
	}
	if active > 0 {
		return errorsx.Conflict("请先等待当前回复完成或处理待确认操作")
	}
	return nil
}

// buildHistory 构造问答历史上下文。
func (c *AiMessageCase) buildHistory(ctx context.Context, tenantID int64, sessionID int64) ([]ai.Message, error) {
	query := c.aiMessageRepo.Query(ctx).AiMessage
	opts := make([]repository.QueryOption, 0, 5)
	opts = append(opts, repository.Where(query.TenantID.Eq(tenantID)))
	opts = append(opts, repository.Where(query.SessionID.Eq(sessionID)))
	opts = append(opts, repository.Where(query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS))))
	opts = append(opts, repository.Order(query.CreatedAt.Desc(), query.ID.Desc()))
	list, err := c.aiMessageRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	history := buildHistoryFromMessages(list)
	c.fillLatestHistoryImageBytes(ctx, history)
	return history, nil
}

// regenerateAiMessage 仅普通提问允许编辑，快捷提问重试时始终沿用发送时的快照。
func (c *AiMessageCase) regenerateAiMessage(ctx context.Context, session *models.AiSession, message *models.AiMessage, editedContent string) (*basev1.SendAiMessageResponse, error) {
	if session.AutomationRunID > 0 {
		return nil, errorsx.PermissionDenied("自动化结果只读，请使用运行一次")
	}
	output := ai.ParseOutputContent(message.OutputContent)
	if !canRegenerateAiApproval(output.BlocksJSON) {
		return nil, errorsx.Conflict("原请求已确认过操作，请核对结果后发送新的请求")
	}
	attachments := ai.ParseAttachments(message.Attachments)
	input := ai.ParseInputContent(message.InputContent)
	if editedContent != "" {
		if input.ShortcutPrompt != nil || input.ShortcutAction != nil || input.FixedFlow {
			return nil, errorsx.Conflict("快捷提问发送后不能编辑")
		}
		input.Content = editedContent
	}
	if input.ShortcutAction == nil {
		legacyShortcut := strings.HasPrefix(output.Flow, ai.ManagedShortcutFlowPrefix)
		if !legacyShortcut && message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED) {
			legacyShortcut = slices.ContainsFunc(ai.ParseTools(message.Tools), func(tool ai.ToolUsage) bool {
				return strings.HasPrefix(tool.CallID, ai.ShortcutToolCallPrefix)
			})
		}
		if legacyShortcut {
			return nil, errorsx.Conflict("快捷入口缺少原始动作，请从快捷入口重新运行")
		}
	}

	var err error
	var aiAttachments []ai.Attachment
	aiAttachments, err = c.buildAiAttachments(attachments)
	if err != nil {
		return nil, err
	}
	var userName string
	userName, err = c.baseUserCase.FindUserNameByID(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	var history []ai.Message
	history, err = c.buildHistoryBeforeMessage(ctx, session.TenantID, session.ID, message)
	if err != nil {
		return nil, err
	}

	content := input.ModelContent()
	input.Content = ai.BuildUserContent(input.Content, attachments, c.localizedAttachmentPrompt(ctx))
	if err = c.markAiMessageGenerating(ctx, session, message, input); err != nil {
		return nil, err
	}
	ctx, _, err = c.startAiMessageEvents(ctx, session, message, nil)
	if err != nil {
		return nil, err
	}
	callback.EmitActivity(ctx, callback.Activity{ID: "reasoning:0", Phase: "reasoning", Status: "running"})
	startAt := time.Now()
	var reply *ai.Response
	reply, err = c.generateAiReply(ctx, session, message.ID, userName, content, input, nil, attachments, aiAttachments, history, nil)
	finishAt := time.Now()
	durationMs := durationMilliseconds(startAt, finishAt)
	firstTokenMs := durationMs
	status := int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)
	if err != nil {
		reply = c.buildAiFailedReply(ctx, reply, err, input.ProviderName, input.ModelName)
		status = int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)
	}
	err = c.finishAiMessage(ctx, session, message, reply, firstTokenMs, durationMs, status)
	if err != nil {
		return nil, err
	}
	return &basev1.SendAiMessageResponse{
		Messages: []*basev1.AiMessage{c.ToDTO(message)},
		Session:  c.aiSessionCase.ToDTO(session),
	}, nil
}

// buildAiAttachments 读取附件内容，构造 AI 助手输入附件。
func (c *AiMessageCase) buildAiAttachments(attachments []*basev1.AiAttachment) ([]ai.Attachment, error) {
	if len(attachments) == 0 {
		return []ai.Attachment{}, nil
	}
	ossClient := c.OSS
	result := make([]ai.Attachment, 0, len(attachments))
	if ossClient == nil {
		for _, item := range attachments {
			if item == nil {
				continue
			}
			result = append(result, ai.Attachment{
				Name:     item.GetName(),
				Size:     item.GetSize(),
				URL:      item.GetUrl(),
				MIMEType: ai.DetectAttachmentMIME(item.GetName(), item.GetMimeType()),
			})
		}
		return result, nil
	}
	for _, item := range attachments {
		if item == nil {
			continue
		}
		next := ai.Attachment{
			Name:     item.GetName(),
			Size:     item.GetSize(),
			URL:      item.GetUrl(),
			MIMEType: ai.DetectAttachmentMIME(item.GetName(), item.GetMimeType()),
		}
		if next.URL != "" {
			// 前端回传的是带 /data 前缀的浏览器访问路径，先转换为 OSS 对象路径再读取，避免根目录重复拼接。
			objectPath, err := objectFilePath(next.URL)
			if err != nil {
				return nil, err
			}
			var fileBytes []byte
			fileBytes, err = ossClient.GetFileByte(objectPath)
			if err != nil {
				return nil, errorsx.Internal("读取 AI 助手附件失败").WithCause(err)
			}
			next.Content = ai.ExtractAttachmentText(fileBytes, next.MIMEType)
			next.Bytes = fileBytes
		}
		result = append(result, next)
	}
	return result, nil
}

// buildHistoryBeforeMessage 构造指定消息之前的上下文。
func (c *AiMessageCase) buildHistoryBeforeMessage(ctx context.Context, tenantID int64, sessionID int64, message *models.AiMessage) ([]ai.Message, error) {
	query := c.aiMessageRepo.Query(ctx).AiMessage
	opts := make([]repository.QueryOption, 0, 7)
	opts = append(opts, repository.Where(query.TenantID.Eq(tenantID)))
	opts = append(opts, repository.Where(query.SessionID.Eq(sessionID)))
	opts = append(opts, repository.Where(query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS))))
	opts = append(opts, repository.Where(query.ID.Lt(message.ID)))
	opts = append(opts, repository.Order(query.CreatedAt.Desc(), query.ID.Desc()))
	list, err := c.aiMessageRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	history := buildHistoryFromMessages(list)
	c.fillLatestHistoryImageBytes(ctx, history)
	return history, nil
}

// generateAiReply 根据已保存的输入与当前动作生成 AI 助手回复。
func (c *AiMessageCase) generateAiReply(
	ctx context.Context,
	session *models.AiSession,
	messageID int64,
	userName string,
	content string,
	storedInput ai.InputContentPayload,
	action *basev1.AiAction,
	attachments []*basev1.AiAttachment,
	aiAttachments []ai.Attachment,
	history []ai.Message,
	onDelta func(string),
) (*ai.Response, error) {
	providerID, providerName, modelName := storedInput.ProviderID, storedInput.ProviderName, storedInput.ModelName
	knowledgeBaseIDs := storedInput.KnowledgeBaseIDs
	var err error
	if storedInput.ShortcutAction != nil {
		input := ai.RuntimeInput{
			Terminal: ai.NormalizeTerminalString(session.Terminal), UserName: userName,
			SessionTitle: session.Title, SessionID: strconv.FormatInt(session.ID, 10),
			ProviderID: providerID, ModelName: modelName, Content: content,
			History: history, Attachments: aiAttachments,
		}
		if c.aiMemoryCase != nil {
			input.LongTermMemory, err = c.aiMemoryCase.BuildMemoryContext(ctx, content, 0)
			if err != nil {
				return nil, err
			}
		}
		var reply *ai.Response
		reply, err = c.runManagedShortcut(ctx, session, input, storedInput.ShortcutAction, storedInput.ShortcutResult)
		if err != nil {
			return reply, err
		}
		if onDelta != nil && reply.Content != "" {
			onDelta(reply.Content)
		}
		return reply, nil
	}
	var flowReply *ai.Response
	var handled bool
	if c.aiRuntime != nil {
		flowReply, handled, err = c.aiRuntime.GenerateFixedFlowReply(ctx, session.Terminal, content, action)
	}
	if handled {
		// 移动端闭环流程由本地 flow 直接生成结构化回复，先透出正文让前端有流式反馈。
		if err == nil && flowReply != nil && flowReply.Content != "" && onDelta != nil {
			onDelta(flowReply.Content)
		}
		return flowReply, err
	}
	if c.aiRuntime != nil {
		input := ai.RuntimeInput{
			Terminal:     ai.NormalizeTerminalString(session.Terminal),
			UserName:     userName,
			SessionTitle: session.Title,
			SessionID:    strconv.FormatInt(session.ID, 10),
			ProviderID:   providerID,
			ModelName:    modelName,
			Summary:      session.Summary,
			Content:      content,
			History:      history,
			Attachments:  aiAttachments,
		}
		if c.aiMemoryCase != nil {
			input.LongTermMemory, err = c.aiMemoryCase.BuildMemoryContext(ctx, content, 0)
			if err != nil {
				return nil, err
			}
		}
		input.ContextSummary, err = c.loadAiContextSummary(ctx, session)
		if err != nil {
			return nil, err
		}
		if execution, ok := ctx.Value(aiExecutionContextKey{}).(*dto.AiExecution); ok {
			input.SaveContextSummary = func(summaryCtx context.Context, summary agent.ContextSummary) error {
				execution.Mutex.Lock()
				defer execution.Mutex.Unlock()
				return c.recordAiMessageEvent(summaryCtx, execution, "context_summary", summary)
			}
		}
		var knowledgeSources []dto.AiKnowledgeSource
		if len(knowledgeBaseIDs) > 0 {
			retrieveCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			input.KnowledgeContext, knowledgeSources, err = c.aiKnowledgeEngine.Retrieve(retrieveCtx, knowledgeBaseIDs, content, session.AutomationRunID > 0)
			cancel()
			if err != nil {
				return nil, err
			}
		}
		var response *ai.Response
		response, err = c.runAiRuntime(ctx, session, messageID, input, onDelta)
		if err == nil && len(knowledgeSources) > 0 {
			response.BlocksJSON = ai.AppendReplyBlocks(response.BlocksJSON, dto.AiKnowledgeSourcesBlock{Type: "knowledge_sources", Sources: knowledgeSources})
		}
		return response, err
	}
	err = errorsx.Internal("AI助手运行时未初始化")
	return c.buildAiFallbackResponse(ctx, content, attachments, err, providerName, modelName), err
}

// buildAiFailedReply 构造可展示和可排障的助手异常回复。
func (c *AiMessageCase) buildAiFailedReply(ctx context.Context, reply *ai.Response, cause error, providerName string, modelName string) *ai.Response {
	failedReply := reply
	if failedReply == nil {
		failedReply = c.buildAiFallbackResponse(ctx, "", nil, cause, providerName, modelName)
	}
	if failedReply.Content == "" {
		fallback := c.buildAiFallbackResponse(ctx, "", nil, cause, providerName, modelName)
		failedReply.Content = fallback.Content
		if failedReply.Model == "" {
			failedReply.Model = fallback.Model
		}
	}
	// 优先保留上游已记录的真实错误摘要，仅在完全缺失时兜底通用文案。
	reason := failedReply.FallbackReason
	if !errors.Is(cause, middleware.ErrToolOutcomeUnknown) && (errors.Is(cause, errAiMessageStopped) || errors.Is(cause, context.Canceled)) {
		// 主动停止或执行中断不透出底层取消细节，正文与详情统一使用可读文案。
		reason = c.aiRuntime.LocalizeMessage(ctx, "system.ai.chat.error.generation_stopped", nil, "The generation was stopped before completion.")
		failedReply.Content = reason
	} else if reason == "" && cause != nil {
		reason = truncateAiErrorDetail(cause.Error())
	}
	if reason == "" {
		reason = i18n.EncodeMessage("system.ai.chat.error.details_unavailable", nil)
	}
	blocks := failedReply.BlocksJSON
	if code := aiReplyErrorCode(cause); code != "" {
		blocks = ai.AppendReplyBlocks(blocks, dto.AiReplyErrorBlock{Type: "reply_error", Code: code})
	}
	return &ai.Response{
		Content:        failedReply.Content,
		Token:          failedReply.Token,
		Tools:          failedReply.Tools,
		Source:         "fallback",
		Model:          failedReply.Model,
		Fallback:       true,
		FallbackReason: reason,
		BlocksJSON:     blocks,
	}
}

// buildAiFallbackResponse 构造 AI 助手降级回复。
func (c *AiMessageCase) buildAiFallbackResponse(
	ctx context.Context,
	content string,
	attachments []*basev1.AiAttachment,
	err error,
	providerName string,
	modelName string,
) *ai.Response {
	fallbackReason := ""
	if err != nil {
		// 错误详情落真实摘要供「错误详情」排障，截断防止整段堆栈入库。
		fallbackReason = truncateAiErrorDetail(err.Error())
	}
	modelLabel := ""
	if c != nil && c.aiRuntime != nil {
		modelLabel = c.aiRuntime.SelectedModelName(0, "")
	}
	if providerName != "" && modelName != "" {
		modelLabel = providerName + " / " + modelName
	}
	return &ai.Response{
		Content: ai.BuildFallbackReply(content, attachments, func(key string, args map[string]any, fallback string) string {
			if c == nil || c.aiRuntime == nil {
				return fallback
			}
			return c.aiRuntime.LocalizeMessage(ctx, key, args, fallback)
		}),
		Token:          ai.TokenUsage{},
		Tools:          []ai.ToolUsage{},
		Source:         "fallback",
		Model:          modelLabel,
		Fallback:       true,
		FallbackReason: fallbackReason,
	}
}

// finishAiMessage 在客户端断开后按本轮生成版本回填结果，拒绝过期请求覆盖新状态。
func (c *AiMessageCase) finishAiMessage(
	ctx context.Context,
	session *models.AiSession,
	message *models.AiMessage,
	reply *ai.Response,
	firstTokenMs int32,
	durationMs int32,
	status int32,
) error {
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), aiMessagePersistTimeout)
	defer cancel()
	if execution, ok := ctx.Value(aiExecutionContextKey{}).(*dto.AiExecution); ok {
		execution.Mutex.Lock()
		defer execution.Mutex.Unlock()
		defer execution.Cancel(nil)
		defer c.aiSessionCase.aiRuns.Delete(execution.Message.ID)
	}
	if reply != nil && reply.Approval != nil {
		status = int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL)
	}
	injectAiActionState(reply, message.ID)
	c.persistGeneratedToolFiles(ctx, message.TenantID, reply, ai.ParseAttachments(message.Attachments))
	outputContent := ai.MarshalReplyContent(reply)
	tools := ai.MarshalTools(nil)
	token := ai.MarshalTokenUsage(ai.TokenUsage{})
	attachmentsJSON := ""
	if reply != nil {
		tools = ai.MarshalTools(reply.Tools)
		token = ai.MarshalTokenUsage(reply.Token)
		if len(reply.Attachments) > 0 {
			// 生成附件追加在用户输入附件之后，保持同一条消息内附件完整可见。
			attachmentsJSON = ai.MarshalAttachments(slices.Concat(ai.ParseAttachments(message.Attachments), reply.Attachments))
		}
	}
	var updated *models.AiMessage
	err := c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var updateErr error
		if execution := automation.ExecutionFromContext(txCtx); execution.RunID > 0 {
			if updateErr = c.automationCase.lockAutomationExecution(txCtx, execution, reply != nil && reply.Approval != nil); updateErr != nil {
				return updateErr
			}
		}
		if updateErr = c.aiSessionCase.lockAiSession(txCtx, session); updateErr != nil {
			return updateErr
		}
		query := c.aiMessageRepo.Query(txCtx).AiMessage
		// 助手回复默认不改写附件列，避免覆盖用户发送消息时记录的输入附件。
		columns := []field.AssignExpr{
			query.OutputContent.Value(outputContent),
			query.Tools.Value(tools),
			query.Token.Value(token),
			query.FirstTokenMs.Value(firstTokenMs),
			query.DurationMs.Value(durationMs),
			query.Status.Value(status),
		}
		if attachmentsJSON != "" {
			columns = append(columns, query.Attachments.Value(attachmentsJSON))
		}
		var result gen.ResultInfo
		result, updateErr = query.WithContext(txCtx).
			Where(query.TenantID.Eq(message.TenantID), query.ID.Eq(message.ID), query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)), query.UpdatedAt.Eq(message.UpdatedAt)).
			UpdateSimple(columns...)
		if updateErr != nil {
			return updateErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("消息状态已变化，请刷新后重试")
		}
		if updateErr = c.aiSessionCase.RefreshSessionUpdatedAt(txCtx, session); updateErr != nil {
			return updateErr
		}
		updated, updateErr = c.aiMessageRepo.FindByID(txCtx, message.ID)
		if updateErr != nil {
			return updateErr
		}
		if updateErr = c.finishAiMessageEvent(txCtx, session, updated); updateErr != nil {
			return updateErr
		}
		return c.createAiMemoryJob(txCtx, session, updated)
	})
	if err != nil {
		return err
	}
	*message = *updated
	return nil
}

// generatedFileExtensions 表示允许转存的工具产物文档扩展名。
var generatedFileExtensions = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true,
	".ppt": true, ".pptx": true, ".csv": true, ".txt": true, ".md": true,
	".zip": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true,
}

// generatedFileURLPattern 匹配工具输出中的文件链接文本。
var generatedFileURLPattern = regexp.MustCompile(`https?://[^\s"'<>\\]+`)

// persistGeneratedToolFiles 识别工具输出中的文档产物并转存为系统持久文件。
// 外部转换服务的签名链接存在有效期，回复落库前把产物拉取到对象存储并登记为生成文件；
// 结构化产物转存失败时移除正文中的临时链接并提示未登记，不阻断回复落库。
// existing 为消息上已有的附件（含历史审批轮次），用于按名称和体积跨轮去重。
func (c *AiMessageCase) persistGeneratedToolFiles(ctx context.Context, tenantID int64, reply *ai.Response, existing []*basev1.AiAttachment) {
	if reply == nil || len(reply.Tools) == 0 || c.aiFileCase == nil || c.OSS == nil {
		return
	}
	stored := make(map[string]string, len(existing))
	for _, item := range existing {
		if item == nil {
			continue
		}
		stored[item.GetName()+"|"+strconv.FormatInt(item.GetSize(), 10)] = item.GetUrl()
	}
	for _, product := range collectGeneratedProducts(reply.Tools) {
		rawURL := product.downloadURL
		var content []byte
		var err error
		if product.objectPath != "" {
			content, err = c.OSS.GetFileByte(product.objectPath)
		} else {
			content, err = fetchGeneratedFile(ctx, rawURL)
		}
		if err != nil {
			reportGeneratedFileFailure(reply, product, "拉取", err)
			continue
		}
		// 搜索结果等文本页面会被裸链接兜底误采，网页内容不作为生成文件归档。
		if sniffed := http.DetectContentType(content); strings.HasPrefix(sniffed, "text/html") {
			reportGeneratedFileFailure(reply, product, "校验", fmt.Errorf("链接返回网页而非文件"))
			continue
		}
		fileName := product.filename
		extension := strings.ToLower(path.Ext(fileName))
		// 审批恢复会把历史工具输出合并回本轮，同名同体积产物只登记一次。
		duplicateKey := fileName + "|" + strconv.FormatInt(int64(len(content)), 10)
		if persistentURL := stored[duplicateKey]; persistentURL != "" {
			if rawURL != "" {
				reply.Content = replaceGeneratedFileURL(reply.Content, rawURL, persistentURL)
			}
			continue
		}
		mimeType := http.DetectContentType(content)
		// 检测结果可能是通用二进制类型，按扩展名兜底修正为更准确的文档 MIME。
		if inferred := mime.TypeByExtension(extension); inferred != "" {
			mimeType = inferred
		}
		directory := path.Join(aiGeneratedFileDirectory, time.Now().Format("2006/01/02"))
		storedName := fmt.Sprintf("%d%s", id.GenSnowflakeID(), extension)
		if _, err = c.OSS.UploadByByte(storedName, directory, content); err != nil {
			reportGeneratedFileFailure(reply, product, "转存", err)
			continue
		}
		objectPath := path.Join(directory, storedName)
		hash := sha256.Sum256(content)
		if err = c.aiFileCase.RegisterGeneratedFile(ctx, &models.AiFile{
			TenantID:    tenantID,
			FileName:    fileName,
			Extension:   strings.TrimPrefix(extension, "."),
			MimeType:    mimeType,
			Size:        int64(len(content)),
			LinkURL:     objectPath,
			ContentHash: hex.EncodeToString(hash[:]),
		}); err != nil {
			reportGeneratedFileFailure(reply, product, "登记", err)
			continue
		}
		persistentURL := publicFileURL(objectPath)
		reply.Attachments = append(reply.Attachments, &basev1.AiAttachment{
			Id:       id.NewGUIDv7NoHyphen(),
			Name:     fileName,
			Size:     int64(len(content)),
			Url:      persistentURL,
			MimeType: mimeType,
		})
		stored[duplicateKey] = persistentURL
		// 正文里的临时签名链接一并替换为持久地址，避免过期后无法访问。
		if rawURL != "" {
			reply.Content = replaceGeneratedFileURL(reply.Content, rawURL, persistentURL)
		}
	}
}

// generatedProduct 表示工具输出的单个文件产物。
type generatedProduct struct {
	structured  bool
	downloadURL string
	objectPath  string
	filename    string
	expiresAt   string
}

// ensureAiActionCurrent 校验流程动作的来源，并返回快捷流程在服务端保存的上一步结果。
func (c *AiMessageCase) ensureAiActionCurrent(ctx context.Context, session *models.AiSession, action *basev1.AiAction) (string, error) {
	managed := strings.HasPrefix(action.GetFlow(), ai.ManagedShortcutFlowPrefix)
	if action.GetType() == "" && !managed {
		return "", nil
	}
	var err error
	if managed {
		if _, err = c.aiToolCase.findManagedShortcut(ctx, session, action); err != nil {
			return "", err
		}
	}
	if action.GetSourceMessageId() == "" && action.GetActionId() == "" && action.GetFlowVersion() == 0 {
		if managed && action.GetType() == "shortcut_start" && action.GetStep() == "start" {
			return "", nil
		}
		if c.aiRuntime != nil && c.aiRuntime.IsFixedFlowEntryAction(session.Terminal, action.GetFlow(), action.GetType()) {
			return "", nil
		}
		return "", aiExpiredActionError("", "")
	}
	var sourceMessageID int64
	sourceMessageID, err = strconv.ParseInt(action.GetSourceMessageId(), 10, 64)
	if err != nil || sourceMessageID <= 0 {
		return "", aiExpiredActionError(action.GetSourceMessageId(), "")
	}
	if action.GetActionId() == "" || action.GetFlowVersion() != sourceMessageID {
		return "", aiExpiredActionError(action.GetSourceMessageId(), strconv.FormatInt(sourceMessageID, 10))
	}
	var message *models.AiMessage
	message, err = c.findLatestAiMessage(ctx, session.TenantID, session.ID, session.UserID)
	if err != nil {
		return "", err
	}
	if message.ID != sourceMessageID {
		return "", aiExpiredActionError(action.GetSourceMessageId(), strconv.FormatInt(message.ID, 10))
	}
	if message.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS) {
		return "", aiExpiredActionError(action.GetSourceMessageId(), strconv.Itoa(int(message.Status)))
	}
	outputContent := ai.ParseOutputContent(message.OutputContent)
	if !aiBlocksContainAction(outputContent.BlocksJSON, action) {
		return "", aiExpiredActionError(action.GetActionId(), "latest")
	}
	if managed {
		if outputContent.FlowResult == nil {
			return "", errorsx.Conflict("该快捷流程缺少继续所需的结果，请从快捷入口重新运行")
		}
		return *outputContent.FlowResult, nil
	}
	return "", nil
}

// findLatestAiMessage 查询会话中最后一轮消息。
func (c *AiMessageCase) findLatestAiMessage(ctx context.Context, tenantID int64, sessionID int64, userID int64) (*models.AiMessage, error) {
	query := c.aiMessageRepo.Query(ctx).AiMessage
	opts := make([]repository.QueryOption, 0, 5)
	opts = append(opts, repository.Where(query.TenantID.Eq(tenantID)))
	opts = append(opts, repository.Where(query.SessionID.Eq(sessionID)))
	opts = append(opts, repository.Where(query.UserID.Eq(userID)))
	opts = append(opts, repository.Order(query.CreatedAt.Desc(), query.ID.Desc()))
	opts = append(opts, repository.Limit(1))
	message, err := c.aiMessageRepo.Find(ctx, opts...)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, aiExpiredActionError("", "")
		}
		return nil, err
	}
	return message, nil
}

// markAiMessageGenerating 在会话锁内领取最新消息的新一轮生成版本。
func (c *AiMessageCase) markAiMessageGenerating(ctx context.Context, session *models.AiSession, message *models.AiMessage, input ai.InputContentPayload) error {
	inputContent := ai.MarshalInputContentPayload(input)
	var updated *models.AiMessage
	err := c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var txErr error
		if txErr = c.aiSessionCase.lockAiSession(txCtx, session); txErr != nil {
			return txErr
		}
		if txErr = c.ensureLastAiMessage(txCtx, session.TenantID, session.ID, message.ID); txErr != nil {
			return txErr
		}
		if txErr = c.ensureAiSessionIdle(txCtx, session.TenantID, session.ID); txErr != nil {
			return txErr
		}
		query := c.aiMessageRepo.Query(txCtx).AiMessage
		var result gen.ResultInfo
		result, txErr = query.WithContext(txCtx).
			Where(query.TenantID.Eq(message.TenantID), query.ID.Eq(message.ID), query.Status.Eq(message.Status), query.UpdatedAt.Eq(message.UpdatedAt)).
			UpdateSimple(
				query.InputContent.Value(inputContent),
				query.OutputContent.Value(ai.MarshalEmptyOutputContent()),
				query.Tools.Value("[]"),
				query.Token.Value(ai.MarshalTokenUsage(ai.TokenUsage{})),
				query.FirstTokenMs.Value(0),
				query.DurationMs.Value(0),
				query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)),
			)
		if txErr != nil {
			return txErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("消息状态已变化，请刷新后重试")
		}
		updated, txErr = c.aiMessageRepo.FindByID(txCtx, message.ID)
		return txErr
	})
	if err != nil {
		return err
	}
	*message = *updated
	return nil
}

// localizedAttachmentPrompt 按当前请求语言生成仅附件消息的默认正文。
func (c *AiMessageCase) localizedAttachmentPrompt(ctx context.Context) string {
	return c.aiRuntime.LocalizeMessage(ctx, "base.ai.message.attachment_prompt", nil, "Please analyze the attached content.")
}

// findCurrentUserMessage 清理过期生成和审批后查询当前用户当前会话下的消息。
func (c *AiMessageCase) findCurrentUserMessage(ctx context.Context, rawSessionID string, rawMessageID string) (*models.AiMessage, *models.AiSession, error) {
	session, err := c.aiSessionCase.FindCurrentUserSessionByRawID(ctx, rawSessionID)
	if err != nil {
		return nil, nil, err
	}
	if err = c.expireAiMessageRuns(ctx, session); err != nil {
		return nil, nil, err
	}
	var messageID int64
	messageID, err = strconv.ParseInt(rawMessageID, 10, 64)
	if err != nil || messageID <= 0 {
		return nil, nil, errorsx.InvalidArgument("消息编号不合法")
	}

	query := c.aiMessageRepo.Query(ctx).AiMessage
	opts := make([]repository.QueryOption, 0, 5)
	opts = append(opts, repository.Where(query.ID.Eq(messageID)))
	opts = append(opts, repository.Where(query.TenantID.Eq(session.TenantID)))
	opts = append(opts, repository.Where(query.SessionID.Eq(session.ID)))
	opts = append(opts, repository.Where(query.UserID.Eq(session.UserID)))
	var message *models.AiMessage
	message, err = c.aiMessageRepo.Find(ctx, opts...)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errorsx.ResourceNotFound("消息不存在")
		}
		return nil, nil, err
	}
	return message, session, nil
}

// ensureLastAiMessage 确认当前消息是会话最后一轮消息。
func (c *AiMessageCase) ensureLastAiMessage(ctx context.Context, tenantID int64, sessionID int64, messageID int64) error {
	query := c.aiMessageRepo.Query(ctx).AiMessage
	opts := make([]repository.QueryOption, 0, 4)
	opts = append(opts, repository.Where(query.TenantID.Eq(tenantID)))
	opts = append(opts, repository.Where(query.SessionID.Eq(sessionID)))
	opts = append(opts, repository.Order(query.CreatedAt.Desc(), query.ID.Desc()))
	opts = append(opts, repository.Limit(1))
	lastMessage, err := c.aiMessageRepo.Find(ctx, opts...)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errorsx.ResourceNotFound("消息不存在")
		}
		return err
	}
	if lastMessage.ID != messageID {
		return errorsx.StateConflict("只能编辑最后一条消息", "ai_message", strconv.FormatInt(messageID, 10), strconv.FormatInt(lastMessage.ID, 10))
	}
	return nil
}

// fillLatestHistoryImageBytes 将最近一条带图用户消息的图片字节读入历史上下文，
// 使多轮追问时模型仍能看到该图片；更早的历史图片不再重传，其信息已沉淀在历史回复文本中。
func (c *AiMessageCase) fillLatestHistoryImageBytes(ctx context.Context, history []ai.Message) {
	for index := len(history) - 1; index >= 0; index-- {
		item := history[index]
		if item.Role != ai.RoleUser || len(item.Attachments) == 0 {
			continue
		}
		for i := range item.Attachments {
			attachment := item.Attachments[i]
			objectPath, err := objectFilePath(attachment.URL)
			if err != nil {
				continue
			}
			content, err := c.OSS.GetFileByte(objectPath)
			if err != nil {
				log.Warn("读取历史对话图片失败，本轮多模态上下文将缺少该图片", "url", attachment.URL, "error", err)
				continue
			}
			attachment.Bytes = content
			item.Attachments[i] = attachment
		}
		return
	}
}

// expireAiMessageRuns 在属主会话锁内终止过期生成及普通会话的过期审批。
func (c *AiMessageCase) expireAiMessageRuns(ctx context.Context, session *models.AiSession) error {
	return c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		if err = c.aiSessionCase.lockAiSession(txCtx, session); err != nil {
			return err
		}
		now := time.Now().Truncate(time.Millisecond)
		query := c.aiMessageRepo.Query(txCtx).AiMessage
		var list []*models.AiMessage
		list, err = query.WithContext(txCtx).Where(query.TenantID.Eq(session.TenantID), query.SessionID.Eq(session.ID), query.UserID.Eq(session.UserID), query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)), query.UpdatedAt.Lte(now.Add(-aiApprovalLifetime))).Find()
		if err != nil {
			return err
		}
		approval := c.aiApprovalRepo.Query(txCtx).AiToolApproval
		for _, item := range list {
			runs := approval.WithContext(txCtx).Where(approval.TenantID.Eq(session.TenantID), approval.SessionID.Eq(session.ID), approval.UserID.Eq(session.UserID), approval.MessageID.Eq(item.ID), approval.Status.In(aiRunRunning, aiRunPending))
			var active int64
			active, err = runs.WithContext(txCtx).Where(approval.ExpiresAt.Gt(now)).Count()
			if err != nil {
				return err
			}
			if active > 0 {
				continue
			}
			_, err = runs.WithContext(txCtx).Where(approval.ExpiresAt.Lte(now)).UpdateSimple(approval.Status.Value(aiRunExpired), approval.CheckpointData.Value([]byte{}))
			if err != nil {
				return err
			}
			previous := ai.ParseOutputContent(item.OutputContent)
			output := ai.MarshalReplyContent(&ai.Response{Content: c.aiRuntime.LocalizeMessage(ctx, "system.ai.chat.error.run_expired", nil, "Generation expired. This request will not resume automatically. Check the business result before retrying."), Fallback: true, BlocksJSON: previous.BlocksJSON})
			_, err = query.WithContext(txCtx).Where(query.ID.Eq(item.ID), query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING))).UpdateSimple(query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)), query.OutputContent.Value(output))
			if err != nil {
				return err
			}
		}
		if session.AutomationRunID == 0 {
			return c.expireAiPendingApprovals(txCtx, session, now)
		}
		return nil
	})
}

// bindAiSessionTools 按会话类型匹配当前身份获准使用的工具。
func (c *AiMessageCase) bindAiSessionTools(ctx context.Context, session *models.AiSession) (context.Context, error) {
	if c.aiPluginCase == nil {
		return ctx, nil
	}
	terminal := ai.NormalizeTerminalString(session.Terminal)
	ctx = agent.ContextWithTerminal(ctx, terminal)
	pool, err := c.resolveAiSessionToolPool(ctx, session, terminal)
	if err != nil {
		return ctx, err
	}
	return agent.ContextWithToolPool(ctx, pool), nil
}

// resolveAiSessionToolPool 按当前会话、终端和身份重建工具池。
func (c *AiMessageCase) resolveAiSessionToolPool(ctx context.Context, session *models.AiSession, terminal string) (agent.ToolPool, error) {
	selections, err := parseAiSessionPlugins(session.Plugins)
	if err != nil {
		return agent.ToolPool{}, err
	}
	if terminal == "app" && session.AutomationRunID == 0 && len(selections) == 0 {
		return c.aiPluginCase.ResolveAutomaticAppToolPool(ctx)
	}
	if terminal == "admin" && session.AutomationRunID == 0 {
		return c.aiPluginCase.ResolveAutomaticAdminDocumentToolPool(ctx, selections)
	}
	return c.aiPluginCase.ResolveToolPool(ctx, terminal, selections)
}

const (
	aiRunRunning int32 = iota
	aiRunPending
	aiRunCompleted
	aiRunRejected
	aiRunExpired
	aiRunFailed
	aiApprovalLifetime = 10 * time.Minute
)

// DecideAiToolApproval 原子领取审批执行权，恢复原始调用；重复请求不能再次执行。
func (c *AiMessageCase) DecideAiToolApproval(ctx context.Context, req *basev1.DecideAiToolApprovalRequest) (*basev1.SendAiMessageResponse, error) {
	message, session, err := c.findCurrentUserMessage(ctx, req.GetSessionId(), req.GetMessageId())
	if err != nil {
		return nil, err
	}
	if session.AutomationRunID > 0 {
		var currentRun *models.AiAutomationRun
		currentRun, err = c.automationCase.ownedAutomationRun(ctx, strconv.FormatInt(session.AutomationRunID, 10))
		if err != nil {
			return nil, err
		}
		ctx, err = c.automationCase.automationOwnerContext(ctx, currentRun)
		if err != nil {
			return nil, err
		}
	}
	var automationRun *models.AiAutomationRun
	var run *models.AiToolApproval
	var state ai.RunState
	var calls []ai.ApprovalCall
	var output ai.OutputContentPayload
	decision := ""
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var txErr error
		if session.AutomationRunID > 0 {
			automationRun, txErr = c.automationCase.claimAutomationApproval(txCtx, session)
			if txErr != nil {
				return txErr
			}
		}
		if txErr = c.aiSessionCase.lockAiSession(txCtx, session); txErr != nil {
			return txErr
		}
		message, txErr = c.aiMessageRepo.FindByID(txCtx, message.ID)
		if txErr != nil {
			return txErr
		}
		output = ai.ParseOutputContent(message.OutputContent)
		if message.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL) || output.Approval == nil || output.Approval.ID != req.GetApprovalId() {
			latest := latestAiApprovalOutcome(output.BlocksJSON)
			if session.AutomationRunID == 0 && message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS) && latest.ApprovalID == req.GetApprovalId() && latest.State == "expired" {
				decision = "expired"
				return nil
			}
			return errorsx.Conflict("审批已失效或已处理")
		}
		if txErr = c.ensureLastAiMessage(txCtx, session.TenantID, session.ID, message.ID); txErr != nil {
			return txErr
		}
		query := c.aiApprovalRepo.Query(txCtx).AiToolApproval
		run, txErr = query.WithContext(txCtx).Where(query.ApprovalID.Eq(req.GetApprovalId()), query.TenantID.Eq(session.TenantID), query.SessionID.Eq(session.ID), query.MessageID.Eq(message.ID), query.UserID.Eq(session.UserID), query.Status.Eq(aiRunPending)).First()
		if errors.Is(txErr, gorm.ErrRecordNotFound) {
			return errorsx.Conflict("审批已失效或已处理")
		}
		if txErr != nil {
			return txErr
		}
		now := time.Now().Truncate(time.Millisecond)
		if !now.Before(run.ExpiresAt) {
			decision = "expired"
			return c.closeAiPendingApproval(txCtx, session, message, run, output, aiRunExpired)
		}
		if !req.GetApproved() {
			decision = "rejected"
			return c.closeAiPendingApproval(txCtx, session, message, run, output, aiRunRejected)
		}
		if txErr = json.Unmarshal([]byte(run.RuntimeState), &state); txErr != nil {
			return errorsx.Internal("审批运行配置损坏").WithCause(txErr)
		}
		if txErr = json.Unmarshal([]byte(run.PendingCalls), &calls); txErr != nil {
			return errorsx.Internal("审批工具参数损坏").WithCause(txErr)
		}
		if state.Terminal != ai.NormalizeTerminalString(session.Terminal) || len(calls) == 0 {
			return errorsx.Conflict("审批运行状态无效")
		}
		if c.aiPluginCase != nil {
			permissionCtx := agent.ContextWithTerminal(txCtx, state.Terminal)
			var pool agent.ToolPool
			pool, txErr = c.resolveAiSessionToolPool(permissionCtx, session, state.Terminal)
			if txErr != nil {
				return txErr
			}
			txCtx = agent.ContextWithToolPool(permissionCtx, pool)
			ctx = agent.ContextWithToolPool(agent.ContextWithTerminal(ctx, state.Terminal), pool)
		}
		if txErr = c.aiRuntime.ValidateApproval(txCtx, state, calls); txErr != nil {
			return errorsx.PermissionDenied("工具配置或当前用户权限已变化，请重新发起").WithCause(txErr)
		}
		now = time.Now().Truncate(time.Millisecond)
		if !now.Before(run.ExpiresAt) {
			decision = "expired"
			return c.closeAiPendingApproval(txCtx, session, message, run, output, aiRunExpired)
		}
		var result gen.ResultInfo
		result, txErr = query.WithContext(txCtx).Where(query.ID.Eq(run.ID), query.Status.Eq(aiRunPending), query.ApprovalID.Eq(req.GetApprovalId())).UpdateSimple(query.Status.Value(aiRunRunning), query.ExpiresAt.Value(now.Add(aiApprovalLifetime)))
		if txErr != nil {
			return txErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("审批已失效或已处理")
		}
		messageQuery := c.aiMessageRepo.Query(txCtx).AiMessage
		// 先落库确认决策；进程中断时保留未知结果，不能让客户端重放已发出的调用。
		executingOutput := output
		executingOutput.Approval = nil
		executingOutput.BlocksJSON = ai.AppendReplyBlocks(output.BlocksJSON, dto.AiApprovalOutcomeBlock{Type: "approval_outcome", ApprovalID: run.ApprovalID, State: "approved", Execution: "unknown"})
		result, txErr = messageQuery.WithContext(txCtx).Where(messageQuery.ID.Eq(message.ID), messageQuery.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL))).UpdateSimple(
			messageQuery.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)),
			messageQuery.OutputContent.Value(ai.MarshalOutputContentPayload(executingOutput)),
		)
		if txErr != nil {
			return txErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("消息状态已变化，请刷新后重试")
		}
		// 使用落库时间作为生成版本，兼容数据库时间列的精度。
		message, txErr = c.aiMessageRepo.FindByID(txCtx, message.ID)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	if decision != "" {
		if automationRun != nil {
			if decision == "expired" {
				err = c.automationCase.completeAutomationRun(context.WithoutCancel(ctx), automationRun, "expired", "本次确认已过期", "APPROVAL_EXPIRED", false, time.Now())
			} else {
				err = c.automationCase.completeAutomationRun(context.WithoutCancel(ctx), automationRun, "canceled", "本人已拒绝本次操作", "APPROVAL_REJECTED", false, time.Now())
			}
			if err != nil {
				return nil, err
			}
		}
		return &basev1.SendAiMessageResponse{Messages: []*basev1.AiMessage{c.ToDTO(message)}, Session: c.aiSessionCase.ToDTO(session)}, nil
	}
	var observer agent.ToolExecutionObserver
	if automationRun != nil {
		var stopApproval context.CancelFunc
		ctx, stopApproval = c.automationCase.bindAutomationApproval(ctx, automationRun)
		defer stopApproval()
		observer = c.automationCase.automationToolObserver(automationRun)
	}
	ctx, _, err = c.startAiMessageEvents(ctx, session, message, nil)
	if err != nil {
		return nil, err
	}
	callback.EmitActivity(ctx, callback.Activity{ID: "reasoning:0", Phase: "reasoning", Status: "running"})
	startAt := time.Now()
	var reply *ai.Response
	var execution string
	reply, execution, err = c.resumeAiApproval(ctx, run, state, calls, observer)
	status := int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)
	if err == nil {
		err = c.saveAiRuntime(ctx, run, reply, aiRunCompleted)
	} else {
		err = errors.Join(err, c.saveAiRuntime(ctx, run, nil, aiRunFailed))
	}
	if err != nil {
		reply = c.buildAiFailedReply(ctx, reply, err, "", state.ModelName)
		status = int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)
	} else if output.Fallback {
		reply.Fallback = true
		reply.FallbackReason = output.FallbackReason
	}
	// 前半轮的读取工具和 token 必须保留，等待确认的时间不计入执行耗时。
	previous := ai.ParseTokenUsage(message.Token)
	reply.Token.Input += previous.Input
	reply.Token.Output += previous.Output
	reply.Token.Cache += previous.Cache
	reply.Token.Total += previous.Total
	reply.Tools = append(ai.ParseTools(message.Tools), reply.Tools...)
	// 审批恢复的执行结果按业务规则附加结构化引导卡片（例如问数成功后的建卡入口）。
	if reply.BlocksJSON == "" {
		if blocks := c.aiRuntime.BuildResponseBlocks(reply.Tools); len(blocks) > 0 {
			if raw, marshalErr := json.Marshal(blocks); marshalErr == nil {
				reply.BlocksJSON = string(raw)
			}
		}
	}
	blocks := previousAiApprovalBlocks(output.BlocksJSON)
	blocks = append(blocks, dto.AiApprovalOutcomeBlock{Type: "approval_outcome", ApprovalID: req.GetApprovalId(), State: "approved", Execution: execution})
	reply.BlocksJSON = ai.AppendReplyBlocks(reply.BlocksJSON, blocks...)
	err = c.finishAiMessage(ctx, session, message, reply, message.FirstTokenMs, message.DurationMs+durationMilliseconds(startAt, time.Now()), status)
	if err != nil {
		return nil, err
	}
	response := &basev1.SendAiMessageResponse{Messages: []*basev1.AiMessage{c.ToDTO(message)}, Session: c.aiSessionCase.ToDTO(session)}
	if automationRun != nil {
		err = c.automationCase.finishAutomationResponse(context.WithoutCancel(ctx), automationRun, response, nil)
		if err != nil {
			return nil, err
		}
	}
	return response, nil
}

// resumeAiApproval 汇总恢复中真正执行的审批工具结果，忽略模型和读取工具完成状态。
func (c *AiMessageCase) resumeAiApproval(ctx context.Context, run *models.AiToolApproval, state ai.RunState, calls []ai.ApprovalCall, observer agent.ToolExecutionObserver) (*ai.Response, string, error) {
	var mu sync.Mutex
	outcomes := make(map[string]string, len(calls))
	after := observer.After
	observer.After = func(callCtx context.Context, name string, cause error) error {
		var err error
		if after != nil {
			err = after(callCtx, name, cause)
		}
		target, valid, decision := compose.GetResumeContext[tool.ApprovalDecision](callCtx)
		callID := compose.GetToolCallID(callCtx)
		if target && valid && decision.Approved && decision.Name == name && callID != "" {
			outcome := "succeeded"
			_, networkError := errors.AsType[net.Error](cause)
			if err != nil || networkError || errors.Is(cause, middleware.ErrToolOutcomeUnknown) || errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
				outcome = "unknown"
			} else if cause != nil {
				outcome = "failed"
			}
			mu.Lock()
			outcomes[callID] = outcome
			mu.Unlock()
		}
		return err
	}
	ctx = agent.ContextWithToolExecutionObserver(ctx, observer)
	reply, err := c.aiRuntime.Resume(ctx, strconv.FormatInt(run.ID, 10), state, calls, true)
	mu.Lock()
	defer mu.Unlock()
	if len(outcomes) != len(calls) {
		return reply, "unknown", err
	}
	execution := "succeeded"
	for _, outcome := range outcomes {
		if outcome == "unknown" {
			return reply, outcome, err
		}
		if outcome == "failed" {
			execution = outcome
		}
	}
	return reply, execution, err
}

// closeAiPendingApproval 在会话锁内一起作废检查点和等待消息，拒绝及过期均不恢复运行。
func (c *AiMessageCase) closeAiPendingApproval(ctx context.Context, session *models.AiSession, message *models.AiMessage, run *models.AiToolApproval, output ai.OutputContentPayload, status int32) error {
	query := c.aiApprovalRepo.Query(ctx).AiToolApproval
	result, err := query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq(aiRunPending)).UpdateSimple(query.Status.Value(status), query.CheckpointData.Value([]byte{}))
	if err != nil {
		return err
	}
	if result.RowsAffected != 1 {
		return errorsx.Conflict("审批已失效或已处理")
	}
	block := dto.AiApprovalOutcomeBlock{Type: "approval_outcome", ApprovalID: run.ApprovalID, State: "rejected", Execution: "not_run"}
	output.Content = c.aiRuntime.LocalizeMessage(ctx, "system.ai.chat.approval.rejected", nil, "Rejected. No pending operation was executed.")
	if status == aiRunExpired {
		block.State = "expired"
		block.Retryable = session.AutomationRunID == 0 && canRegenerateAiApproval(output.BlocksJSON)
		output.Content = c.aiRuntime.LocalizeMessage(ctx, "system.ai.chat.approval.expired", nil, "Approval expired. No pending operation was executed.")
	}
	output.Approval = nil
	output.BlocksJSON = ai.AppendReplyBlocks(output.BlocksJSON, block)
	messageQuery := c.aiMessageRepo.Query(ctx).AiMessage
	result, err = messageQuery.WithContext(ctx).Where(messageQuery.ID.Eq(message.ID), messageQuery.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL))).UpdateSimple(
		messageQuery.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)),
		messageQuery.OutputContent.Value(ai.MarshalOutputContentPayload(output)),
	)
	if err != nil {
		return err
	}
	if result.RowsAffected != 1 {
		return errorsx.Conflict("消息状态已变化，请刷新后重试")
	}
	if status == aiRunRejected {
		if err = c.aiSessionCase.RefreshSessionUpdatedAt(ctx, session); err != nil {
			return err
		}
	}
	var saved *models.AiMessage
	saved, err = c.aiMessageRepo.FindByID(ctx, message.ID)
	if err != nil {
		return err
	}
	*message = *saved
	return nil
}

// expireAiPendingApprovals 清理会话内真实到期的审批，仅按完整属主边界处理相同编号的等待消息。
func (c *AiMessageCase) expireAiPendingApprovals(ctx context.Context, session *models.AiSession, now time.Time) error {
	query := c.aiApprovalRepo.Query(ctx).AiToolApproval
	runs, err := query.WithContext(ctx).Where(query.TenantID.Eq(session.TenantID), query.UserID.Eq(session.UserID), query.SessionID.Eq(session.ID), query.Status.Eq(aiRunPending), query.ExpiresAt.Lte(now)).Find()
	if err != nil {
		return err
	}
	messageQuery := c.aiMessageRepo.Query(ctx).AiMessage
	for _, run := range runs {
		var message *models.AiMessage
		message, err = messageQuery.WithContext(ctx).Where(messageQuery.ID.Eq(run.MessageID), messageQuery.TenantID.Eq(session.TenantID), messageQuery.UserID.Eq(session.UserID), messageQuery.SessionID.Eq(session.ID), messageQuery.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL))).First()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		output := ai.ParseOutputContent(message.OutputContent)
		if output.Approval != nil && output.Approval.ID == run.ApprovalID {
			if err = c.closeAiPendingApproval(ctx, session, message, run, output, aiRunExpired); err != nil {
				return err
			}
		}
	}
	return nil
}

// runAiRuntime 在会话锁内创建运行记录，仅为管理端普通对话加载助手配置。
func (c *AiMessageCase) runAiRuntime(ctx context.Context, session *models.AiSession, messageID int64, input ai.RuntimeInput, onDelta func(string)) (*ai.Response, error) {
	var run *models.AiToolApproval
	var err error
	ctx, err = c.bindAiSessionTools(ctx, session)
	if err != nil {
		return nil, err
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err = c.aiSessionCase.lockAiSession(txCtx, session); err != nil {
			return err
		}
		now := time.Now()
		run = &models.AiToolApproval{ApprovalID: uuid.NewString(), TenantID: session.TenantID, SessionID: session.ID, MessageID: messageID, UserID: session.UserID, CheckpointData: []byte{}, RuntimeState: "{}", PendingCalls: "[]", Status: aiRunRunning, ExpiresAt: now.Add(aiApprovalLifetime), CreatedAt: now}
		return c.aiApprovalRepo.Create(txCtx, run)
	})
	if err != nil {
		return nil, err
	}
	input.CheckPointID = strconv.FormatInt(run.ID, 10)
	var reply *ai.Response
	if session.Terminal == ai.TerminalAdmin && session.AutomationRunID == 0 {
		config := new(runtimeconfig.AiAssistantConfig)
		// 在「AI 助手 → 助手配置」修改行为指令，下一轮读取。缓存不可用时仍按初始化指令回答。
		if err = runtimeconfig.LoadJSON(c.Cache, runtimeconfig.AiAssistantConfigKey, config); err != nil {
			config = runtimeconfig.DefaultAiAssistantConfig()
		}
		input.AssistantName = config.GetAssistantName()
		input.AssistantInstructions = config.GetAssistantInstructions()
		reply, err = c.aiRuntime.RunChat(ctx, input, onDelta)
	} else if onDelta == nil {
		reply, err = c.aiRuntime.Run(ctx, input)
	} else {
		reply, err = c.aiRuntime.RunStream(ctx, input, onDelta)
	}
	if err != nil {
		return reply, errors.Join(err, c.saveAiRuntime(ctx, run, nil, aiRunFailed))
	}
	if err = c.saveAiRuntime(ctx, run, reply, aiRunCompleted); err != nil {
		return reply, err
	}
	return reply, nil
}

// saveAiRuntime 仅在运行有效期内保存中断或终止状态，每次中断分配新的确认编号。
func (c *AiMessageCase) saveAiRuntime(ctx context.Context, run *models.AiToolApproval, reply *ai.Response, status int32) error {
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), aiMessagePersistTimeout)
	defer cancel()
	return c.tx.Transaction(ctx, func(ctx context.Context) error {
		if execution := automation.ExecutionFromContext(ctx); execution.RunID > 0 {
			if err := c.automationCase.lockAutomationExecution(ctx, execution, reply != nil && reply.Pending != nil); err != nil {
				return err
			}
		}

		query := c.aiApprovalRepo.Query(ctx).AiToolApproval
		now := time.Now()
		updates := []field.AssignExpr{query.Status.Value(status), query.CheckpointData.Value([]byte{})}
		var err error
		if reply != nil && reply.Pending != nil {
			var state []byte
			state, err = json.Marshal(reply.Pending.State)
			if err != nil {
				return err
			}
			var calls []byte
			calls, err = json.Marshal(reply.Pending.Calls)
			if err != nil {
				return err
			}
			run.ApprovalID = uuid.NewString()
			run.ExpiresAt = now.Add(aiApprovalLifetime)
			updates = []field.AssignExpr{query.Status.Value(aiRunPending), query.ApprovalID.Value(run.ApprovalID), query.RuntimeState.Value(string(state)), query.PendingCalls.Value(string(calls)), query.ExpiresAt.Value(run.ExpiresAt)}
			reply.Approval = &ai.Approval{ID: run.ApprovalID, ExpiresAt: run.ExpiresAt}
			for _, call := range reply.Pending.Calls {
				reply.Approval.Calls = append(reply.Approval.Calls, call.ApprovalInfo)
			}
		}
		var result gen.ResultInfo
		result, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq(aiRunRunning), query.ExpiresAt.Gt(now)).UpdateSimple(updates...)
		if err != nil {
			return err
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("AI运行状态已变化，不能保存审批")
		}
		return nil
	})
}

type aiExecutionContextKey struct{}

// ListAiMessageEvent 只读补读当前用户消息的最新执行，摘要缓存和检查点永不对外返回。
func (c *AiMessageCase) ListAiMessageEvent(ctx context.Context, req *basev1.ListAiMessageEventRequest) (*basev1.ListAiMessageEventResponse, error) {
	session, err := c.aiSessionCase.FindCurrentUserSessionByRawID(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	var messageID int64
	messageID, err = strconv.ParseInt(req.GetMessageId(), 10, 64)
	if err != nil || messageID <= 0 {
		return nil, errorsx.InvalidArgument("消息编号不合法")
	}
	var message *models.AiMessage
	var after int64
	if req.GetAfterId() != "" {
		after, err = strconv.ParseInt(req.GetAfterId(), 10, 64)
		if err != nil || after < 0 {
			return nil, errorsx.InvalidArgument("事件游标不合法")
		}
	}
	var response *basev1.ListAiMessageEventResponse
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		// 与消息终态和新运行共享会话锁，避免把旧快照和新运行事件拼成错误状态。
		if err = c.aiSessionCase.lockAiSession(txCtx, session); err != nil {
			return err
		}
		messageQuery := c.aiMessageRepo.Query(txCtx).AiMessage
		message, err = messageQuery.WithContext(txCtx).Where(messageQuery.ID.Eq(messageID), messageQuery.SessionID.Eq(session.ID), messageQuery.TenantID.Eq(session.TenantID), messageQuery.UserID.Eq(session.UserID)).First()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errorsx.ResourceNotFound("消息不存在")
		}
		if err != nil {
			return err
		}
		response = &basev1.ListAiMessageEventResponse{Events: []*basev1.AiMessageEvent{}, NextCursor: req.GetAfterId(), Messages: []*basev1.AiMessage{c.ToDTO(message)}, Session: c.aiSessionCase.ToDTO(session)}
		query := c.aiMessageRepo.Query(txCtx).AiMessageEvent
		conditions := []gen.Condition{query.TenantID.Eq(session.TenantID), query.UserID.Eq(session.UserID), query.SessionID.Eq(session.ID), query.MessageID.Eq(message.ID)}
		var latest *models.AiMessageEvent
		latest, err = query.WithContext(txCtx).Where(conditions...).Where(query.EventType.Eq("run_start")).Order(query.ID.Desc()).First()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		response.RunId = latest.RunID
		var items []*models.AiMessageEvent
		items, err = query.WithContext(txCtx).Where(conditions...).Where(query.RunID.Eq(latest.RunID), query.ID.Gt(after), query.EventType.In("activity", "finish", "approval_required", "error")).Order(query.ID.Asc()).Limit(101).Find()
		if err != nil {
			return err
		}
		response.HasMore = len(items) > 100
		if response.HasMore {
			items = items[:100]
		}
		for _, item := range items {
			id := strconv.FormatInt(item.ID, 10)
			response.Events = append(response.Events, &basev1.AiMessageEvent{Id: id, RunId: item.RunID, Event: item.EventType, Payload: item.Payload})
			response.NextCursor = id
		}
		return nil
	})
	return response, err
}

// startAiMessageEvents 先持久化执行边界再运行模型；活动持久化失败会取消后续模型和工具。
func (c *AiMessageCase) startAiMessageEvents(ctx context.Context, session *models.AiSession, message *models.AiMessage, emitter dto.AiStreamEmitter) (context.Context, dto.AiStreamEmitter, error) {
	runBase := ctx
	if session.AutomationRunID == 0 {
		// 普通对话与浏览器连接解耦：客户端断开不再中断生成，结果照常落库供只读补读；
		// 自动化执行依赖父 ctx 的租约取消，保持原有取消语义。
		runBase = context.WithoutCancel(ctx)
	}
	var stopTimeout context.CancelFunc
	runBase, stopTimeout = context.WithTimeout(runBase, aiMessageRunTimeout)
	runCtx, cancelRun := context.WithCancelCause(runBase)
	stopRun := func(cause error) {
		cancelRun(cause)
		stopTimeout()
	}
	execution := &dto.AiExecution{RunID: uuid.NewString(), Session: session, Message: message, Generation: message.UpdatedAt, Cancel: stopRun}
	ctx = context.WithValue(runCtx, aiExecutionContextKey{}, execution)
	err := c.recordAiMessageEvent(ctx, execution, "run_start", dto.AiStreamPayload{})
	if err != nil {
		stopRun(err)
		return ctx, emitter, err
	}
	c.aiSessionCase.aiRuns.Store(message.ID, execution)
	wrapped := dto.AiStreamEmitterFunc(func(event dto.AiStreamEvent, payload dto.AiStreamPayload) error {
		execution.Mutex.Lock()
		defer execution.Mutex.Unlock()
		payload.RunID = execution.RunID
		if event == dto.AiStreamEventActivity {
			var eventErr error
			eventErr = c.recordAiMessageEvent(ctx, execution, "activity", payload)
			payload.EventID = execution.LastEventID
			if eventErr != nil {
				stopRun(eventErr)
				return eventErr
			}
		} else if event != dto.AiStreamEventDelta {
			if execution.TerminalID == "" {
				return errorsx.Conflict("消息终态尚未持久化，请通过只读接口核实")
			}
			payload.EventID = execution.TerminalID
		}
		if emitter != nil {
			return emitter.EmitAiStream(event, payload)
		}
		return nil
	})
	ctx = callback.WithActivityEmitter(ctx, func(activity callback.Activity) {
		err := wrapped.EmitAiStream(dto.AiStreamEventActivity, dto.AiStreamPayload{SessionID: strconv.FormatInt(session.ID, 10), MessageID: strconv.FormatInt(message.ID, 10), Activity: &dto.AiStreamActivity{ID: activity.ID, Phase: activity.Phase, Status: activity.Status, Summary: activity.Summary, ToolName: activity.ToolName, ToolTitle: activity.ToolTitle}})
		if err != nil {
			stopRun(err)
		}
	})
	return ctx, wrapped, nil
}

// recordAiMessageEvent 串行校验当前生成版本并持久化关键事件，旧请求不能向新执行追加内容。
func (c *AiMessageCase) recordAiMessageEvent(ctx context.Context, execution *dto.AiExecution, event string, payload any) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), aiMessagePersistTimeout)
	defer cancel()
	var item *models.AiMessageEvent
	err := c.tx.Transaction(persistCtx, func(txCtx context.Context) error {
		var err error
		if err = c.aiSessionCase.lockAiSession(txCtx, execution.Session); err != nil {
			return err
		}
		query := c.aiMessageRepo.Query(txCtx).AiMessage
		var current *models.AiMessage
		current, err = query.WithContext(txCtx).Where(query.ID.Eq(execution.Message.ID), query.TenantID.Eq(execution.Session.TenantID), query.UserID.Eq(execution.Session.UserID), query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING)), query.UpdatedAt.Eq(execution.Generation)).First()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errorsx.Conflict("消息执行已失效")
		}
		if err != nil {
			return err
		}
		item, err = c.createAiMessageEvent(txCtx, execution.Session, current.ID, execution.RunID, event, payload)
		return err
	})
	if err == nil {
		execution.LastEventID = strconv.FormatInt(item.ID, 10)
	}
	return err
}

// createAiMessageEvent 在调用方持有的会话事务内追加事件，数据库ID即稳定补读游标。
func (c *AiMessageCase) createAiMessageEvent(ctx context.Context, session *models.AiSession, messageID int64, runID, event string, payload any) (*models.AiMessageEvent, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	item := &models.AiMessageEvent{TenantID: session.TenantID, UserID: session.UserID, SessionID: session.ID, MessageID: messageID, RunID: runID, EventType: event, Payload: string(raw), CreatedAt: time.Now()}
	err = c.aiMessageRepo.Query(ctx).AiMessageEvent.WithContext(ctx).Create(item)
	return item, err
}

// finishAiMessageEvent 将终态与消息放入同一事务，客户端断开后仍可用只读接口恢复。
func (c *AiMessageCase) finishAiMessageEvent(ctx context.Context, session *models.AiSession, message *models.AiMessage) error {
	execution, _ := ctx.Value(aiExecutionContextKey{}).(*dto.AiExecution)
	if execution == nil {
		return nil
	}
	event := dto.AiStreamEventFinish
	if message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED) {
		event = dto.AiStreamEventError
	}
	if message.Status == int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL) {
		event = dto.AiStreamEventApprovalRequired
	}
	payload := dto.AiStreamPayload{SessionID: strconv.FormatInt(session.ID, 10), MessageID: strconv.FormatInt(message.ID, 10), RunID: execution.RunID, Messages: []*basev1.AiMessage{c.ToDTO(message)}, Session: c.aiSessionCase.ToDTO(session)}
	item, err := c.createAiMessageEvent(ctx, session, message.ID, execution.RunID, string(event), payload)
	if err != nil {
		return err
	}
	execution.TerminalID = strconv.FormatInt(item.ID, 10)
	return nil
}

// createAiMemoryJob 为成功消息创建幂等的长期记忆提取任务。
func (c *AiMessageCase) createAiMemoryJob(ctx context.Context, session *models.AiSession, message *models.AiMessage) error {
	input := ai.ParseInputContent(message.InputContent)
	if c.aiMemoryJobRepo == nil || message.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS) || session.AutomationRunID > 0 || input.FixedFlow || strings.TrimSpace(input.Content) == "" {
		return nil
	}
	now := time.Now()
	job := &models.AiMemoryJob{
		ID:            id.GenSnowflakeID(),
		TenantID:      session.TenantID,
		UserID:        session.UserID,
		SessionID:     session.ID,
		MessageID:     message.ID,
		JobType:       aiMemoryJobTypeExtract,
		Status:        aiMemoryJobStatusPending,
		Attempts:      0,
		NextAttemptAt: now,
		LockToken:     "",
		LastError:     "",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := c.aiMemoryJobRepo.Query(ctx).AiMemoryJob.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(job); err != nil {
		return err
	}
	return nil
}

// loadAiContextSummary 读取同会话的候选摘要；来源与权限修订仍由运行时重新验证。
func (c *AiMessageCase) loadAiContextSummary(ctx context.Context, session *models.AiSession) (*agent.ContextSummary, error) {
	query := c.aiMessageRepo.Query(ctx).AiMessageEvent
	item, err := query.WithContext(ctx).Where(query.TenantID.Eq(session.TenantID), query.UserID.Eq(session.UserID), query.SessionID.Eq(session.ID), query.EventType.Eq("context_summary")).Order(query.ID.Desc()).First()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var summary agent.ContextSummary
	if err = json.Unmarshal([]byte(item.Payload), &summary); err != nil {
		return nil, errorsx.Internal("上下文摘要缓存损坏").WithCause(err)
	}
	return &summary, nil
}

// runManagedShortcut 按最新配置以及当前会话已授权的工具池运行流程。
func (c *AiMessageCase) runManagedShortcut(ctx context.Context, session *models.AiSession, input ai.RuntimeInput, action *basev1.AiAction, latest string) (*ai.Response, error) {
	record, err := c.aiToolCase.findManagedShortcut(ctx, session, action)
	if err != nil {
		return nil, err
	}
	var graph *ai.ShortcutGraph
	graph, err = managedShortcutGraph(record.NodeConfig)
	if err != nil {
		return nil, err
	}
	ctx, err = c.bindAiSessionTools(ctx, session)
	if err != nil {
		return nil, err
	}
	required := ai.ShortcutToolNames(record.ToolName, graph)
	if len(required) > 0 {
		var allowed map[string]string
		allowed, err = c.aiToolCase.ShortcutAPIOptions(ctx, basev1.Terminal(session.Terminal))
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(required, func(name string) bool {
			_, exists := allowed[name]
			return !exists
		}) {
			return nil, errorsx.PermissionDenied("快捷入口依赖的工具在当前会话中不可用")
		}
	}
	input.Content = record.Prompt
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return c.aiRuntime.RunShortcutGraph(ctx, graph, input, action, latest)
}

// collectGeneratedProducts 汇总工具输出里的文件产物并去重。
// 优先读取结构化产物 JSON（含 download_url/filename，如 Gotenberg 的无后缀签名链接），
// 再兜底扫描正文中带文档后缀的裸链接，拦截任意接口地址被误当文件拉取。
func collectGeneratedProducts(tools []agent.ToolUsage) []generatedProduct {
	seen := make(map[string]bool)
	products := make([]generatedProduct, 0, len(tools))
	add := func(rawURL, filename, expiresAt string, structured bool) {
		cleanURL := trimGeneratedFileURL(rawURL)
		if cleanURL == "" || seen[cleanURL] {
			return
		}
		filename = path.Base(strings.ReplaceAll(filename, `\`, "/"))
		if filename == "" || filename == "." || filename == "/" {
			filename = "生成文件"
		}
		extension := strings.ToLower(path.Ext(filename))
		if !generatedFileExtensions[extension] {
			return
		}
		seen[cleanURL] = true
		if _, err := time.Parse(time.RFC3339, expiresAt); err != nil {
			expiresAt = ""
		}
		products = append(products, generatedProduct{downloadURL: cleanURL, filename: filename, expiresAt: expiresAt, structured: structured})
	}
	addLocal := func(objectPath, filename string) {
		if objectPath == "" || seen[objectPath] {
			return
		}
		filename = path.Base(strings.ReplaceAll(filename, `\`, "/"))
		if filename == "" || filename == "." || filename == "/" {
			return
		}
		extension := strings.ToLower(path.Ext(filename))
		if !generatedFileExtensions[extension] {
			return
		}
		seen[objectPath] = true
		products = append(products, generatedProduct{objectPath: objectPath, filename: filename})
	}
	for _, item := range tools {
		var parts []struct {
			Text string `json:"text"`
		}
		// 工具输出是 content parts 数组；解析失败时按纯文本整体处理。
		texts := []string{item.Output}
		if err := json.Unmarshal([]byte(item.Output), &parts); err == nil {
			texts = texts[:0]
			for _, part := range parts {
				texts = append(texts, part.Text)
			}
		}
		for _, text := range texts {
			var produced struct {
				DownloadURL string `json:"download_url"`
				Filename    string `json:"filename"`
				ExpiresAt   string `json:"expires_at"`
				URL         string `json:"url"`
				Name        string `json:"name"`
				Extname     string `json:"extname"`
			}
			if err := json.Unmarshal([]byte(text), &produced); err == nil && produced.DownloadURL != "" {
				add(produced.DownloadURL, produced.Filename, produced.ExpiresAt, true)
				continue
			}
			if err := json.Unmarshal([]byte(text), &produced); err == nil && produced.URL != "" && produced.Name != "" {
				filename := produced.Name
				if path.Ext(filename) == "" && produced.Extname != "" {
					filename += "." + strings.TrimPrefix(produced.Extname, ".")
				}
				objectPath, err := objectFilePath(produced.URL)
				if err == nil {
					addLocal(objectPath, filename)
					continue
				}
			}
			for _, rawURL := range generatedFileURLPattern.FindAllString(text, -1) {
				base := trimGeneratedFileURL(rawURL)
				if query := strings.IndexByte(base, '?'); query >= 0 {
					base = base[:query]
				}
				add(rawURL, path.Base(base), "", false)
			}
		}
	}
	return products
}

// trimGeneratedFileURL 去掉链接尾部粘连的标点与引号。
func trimGeneratedFileURL(rawURL string) string {
	return strings.TrimRight(strings.TrimSpace(rawURL), ".,;，。）)】]'\"")
}

// fetchGeneratedFile 拉取外部生成文件字节，限制大小防止异常产物拖垮内存。
func fetchGeneratedFile(ctx context.Context, rawURL string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	client, err := securityconfig.Current().AIHTTPClient(30 * time.Second)
	if err != nil {
		return nil, fmt.Errorf("创建生成文件安全客户端失败: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("拉取生成文件返回状态 %d", response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, aiGeneratedFileMaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(content) > aiGeneratedFileMaxSize {
		return nil, errors.New("生成文件超过转存大小限制")
	}
	if len(content) == 0 {
		return nil, errors.New("生成文件内容为空")
	}
	return content, nil
}

// toAiMessageDTO 转换消息模型到接口对象。
func toAiMessageDTO(model *models.AiMessage) *basev1.AiMessage {
	if model == nil {
		return nil
	}
	inputContent := ai.ParseInputContent(model.InputContent)
	outputContent := ai.ParseOutputContent(model.OutputContent)
	if inputContent.BranchOrigin != nil {
		outputContent.BlocksJSON = ai.AppendReplyBlocks(outputContent.BlocksJSON, inputContent.BranchOrigin)
	}
	token := ai.ParseTokenUsage(model.Token)
	return &basev1.AiMessage{
		Id:            strconv.FormatInt(model.ID, 10),
		TenantId:      model.TenantID,
		InputContent:  toAiInputContent(inputContent),
		OutputContent: toAiOutputContent(outputContent),
		Attachments:   ai.ParseAttachments(model.Attachments),
		CreatedAt:     timestamppb.New(model.CreatedAt),
		Status:        basev1.AiMessageStatus(model.Status),
		Token:         toAiToken(token),
		Tools:         toAiToolCalls(ai.ParseTools(model.Tools)),
		FirstTokenMs:  model.FirstTokenMs,
		DurationMs:    model.DurationMs,
	}
}

// injectAiActionState 为流程动作补充来源消息和状态版本。
func injectAiActionState(response *ai.Response, messageID int64) {
	if response == nil || response.BlocksJSON == "" || messageID <= 0 {
		return
	}
	var blocks []any
	err := json.Unmarshal([]byte(response.BlocksJSON), &blocks)
	if err != nil {
		return
	}
	sourceMessageID := strconv.FormatInt(messageID, 10)
	actionIndex := 0
	if !injectAiActionStateValue(blocks, sourceMessageID, messageID, &actionIndex) {
		return
	}
	var raw []byte
	raw, err = json.Marshal(blocks)
	if err != nil {
		return
	}
	response.BlocksJSON = string(raw)
}

// injectAiActionStateValue 递归补齐 blocks 内所有 action 的状态字段。
func injectAiActionStateValue(value any, sourceMessageID string, flowVersion int64, actionIndex *int) bool {
	changed := false
	switch current := value.(type) {
	case []any:
		for _, item := range current {
			if injectAiActionStateValue(item, sourceMessageID, flowVersion, actionIndex) {
				changed = true
			}
		}
	case map[string]any:
		if aiActionStringValue(current["type"]) != "" && aiActionStringValue(current["flow"]) != "" {
			current["source_message_id"] = sourceMessageID
			current["action_id"] = sourceMessageID + ":" + strconv.Itoa(*actionIndex)
			current["flow_version"] = flowVersion
			(*actionIndex)++
			changed = true
		}
		for _, item := range current {
			if injectAiActionStateValue(item, sourceMessageID, flowVersion, actionIndex) {
				changed = true
			}
		}
	}
	return changed
}

// aiBlocksContainAction 判断指定 blocks 中是否存在同一个流程动作。
func aiBlocksContainAction(raw string, action *basev1.AiAction) bool {
	if raw == "" || action == nil {
		return false
	}
	var blocks []any
	err := json.Unmarshal([]byte(raw), &blocks)
	if err != nil {
		return false
	}
	return aiValueContainsAction(blocks, action)
}

// aiValueContainsAction 递归查找 blocks 内的动作定义。
func aiValueContainsAction(value any, action *basev1.AiAction) bool {
	switch current := value.(type) {
	case []any:
		for _, item := range current {
			if aiValueContainsAction(item, action) {
				return true
			}
		}
	case map[string]any:
		if matchAiAction(current, action) {
			return true
		}
		for _, item := range current {
			if aiValueContainsAction(item, action) {
				return true
			}
		}
	}
	return false
}

// matchAiAction 判断前端回传动作是否命中服务端生成的动作定义。
func matchAiAction(candidate map[string]any, action *basev1.AiAction) bool {
	return aiActionStringValue(candidate["source_message_id"]) == action.GetSourceMessageId() &&
		aiActionStringValue(candidate["action_id"]) == action.GetActionId() &&
		aiActionInt64Value(candidate["flow_version"]) == action.GetFlowVersion() &&
		aiActionStringValue(candidate["flow"]) == action.GetFlow() &&
		aiActionStringValue(candidate["step"]) == action.GetStep() &&
		aiActionStringValue(candidate["type"]) == action.GetType()
}

// aiExpiredActionError 构造流程动作过期错误。
func aiExpiredActionError(currentState string, expectedState string) error {
	return errorsx.StateConflict("该步骤已过期，请从最新消息继续操作", "ai_action", currentState, expectedState)
}

// aiActionStringValue 将 JSON 值转成字符串。
func aiActionStringValue(value any) string {
	if result, ok := value.(string); ok {
		return result
	}
	return ""
}

// aiActionInt64Value 将 JSON 数值转成 int64。
func aiActionInt64Value(value any) int64 {
	switch item := value.(type) {
	case float64:
		return int64(item)
	case int64:
		return item
	case int:
		return int64(item)
	case json.Number:
		result, err := item.Int64()
		if err != nil {
			return 0
		}
		return result
	default:
		return 0
	}
}

// toAiInputContent 转换输入内容 JSON 为接口对象。
func toAiInputContent(value ai.InputContentPayload) *basev1.AiInputContent {
	return &basev1.AiInputContent{
		Kind:           value.Kind,
		Content:        value.Content,
		ShortcutPrompt: value.ShortcutPrompt,
	}
}

// toAiOutputContent 转换输出内容 JSON 为接口对象。
func toAiOutputContent(value ai.OutputContentPayload) *basev1.AiOutputContent {
	output := &basev1.AiOutputContent{
		Kind:           value.Kind,
		Content:        value.Content,
		ReplySource:    value.ReplySource,
		Model:          value.Model,
		Fallback:       value.Fallback,
		FallbackReason: value.FallbackReason,
		Flow:           value.Flow,
		Step:           value.Step,
		BlocksJson:     value.BlocksJSON,
	}
	if value.Approval != nil {
		output.Approval = &basev1.AiToolApproval{Id: value.Approval.ID, ExpiresAt: timestamppb.New(value.Approval.ExpiresAt)}
		for _, call := range value.Approval.Calls {
			output.Approval.Calls = append(output.Approval.Calls, &basev1.AiApprovalTool{Name: call.Name, Title: call.Title, Arguments: call.Arguments})
		}
	}
	return output
}

// toAiToken 转换 token 统计为接口对象。
func toAiToken(value ai.TokenUsage) *basev1.AiToken {
	return &basev1.AiToken{
		Input:  value.Input,
		Output: value.Output,
		Cache:  value.Cache,
		Total:  value.Total,
	}
}

// toAiToolCalls 转换工具使用记录为接口对象。
func toAiToolCalls(values []ai.ToolUsage) []*basev1.AiToolCall {
	if len(values) == 0 {
		return []*basev1.AiToolCall{}
	}
	tools := make([]*basev1.AiToolCall, 0, len(values))
	for _, item := range values {
		tools = append(tools, &basev1.AiToolCall{
			CallId: new(item.CallID),
			Type:   item.Type,
			Name:   item.Name,
			Title:  item.Title,
			Status: item.Status,
			Input:  item.Input,
			Output: item.Output,
		})
	}
	return tools
}

// buildHistoryFromMessages 将一轮一行消息拆成模型需要的 user/ai 上下文。
func buildHistoryFromMessages(list []*models.AiMessage) []ai.Message {
	history := make([]ai.Message, 0, len(list)*2)
	for _, item := range slices.Backward(list) {
		input := ai.ParseInputContent(item.InputContent)
		if input.Content != "" {
			history = append(history, ai.Message{
				Role:        ai.RoleUser,
				Content:     input.ModelContent(),
				Attachments: historyImageAttachments(item.Attachments),
			})
		}
		output := ai.ParseOutputContent(item.OutputContent)
		if output.Content != "" {
			tools := ai.ParseTools(item.Tools)
			history = append(history, ai.Message{
				Role:    ai.RoleAI,
				Content: output.Content,
				Tools:   tools,
			})
		}
	}
	return history
}

// historyImageAttachments 解析用户历史消息的图片附件元数据，供多模态上下文挑选。
func historyImageAttachments(raw string) []ai.Attachment {
	images := make([]ai.Attachment, 0)
	for _, item := range ai.ParseAttachments(raw) {
		if item == nil || !strings.HasPrefix(item.MimeType, "image/") {
			continue
		}
		images = append(images, ai.Attachment{Name: item.Name, Size: item.Size, URL: item.Url, MIMEType: item.MimeType})
	}
	if len(images) == 0 {
		return nil
	}
	return images
}

// durationMilliseconds 计算两个时间点之间的毫秒数。
func durationMilliseconds(start time.Time, end time.Time) int32 {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return 0
	}
	ms := end.Sub(start).Milliseconds()
	if ms <= 0 {
		return 0
	}
	if ms > int64(^uint32(0)>>1) {
		return int32(^uint32(0) >> 1)
	}
	return int32(ms)
}

// truncateAiErrorDetail 按字符截断降级原因摘要，避免整段堆栈入库。
func truncateAiErrorDetail(detail string) string {
	const maxRunes = 500
	runes := []rune(detail)
	if len(runes) <= maxRunes {
		return detail
	}
	return string(runes[:maxRunes]) + "…"
}

// aiReplyErrorCode 用明确的错误类型区分权限、回复超时、已停止生成和已发出工具的未知结果。
func aiReplyErrorCode(cause error) string {
	if errors.Is(cause, middleware.ErrToolOutcomeUnknown) {
		return "TOOL_OUTCOME_UNKNOWN"
	}
	if errors.Is(cause, errAiMessageStopped) || errors.Is(cause, context.Canceled) {
		return "REPLY_STOPPED"
	}
	network, isNetworkError := errors.AsType[net.Error](cause)
	timedOut := errors.Is(cause, context.DeadlineExceeded) || isNetworkError && network.Timeout()
	if typed, ok := errors.AsType[*kratoserrors.Error](cause); ok && typed.Reason == errorsx.ReasonPermissionDenied {
		return errorsx.ReasonPermissionDenied
	}
	if timedOut {
		return "REPLY_TIMEOUT"
	}
	return ""
}

// replaceGeneratedFileURL 同时替换正文中的原始链接及 Markdown 转义的查询参数分隔符。
func replaceGeneratedFileURL(content, rawURL, replacement string) string {
	return strings.NewReplacer(rawURL, replacement, strings.ReplaceAll(rawURL, "&", `\&`), replacement).Replace(content)
}

// reportGeneratedFileFailure 显示产物登记失败，并避免将临时签名链接写入错误日志。
func reportGeneratedFileFailure(reply *ai.Response, product generatedProduct, stage string, err error) {
	if requestError, ok := errors.AsType[*url.Error](err); ok {
		err = requestError.Err
	}
	if product.structured {
		reply.Content = replaceGeneratedFileURL(reply.Content, product.downloadURL, "")
	}
	log.Warn("AI生成文件未保存到文件工作区", "filename", product.filename, "stage", stage, "error", err)
	reply.BlocksJSON = ai.AppendReplyBlocks(reply.BlocksJSON, dto.AiGeneratedFileIssueBlock{
		Type: "generated_file_issue", Name: product.filename, ExpiresAt: product.expiresAt,
	})
}

// previousAiApprovalBlocks 续接时保留原知识资料和之前已决定的审批。
func previousAiApprovalBlocks(raw string) []any {
	var blocks []json.RawMessage
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil {
		return nil
	}
	var result []any
	for _, rawBlock := range blocks {
		var block dto.AiApprovalOutcomeBlock
		if err := json.Unmarshal(rawBlock, &block); err == nil && (block.Type == "approval_outcome" || block.Type == "knowledge_sources") {
			result = append(result, rawBlock)
		}
	}
	return result
}

// latestAiApprovalOutcome 返回最新的持久审批决定，旧编号不能影响下一项审批。
func latestAiApprovalOutcome(raw string) dto.AiApprovalOutcomeBlock {
	blocks := parseAiApprovalOutcomes(raw)
	if len(blocks) > 0 {
		return blocks[len(blocks)-1]
	}
	return dto.AiApprovalOutcomeBlock{}
}

// canRegenerateAiApproval 避免重新生成外部结果未知的操作。
func canRegenerateAiApproval(raw string) bool {
	var replyErrors []dto.AiReplyErrorBlock
	if err := json.Unmarshal([]byte(raw), &replyErrors); err == nil && slices.ContainsFunc(replyErrors, func(block dto.AiReplyErrorBlock) bool {
		return block.Type == "reply_error" && block.Code == "TOOL_OUTCOME_UNKNOWN"
	}) {
		return false
	}
	return !slices.ContainsFunc(parseAiApprovalOutcomes(raw), func(block dto.AiApprovalOutcomeBlock) bool {
		return block.Execution == "unknown"
	})
}

// parseAiApprovalOutcomes 解析同一轮回复中的全部审批决定，忽略其他业务块结构。
func parseAiApprovalOutcomes(raw string) []dto.AiApprovalOutcomeBlock {
	var blocks []json.RawMessage
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil {
		return nil
	}
	var outcomes []dto.AiApprovalOutcomeBlock
	for _, rawBlock := range blocks {
		var block dto.AiApprovalOutcomeBlock
		if err := json.Unmarshal(rawBlock, &block); err == nil && block.Type == "approval_outcome" {
			outcomes = append(outcomes, block)
		}
	}
	return outcomes
}
