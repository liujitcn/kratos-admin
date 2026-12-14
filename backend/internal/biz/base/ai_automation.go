package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3/log"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/automation"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/notification"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gen"
	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AiAutomationCase 管理本人计划、持久化执行及现有 AI 执行链的调度。
type AiAutomationCase struct {
	*biz.BaseCase
	*data.AiAutomationRepository
	tx            data.Transaction
	runRepo       *data.AiAutomationRunRepository
	userRepo      *data.BaseUserRepository
	aiSessionCase *AiSessionCase
	aiMessageCase *AiMessageCase
	loginCase     *LoginCase
	pluginCase    *AiPluginCase
	workers       chan struct{}
}

// NewAiAutomationCase 创建自动化业务并复用现有会话、身份和工具运行时。
func NewAiAutomationCase(baseCase *biz.BaseCase, tx data.Transaction, automationRepo *data.AiAutomationRepository, runRepo *data.AiAutomationRunRepository, userRepo *data.BaseUserRepository, sessionCase *AiSessionCase, messageCase *AiMessageCase, loginCase *LoginCase, pluginCase *AiPluginCase) *AiAutomationCase {
	c := &AiAutomationCase{BaseCase: baseCase, AiAutomationRepository: automationRepo, tx: tx, runRepo: runRepo, userRepo: userRepo, aiSessionCase: sessionCase, aiMessageCase: messageCase, loginCase: loginCase, pluginCase: pluginCase, workers: make(chan struct{}, 4)}
	messageCase.automationCase = c
	return c
}

// ListAiAutomation 只查询当前租户当前用户的计划，并汇总待确认数量。
func (c *AiAutomationCase) ListAiAutomation(ctx context.Context, req *basev1.ListAiAutomationRequest) (*basev1.ListAiAutomationResponse, error) {
	auth, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.Query(ctx).AiAutomation
	opts := []repository.QueryOption{repository.Where(query.OwnerUserID.Eq(auth.UserId)), repository.Order(query.UpdatedAt.Desc(), query.ID.Desc())}
	if req.Status != "" && req.Status != "attention" {
		opts = append(opts, repository.Where(query.Status.Eq(req.Status)))
	} else {
		opts = append(opts, repository.Where(query.Status.Neq("archived")))
	}
	var rows []*models.AiAutomation
	rows, err = c.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	result := &basev1.ListAiAutomationResponse{Automations: make([]*basev1.AiAutomation, 0, len(rows))}
	for _, row := range rows {
		if req.Keyword != "" && !strings.Contains(strings.ToLower(row.Name+" "+row.Prompt), strings.ToLower(req.Keyword)) {
			continue
		}
		var item *basev1.AiAutomation
		item, err = c.automationDTO(ctx, row)
		if err != nil {
			return nil, err
		}
		if req.Status == "attention" && row.Problem == "" && (item.LastRun == nil || item.LastRun.Status != "waiting_approval") {
			continue
		}
		result.Automations = append(result.Automations, item)
	}
	runQuery := c.runRepo.Query(ctx).AiAutomationRun
	var count int64
	count, err = runQuery.WithContext(ctx).Where(runQuery.OwnerUserID.Eq(auth.UserId), runQuery.Status.Eq("waiting_approval")).Count()
	result.PendingCount = int32(count)
	return result, err
}

// CountAiAutomation 统计当前租户当前用户的自动化任务与待确认执行数量。
func (c *AiAutomationCase) CountAiAutomation(ctx context.Context, req *basev1.CountAiAutomationRequest) (*basev1.CountAiAutomationResponse, error) {
	auth, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.Query(ctx).AiAutomation
	total, err := query.WithContext(ctx).Where(query.OwnerUserID.Eq(auth.UserId), query.Status.Neq("archived")).Count()
	if err != nil {
		return nil, err
	}
	runQuery := c.runRepo.Query(ctx).AiAutomationRun
	pending, err := runQuery.WithContext(ctx).Where(runQuery.OwnerUserID.Eq(auth.UserId), runQuery.Status.Eq("waiting_approval")).Count()
	if err != nil {
		return nil, err
	}
	return &basev1.CountAiAutomationResponse{Total: int32(total), PendingCount: int32(pending)}, nil
}

// GetAiAutomation 按本人归属查询计划详情。
func (c *AiAutomationCase) GetAiAutomation(ctx context.Context, req *basev1.GetAiAutomationRequest) (*basev1.AiAutomation, error) {
	row, err := c.ownedAutomation(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return c.automationDTO(ctx, row)
}

// PreviewAiAutomationSchedule 使用与后台派发相同的算法预览未来三次时间。
func (c *AiAutomationCase) PreviewAiAutomationSchedule(ctx context.Context, req *basev1.PreviewAiAutomationScheduleRequest) (*basev1.PreviewAiAutomationScheduleResponse, error) {
	times, err := automation.Preview(req.Schedule, time.Now(), 3)
	if err != nil {
		return nil, errorsx.InvalidArgument("计划时间不合法").WithCause(err)
	}
	result := &basev1.PreviewAiAutomationScheduleResponse{Timezone: req.Schedule.Timezone}
	for _, at := range times {
		result.Times = append(result.Times, timestamppb.New(at))
	}
	return result, nil
}

// CreateAiAutomation 按当前用户权限和管理工具配置创建启用计划。
func (c *AiAutomationCase) CreateAiAutomation(ctx context.Context, req *basev1.CreateAiAutomationRequest) (*basev1.AiAutomation, error) {
	auth, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var row *models.AiAutomation
	row, err = automationModel(req.Automation)
	if err != nil {
		return nil, err
	}
	if err = c.validateAutomationDependencies(ctx, req.Automation, "admin"); err != nil {
		return nil, err
	}
	var times []time.Time
	times, err = automation.Preview(req.Automation.Schedule, time.Now(), 1)
	if err != nil {
		return nil, errorsx.InvalidArgument("计划时间不合法").WithCause(err)
	}
	now := time.Now()
	row.TenantID = auth.TenantId
	row.OwnerUserID = auth.UserId
	row.Terminal = "admin"
	row.Status = "active"
	row.Revision = 1
	row.NextFireAt = times[0].UnixMilli()
	row.CreatedAt = now
	row.CreatedBy = auth.UserId
	row.UpdatedBy = auth.UserId
	if err = c.Create(ctx, row); err != nil {
		return nil, err
	}
	return c.automationDTO(ctx, row)
}

// UpdateAiAutomation 按修订更新；执行中拒绝编辑，排队和等待审批的旧配置作废。
func (c *AiAutomationCase) UpdateAiAutomation(ctx context.Context, req *basev1.UpdateAiAutomationRequest) (*basev1.AiAutomation, error) {
	row, err := c.ownedAutomation(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	var updated *models.AiAutomation
	updated, err = automationModel(req.Automation)
	if err != nil {
		return nil, err
	}
	if err = c.validateAutomationDependencies(ctx, req.Automation, row.Terminal); err != nil {
		return nil, err
	}
	var times []time.Time
	times, err = automation.Preview(req.Automation.Schedule, time.Now(), 1)
	if err != nil {
		return nil, errorsx.InvalidArgument("计划时间不合法").WithCause(err)
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var locked *models.AiAutomation
		locked, err = c.lockAutomation(txCtx, row.ID)
		if err != nil {
			return err
		}
		if locked.Revision != req.Revision || locked.Status == "archived" {
			return errorsx.Conflict("计划已变化，请刷新后重试")
		}
		if err = c.invalidateAutomationRun(txCtx, locked, true); err != nil {
			return err
		}
		query := c.Query(txCtx).AiAutomation
		_, err = query.WithContext(txCtx).Where(query.ID.Eq(row.ID)).UpdateSimple(query.Name.Value(updated.Name), query.Prompt.Value(updated.Prompt), query.Schedule.Value(updated.Schedule), query.ProviderID.Value(updated.ProviderID), query.ModelName.Value(updated.ModelName), query.KnowledgeBaseIds.Value(updated.KnowledgeBaseIds), query.Plugins.Value(updated.Plugins), query.Revision.Value(locked.Revision+1), query.NextFireAt.Value(times[0].UnixMilli()), query.Problem.Value(""), query.UpdatedBy.Value(row.OwnerUserID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return c.GetAiAutomation(ctx, &basev1.GetAiAutomationRequest{Id: req.Id})
}

// SetAiAutomationStatus 暂停、恢复或归档，恢复须无活动执行且仅安排未来时隙。
func (c *AiAutomationCase) SetAiAutomationStatus(ctx context.Context, req *basev1.SetAiAutomationStatusRequest) (*basev1.AiAutomation, error) {
	if req.Status != "active" && req.Status != "paused" && req.Status != "archived" {
		return nil, errorsx.InvalidArgument("计划状态不合法")
	}
	row, err := c.ownedAutomation(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	next := int64(0)
	if req.Status == "active" {
		var form *basev1.AiAutomationForm
		form, err = automationConfiguration(row)
		if err != nil {
			return nil, err
		}
		if err = c.validateAutomationDependencies(ctx, form, row.Terminal); err != nil {
			return nil, err
		}
		var times []time.Time
		times, err = automation.Preview(form.Schedule, time.Now(), 1)
		if err != nil {
			return nil, errorsx.InvalidArgument("计划时间不合法").WithCause(err)
		}
		next = times[0].UnixMilli()
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var locked *models.AiAutomation
		locked, err = c.lockAutomation(txCtx, row.ID)
		if err != nil {
			return err
		}
		if locked.Revision != req.Revision || locked.Status == "archived" {
			return errorsx.Conflict("计划已变化，请刷新后重试")
		}
		if req.Status == "active" && locked.ActiveRunID != 0 {
			return errorsx.Conflict("此计划仍有执行或待确认事项，请结束后再恢复")
		}
		if req.Status != "active" {
			if err = c.invalidateAutomationRun(txCtx, locked, req.Status == "archived"); err != nil {
				return err
			}
		}
		query := c.Query(txCtx).AiAutomation
		_, err = query.WithContext(txCtx).Where(query.ID.Eq(row.ID)).UpdateSimple(query.Status.Value(req.Status), query.Revision.Value(locked.Revision+1), query.NextFireAt.Value(next), query.Problem.Value(""), query.UpdatedBy.Value(row.OwnerUserID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return c.GetAiAutomation(ctx, &basev1.GetAiAutomationRequest{Id: req.Id})
}

// RunAiAutomation 按本人计划的工具能力配置幂等入队，不改变计划启用状态。
func (c *AiAutomationCase) RunAiAutomation(ctx context.Context, req *basev1.RunAiAutomationRequest) (*basev1.AiAutomationRun, error) {
	row, err := c.ownedAutomation(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if len(req.RequestKey) == 0 || len(req.RequestKey) > 64 {
		return nil, errorsx.InvalidArgument("请求幂等键不合法")
	}
	var form *basev1.AiAutomationForm
	form, err = automationConfiguration(row)
	if err != nil {
		return nil, err
	}
	if err = c.validateAutomationDependencies(ctx, form, row.Terminal); err != nil {
		return nil, err
	}
	var run *models.AiAutomationRun
	run, err = c.enqueueAutomation(ctx, row.ID, req.Revision, "manual:"+req.RequestKey, row.Terminal, 0, time.Now())
	if err != nil {
		return nil, err
	}
	return c.automationRunDTO(ctx, run)
}

// ListAiAutomationRun 查询本人执行记录，保留已删除结果会话的审计。
func (c *AiAutomationCase) ListAiAutomationRun(ctx context.Context, req *basev1.ListAiAutomationRunRequest) (*basev1.ListAiAutomationRunResponse, error) {
	auth, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.runRepo.Query(ctx).AiAutomationRun
	opts := []repository.QueryOption{repository.Where(query.OwnerUserID.Eq(auth.UserId)), repository.Order(query.ID.Desc()), repository.Limit(int(min(max(req.Limit, 1), 100)))}
	if req.Limit == 0 {
		opts[len(opts)-1] = repository.Limit(50)
	}
	if req.AutomationId != "" {
		var id int64
		id, err = strconv.ParseInt(req.AutomationId, 10, 64)
		if err != nil || id <= 0 {
			return nil, errorsx.InvalidArgument("任务编号不合法")
		}
		opts = append(opts, repository.Where(query.AutomationID.Eq(id)))
	}
	var rows []*models.AiAutomationRun
	rows, err = c.runRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	result := &basev1.ListAiAutomationRunResponse{Runs: make([]*basev1.AiAutomationRun, 0, len(rows))}
	for _, row := range rows {
		var run *basev1.AiAutomationRun
		run, err = c.automationRunDTO(ctx, row)
		if err != nil {
			return nil, err
		}
		result.Runs = append(result.Runs, run)
	}
	return result, nil
}

// GetAiAutomationRun 查询本人单次执行详情。
func (c *AiAutomationCase) GetAiAutomationRun(ctx context.Context, req *basev1.GetAiAutomationRunRequest) (*basev1.AiAutomationRun, error) {
	row, err := c.ownedAutomationRun(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return c.automationRunDTO(ctx, row)
}

// StopAiAutomationRun 只停止本人本次执行，已发出的远端操作等待明确结果。
func (c *AiAutomationCase) StopAiAutomationRun(ctx context.Context, req *basev1.StopAiAutomationRunRequest) (*basev1.AiAutomationRun, error) {
	run, err := c.ownedAutomationRun(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		plan, err := c.lockAutomation(txCtx, run.AutomationID)
		if err != nil {
			return err
		}
		var current *models.AiAutomationRun
		current, err = c.runRepo.FindByID(txCtx, run.ID)
		if err != nil {
			return err
		}
		if current.Status == "queued" || current.Status == "waiting_approval" {
			return c.cancelIdleAutomationRun(txCtx, plan, current)
		}
		if current.Status != "running" {
			return nil
		}
		query := c.runRepo.Query(txCtx).AiAutomationRun
		_, err = query.WithContext(txCtx).Where(query.ID.Eq(run.ID), query.Status.Eq("running")).UpdateSimple(query.CancelRequested.Value(1))
		return err
	})
	if err != nil {
		return nil, err
	}
	return c.GetAiAutomationRun(ctx, &basev1.GetAiAutomationRunRequest{Id: req.Id})
}

// ContinueAiAutomationRun 从终态结果创建普通讨论，保留原结果引用并移除旧许可和动作。
func (c *AiAutomationCase) ContinueAiAutomationRun(ctx context.Context, req *basev1.ContinueAiAutomationRunRequest) (*basev1.CreateAiSessionResponse, error) {
	run, err := c.ownedAutomationRun(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if run.Status == "queued" || run.Status == "running" || run.Status == "waiting_approval" {
		return nil, errorsx.Conflict("请等待本次执行结束后继续讨论")
	}
	if run.SessionID <= 0 {
		return nil, errorsx.ResourceNotFound("本次执行没有结果会话")
	}
	source, err := c.aiSessionCase.FindCurrentUserSessionByRawID(ctx, strconv.FormatInt(run.SessionID, 10))
	if err != nil {
		return nil, err
	}
	terminal := ai.NormalizeTerminalEnum(source.Terminal)
	var session *basev1.AiSession
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		session, err = c.aiSessionCase.CreateAiSession(txCtx, &basev1.CreateAiSessionRequest{Terminal: terminal, Title: "讨论 · " + source.Title, Plugins: make([]*basev1.AiPluginSelection, 0)})
		if err != nil {
			return err
		}
		var id int64
		id, err = strconv.ParseInt(session.Id, 10, 64)
		if err != nil {
			return err
		}
		query := c.aiSessionCase.Query(txCtx).AiSession
		_, err = query.WithContext(txCtx).Where(query.ID.Eq(id)).UpdateSimple(query.ResultReferenceID.Value(source.ID))
		if err != nil {
			return err
		}
		messages := c.aiMessageCase.aiMessageRepo.Query(txCtx).AiMessage
		var previous []*models.AiMessage
		previous, err = c.aiMessageCase.aiMessageRepo.List(txCtx, repository.Where(messages.SessionID.Eq(source.ID)), repository.Where(messages.TenantID.Eq(source.TenantID)), repository.Where(messages.UserID.Eq(source.UserID)), repository.Where(messages.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS))), repository.Order(messages.ID.Asc()))
		if err != nil {
			return err
		}
		now := time.Now()
		for _, message := range previous {
			output := ai.ParseOutputContent(message.OutputContent)
			if output.Content == "" {
				continue
			}
			model := &models.AiMessage{TenantID: source.TenantID, SessionID: id, UserID: source.UserID, InputContent: ai.MarshalInputContentPayload(ai.InputContentPayload{Kind: ai.KindText, Content: "继续讨论自动化结果"}), OutputContent: ai.MarshalReplyContent(&ai.Response{Content: output.Content}), Attachments: "[]", Tools: "[]", Token: "{}", Status: int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS), CreatedAt: now}
			if err = c.aiMessageCase.aiMessageRepo.Create(txCtx, model); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &basev1.CreateAiSessionResponse{Session: session}, nil
}

// ownedAutomation 统一计划编号与本人归属边界。
func (c *AiAutomationCase) ownedAutomation(ctx context.Context, rawID string) (*models.AiAutomation, error) {
	auth, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	id, err = strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return nil, errorsx.InvalidArgument("任务编号不合法")
	}
	query := c.Query(ctx).AiAutomation
	var row *models.AiAutomation
	row, err = c.Find(ctx, repository.Where(query.ID.Eq(id)), repository.Where(query.OwnerUserID.Eq(auth.UserId)))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("自动化计划不存在")
	}
	return row, err
}

// ownedAutomationRun 统一执行编号与本人归属边界。
func (c *AiAutomationCase) ownedAutomationRun(ctx context.Context, rawID string) (*models.AiAutomationRun, error) {
	auth, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	id, err = strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return nil, errorsx.InvalidArgument("执行编号不合法")
	}
	query := c.runRepo.Query(ctx).AiAutomationRun
	var row *models.AiAutomationRun
	row, err = c.runRepo.Find(ctx, repository.Where(query.ID.Eq(id)), repository.Where(query.OwnerUserID.Eq(auth.UserId)))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("执行记录不存在")
	}
	return row, err
}

// lockAutomation 锁定计划行，统一调度、手动入队和配置修改的竞争顺序。
func (c *AiAutomationCase) lockAutomation(ctx context.Context, id int64) (*models.AiAutomation, error) {
	query := c.Query(ctx).AiAutomation
	return query.WithContext(ctx).Where(query.ID.Eq(id)).Clauses(clause.Locking{Strength: "UPDATE"}).First()
}

// automationDTO 返回配置和最近一次记录，不携带外部凭据。
func (c *AiAutomationCase) automationDTO(ctx context.Context, row *models.AiAutomation) (*basev1.AiAutomation, error) {
	form, err := automationConfiguration(row)
	if err != nil {
		return nil, err
	}
	item := &basev1.AiAutomation{Id: strconv.FormatInt(row.ID, 10), Configuration: form, Status: row.Status, Revision: row.Revision, Problem: row.Problem, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if row.NextFireAt > 0 {
		item.NextFireAt = timestamppb.New(time.UnixMilli(row.NextFireAt))
	}
	if row.ActiveRunID > 0 {
		item.ActiveRunId = strconv.FormatInt(row.ActiveRunID, 10)
	}
	query := c.runRepo.Query(ctx).AiAutomationRun
	var run *models.AiAutomationRun
	run, err = c.runRepo.Find(ctx, repository.Where(query.AutomationID.Eq(row.ID)), repository.Order(query.ID.Desc()), repository.Limit(1))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return item, nil
	}
	if err != nil {
		return nil, err
	}
	item.LastRun, err = c.automationRunDTO(ctx, run)
	return item, err
}

// automationRunDTO 返回冻结配置及结果会话可用性。
func (c *AiAutomationCase) automationRunDTO(ctx context.Context, row *models.AiAutomationRun) (*basev1.AiAutomationRun, error) {
	form := &basev1.AiAutomationForm{}
	err := json.Unmarshal([]byte(row.Configuration), form)
	if err != nil {
		return nil, errorsx.Internal("执行配置损坏").WithCause(err)
	}
	item := &basev1.AiAutomationRun{Id: strconv.FormatInt(row.ID, 10), AutomationId: strconv.FormatInt(row.AutomationID, 10), Revision: row.Revision, Configuration: form, Terminal: row.Terminal, Trigger: row.Trigger, Status: row.Status, Summary: row.Summary, ErrorCode: row.ErrorCode, ResultUnknown: row.ResultUnknown != 0, CancelRequested: row.CancelRequested != 0, CreatedAt: timestamppb.New(row.CreatedAt)}
	if row.ScheduledFor > 0 {
		item.ScheduledFor = timestamppb.New(time.UnixMilli(row.ScheduledFor))
	}
	if row.StartedAt > 0 {
		item.StartedAt = timestamppb.New(time.UnixMilli(row.StartedAt))
	}
	if row.FinishedAt > 0 {
		item.FinishedAt = timestamppb.New(time.UnixMilli(row.FinishedAt))
	}
	if row.SessionID > 0 {
		item.SessionId = strconv.FormatInt(row.SessionID, 10)
		sessionQuery := c.aiSessionCase.Query(ctx).AiSession
		var count int64
		count, err = c.aiSessionCase.Count(ctx, repository.Where(sessionQuery.ID.Eq(row.SessionID)), repository.Where(sessionQuery.TenantID.Eq(row.TenantID)), repository.Where(sessionQuery.UserID.Eq(row.OwnerUserID)))
		if err != nil {
			return nil, err
		}
		item.SessionDeleted = count == 0
	}
	return item, nil
}

// claimAutomationApproval 与消息审批共用事务，消费前锁定任务并重新核实 owner 和配置。
func (c *AiAutomationCase) claimAutomationApproval(ctx context.Context, session *models.AiSession) (*models.AiAutomationRun, error) {
	plan, err := c.lockAutomation(ctx, session.AutomationID)
	if err != nil {
		return nil, err
	}
	var run *models.AiAutomationRun
	run, err = c.runRepo.FindByID(ctx, session.AutomationRunID)
	if err != nil {
		return nil, err
	}
	if run.TenantID != session.TenantID || run.OwnerUserID != session.UserID || run.SessionID != session.ID || run.AutomationID != plan.ID || plan.ActiveRunID != run.ID || plan.Revision != run.Revision || run.Status != "waiting_approval" || run.CancelRequested != 0 || plan.Status == "archived" {
		return nil, errorsx.Conflict("本次自动化确认已失效")
	}
	var ownerCtx context.Context
	ownerCtx, err = c.automationOwnerContext(ctx, run)
	if err != nil {
		return nil, err
	}
	form := &basev1.AiAutomationForm{}
	if err = json.Unmarshal([]byte(run.Configuration), form); err != nil {
		return nil, err
	}
	if err = c.validateAutomationDependencies(ownerCtx, form, run.Terminal); err != nil {
		return nil, err
	}
	query := c.runRepo.Query(ctx).AiAutomationRun
	now := time.Now()
	var result gen.ResultInfo
	result, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq("waiting_approval"), query.LeaseVersion.Eq(run.LeaseVersion), query.CancelRequested.Eq(0)).UpdateSimple(query.Status.Value("running"), query.LeaseVersion.Value(run.LeaseVersion+1), query.LeaseUntil.Value(now.Add(automationLeaseLifetime).UnixMilli()))
	if err != nil {
		return nil, err
	}
	if result.RowsAffected != 1 {
		return nil, errorsx.Conflict("本次自动化已被处理")
	}
	run.Status = "running"
	run.LeaseVersion++
	run.LeaseUntil = now.Add(automationLeaseLifetime).UnixMilli()
	return run, nil
}

// bindAutomationApproval 为已领取的确认续租并绑定执行标识。
func (c *AiAutomationCase) bindAutomationApproval(ctx context.Context, run *models.AiAutomationRun) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	ctx = automation.ContextWithExecution(ctx, automation.Execution{RunID: run.ID, LeaseVersion: run.LeaseVersion})
	go c.heartbeatAutomation(ctx, run, cancel, ctx.Done())
	return ctx, cancel
}

// lockAutomationExecution 在同一结果事务内锁定任务和运行，拒绝旧 worker 回写。
func (c *AiAutomationCase) lockAutomationExecution(ctx context.Context, execution automation.Execution, pending bool) error {
	run, err := c.runRepo.FindByID(ctx, execution.RunID)
	if err != nil {
		return err
	}
	var plan *models.AiAutomation
	plan, err = c.lockAutomation(ctx, run.AutomationID)
	if err != nil {
		return err
	}
	query := c.runRepo.Query(ctx).AiAutomationRun
	run, err = query.WithContext(ctx).Where(query.ID.Eq(execution.RunID)).Clauses(clause.Locking{Strength: "UPDATE"}).First()
	if err != nil {
		return err
	}
	if run.LeaseVersion != execution.LeaseVersion || run.Status != "running" || run.LeaseUntil <= time.Now().UnixMilli() || plan.ActiveRunID != run.ID {
		return errorsx.Conflict("自动化租约已失效，不能回写结果")
	}
	if pending && (run.CancelRequested != 0 || plan.Revision != run.Revision || plan.Status == "archived") {
		return errorsx.Conflict("自动化已停止，不能创建新的确认")
	}
	return nil
}

const automationLeaseLifetime = 90 * time.Second

// enqueueAutomation 在计划行锁内实现手动幂等和同一任务单活动执行。
func (c *AiAutomationCase) enqueueAutomation(ctx context.Context, id, revision int64, key, terminal string, slot int64, now time.Time) (*models.AiAutomationRun, error) {
	var run *models.AiAutomationRun
	err := c.tx.Transaction(ctx, func(txCtx context.Context) error {
		row, err := c.lockAutomation(txCtx, id)
		if err != nil {
			return err
		}
		query := c.runRepo.Query(txCtx).AiAutomationRun
		run, err = query.WithContext(txCtx).Where(query.AutomationID.Eq(id), query.RequestKey.Eq(key)).First()
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if row.Revision != revision || row.Status == "archived" {
			return errorsx.Conflict("计划已变化，请刷新后重试")
		}
		if row.ActiveRunID != 0 {
			return errorsx.Conflict("此计划仍有执行或待确认事项").WithMetadata(map[string]string{"active_run_id": strconv.FormatInt(row.ActiveRunID, 10)})
		}
		run, err = c.newAutomationRun(txCtx, row, key, terminal, slot, "queued", "", now)
		if err != nil {
			return err
		}
		planQuery := c.Query(txCtx).AiAutomation
		_, err = planQuery.WithContext(txCtx).Where(planQuery.ID.Eq(id)).UpdateSimple(planQuery.ActiveRunID.Value(run.ID))
		return err
	})
	return run, err
}

// dispatchAutomation 原子领取到期时隙，错过或上轮占用均保留跳过记录。
func (c *AiAutomationCase) dispatchAutomation(ctx context.Context, id int64, now time.Time) (bool, error) {
	claimed := false
	err := c.tx.Transaction(ctx, func(txCtx context.Context) error {
		row, err := c.lockAutomation(txCtx, id)
		if err != nil {
			return err
		}
		if row.Status != "active" || row.NextFireAt <= 0 || row.NextFireAt > now.UnixMilli() {
			return nil
		}
		slot := row.NextFireAt
		var scheduleTimes []time.Time
		var form *basev1.AiAutomationForm
		form, err = automationConfiguration(row)
		if err != nil {
			return err
		}
		next := int64(0)
		status := row.Status
		if form.Schedule.Frequency == "once" {
			status = "paused"
		} else {
			scheduleTimes, err = automation.Preview(form.Schedule, now, 1)
			if err != nil {
				return err
			}
			next = scheduleTimes[0].UnixMilli()
		}
		runStatus := "queued"
		reason := ""
		if now.UnixMilli()-slot >= time.Minute.Milliseconds() {
			runStatus = "skipped"
			reason = "MISSED_SCHEDULE"
		} else if row.ActiveRunID != 0 {
			runStatus = "skipped"
			reason = "PREVIOUS_RUN_ACTIVE"
		}
		var run *models.AiAutomationRun
		run, err = c.newAutomationRun(txCtx, row, "scheduled:"+strconv.FormatInt(slot, 10), row.Terminal, slot, runStatus, reason, now)
		if err != nil {
			return err
		}
		query := c.Query(txCtx).AiAutomation
		updates := []field.AssignExpr{query.NextFireAt.Value(next), query.LastScheduledAt.Value(slot), query.Status.Value(status)}
		if runStatus == "queued" {
			updates = append(updates, query.ActiveRunID.Value(run.ID))
			claimed = true
		}
		_, err = query.WithContext(txCtx).Where(query.ID.Eq(id)).UpdateSimple(updates...)
		return err
	})
	return claimed, err
}

// newAutomationRun 保存不可变配置及统一唯一请求键，不存凭据。
func (c *AiAutomationCase) newAutomationRun(ctx context.Context, row *models.AiAutomation, key, terminal string, slot int64, status, reason string, now time.Time) (*models.AiAutomationRun, error) {
	form, err := automationConfiguration(row)
	if err != nil {
		return nil, err
	}
	var configuration []byte
	configuration, err = json.Marshal(form)
	if err != nil {
		return nil, err
	}
	trigger := "manual"
	if slot > 0 {
		trigger = "scheduled"
	}
	run := &models.AiAutomationRun{AutomationID: row.ID, TenantID: row.TenantID, OwnerUserID: row.OwnerUserID, Revision: row.Revision, Configuration: string(configuration), Terminal: terminal, Trigger: trigger, ScheduledFor: slot, RequestKey: key, Status: status, ErrorCode: reason, CreatedAt: now, CreatedBy: row.OwnerUserID, UpdatedBy: row.OwnerUserID}
	if status == "skipped" {
		run.FinishedAt = now.UnixMilli()
		run.Summary = "本次时隙已跳过"
	}
	if err = c.runRepo.Create(ctx, run); err != nil {
		return nil, err
	}
	return run, nil
}

// claimAutomationRun 在计划锁内领取排队执行，避免与停止或编辑交错释放名额。
func (c *AiAutomationCase) claimAutomationRun(ctx context.Context, id int64, now time.Time) (*models.AiAutomationRun, error) {
	row, err := c.runRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		plan, err := c.lockAutomation(txCtx, row.AutomationID)
		if err != nil {
			return err
		}
		row, err = c.runRepo.FindByID(txCtx, id)
		if err != nil {
			return err
		}
		if plan.ActiveRunID != id || plan.Revision != row.Revision || plan.Status == "archived" {
			return errorsx.Conflict("计划或执行已失效")
		}
		query := c.runRepo.Query(txCtx).AiAutomationRun
		var result gen.ResultInfo
		result, err = query.WithContext(txCtx).Where(query.ID.Eq(id), query.Status.Eq("queued"), query.LeaseVersion.Eq(row.LeaseVersion), query.CancelRequested.Eq(0)).UpdateSimple(query.Status.Value("running"), query.LeaseVersion.Value(row.LeaseVersion+1), query.LeaseUntil.Value(now.Add(automationLeaseLifetime).UnixMilli()), query.StartedAt.Value(now.UnixMilli()))
		if err != nil {
			return err
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("执行已由其他实例领取或停止")
		}
		row.Status = "running"
		row.LeaseVersion++
		row.LeaseUntil = now.Add(automationLeaseLifetime).UnixMilli()
		row.StartedAt = now.UnixMilli()
		return nil
	})
	return row, err
}

// completeAutomationRun 在计划锁内复查停止和 fencing，保存等待或终态并按需释放名额。
func (c *AiAutomationCase) completeAutomationRun(ctx context.Context, run *models.AiAutomationRun, status, summary, code string, unknown bool, now time.Time) error {
	return c.tx.Transaction(ctx, func(txCtx context.Context) error {
		_, err := c.lockAutomation(txCtx, run.AutomationID)
		if err != nil {
			return err
		}
		query := c.runRepo.Query(txCtx).AiAutomationRun
		var current *models.AiAutomationRun
		current, err = query.WithContext(txCtx).Where(query.ID.Eq(run.ID)).Clauses(clause.Locking{Strength: "UPDATE"}).First()
		if err != nil {
			return err
		}
		if current.CancelRequested != 0 {
			status, summary, code = "canceled", "本次执行已停止", ""
		}
		if current.ToolStarted > 0 || unknown {
			status, summary, code = "unknown", "工具已发出但结果未确认，请核对业务结果", "TOOL_RESULT_UNKNOWN"
			unknown = true
		}
		unknownValue := int32(0)
		if unknown {
			unknownValue = 1
		}
		var result gen.ResultInfo
		conditions := []gen.Condition{query.ID.Eq(run.ID), query.LeaseVersion.Eq(run.LeaseVersion), query.Status.In("queued", "running", "waiting_approval")}
		if run.Status == "running" {
			conditions = append(conditions, query.LeaseUntil.Gt(now.UnixMilli()))
		}
		if status == "waiting_approval" {
			result, err = query.WithContext(txCtx).Where(conditions...).UpdateSimple(query.Status.Value(status), query.Summary.Value(summary), query.LeaseUntil.Value(0), query.Notified.Value(0))
			if err != nil {
				return err
			}
			if result.RowsAffected != 1 {
				return errorsx.Conflict("执行租约或状态已失效")
			}
			return nil
		}
		result, err = query.WithContext(txCtx).Where(conditions...).UpdateSimple(query.Status.Value(status), query.Summary.Value(string([]rune(summary)[:min(len([]rune(summary)), 1000)])), query.ErrorCode.Value(code), query.ResultUnknown.Value(unknownValue), query.FinishedAt.Value(now.UnixMilli()), query.LeaseUntil.Value(0), query.Notified.Value(0))
		if err != nil {
			return err
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("执行租约或状态已失效")
		}
		if err = c.closeAutomationMessages(txCtx, run, summary); err != nil {
			return err
		}
		plan := c.Query(txCtx).AiAutomation
		_, err = plan.WithContext(txCtx).Where(plan.ID.Eq(run.AutomationID), plan.ActiveRunID.Eq(run.ID)).UpdateSimple(plan.ActiveRunID.Value(0))
		if err != nil {
			return err
		}
		if code == "DEPENDENCY_UNAVAILABLE" {
			_, err = plan.WithContext(txCtx).Where(plan.ID.Eq(run.AutomationID)).UpdateSimple(plan.Status.Value("paused"), plan.NextFireAt.Value(0), plan.Problem.Value("执行依赖不可用，请检查模型、知识库和插件账号后恢复"))
		}
		return err
	})
}

// invalidateAutomationRun 在计划锁内撤回未开始或等待确认的许可，运行中只请求停止。
func (c *AiAutomationCase) invalidateAutomationRun(ctx context.Context, row *models.AiAutomation, editing bool) error {
	if row.ActiveRunID == 0 {
		return nil
	}
	run, err := c.runRepo.FindByID(ctx, row.ActiveRunID)
	if err != nil {
		return err
	}
	if run.Status == "running" {
		if editing {
			return errorsx.Conflict("执行进行中，请先停止本次并等待结束")
		}
		query := c.runRepo.Query(ctx).AiAutomationRun
		_, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq("running")).UpdateSimple(query.CancelRequested.Value(1))
		return err
	}
	return c.cancelIdleAutomationRun(ctx, row, run)
}

// cancelIdleAutomationRun 作废等待快照及消息并释放名额，不能用于正在调用工具的执行。
func (c *AiAutomationCase) cancelIdleAutomationRun(ctx context.Context, row *models.AiAutomation, run *models.AiAutomationRun) error {
	now := time.Now()
	query := c.runRepo.Query(ctx).AiAutomationRun
	result, err := query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.In("queued", "waiting_approval")).UpdateSimple(query.Status.Value("canceled"), query.CancelRequested.Value(1), query.FinishedAt.Value(now.UnixMilli()), query.LeaseUntil.Value(0), query.Notified.Value(0))
	if err != nil {
		return err
	}
	if result.RowsAffected != 1 {
		return errorsx.Conflict("执行状态已变化，请刷新后重试")
	}
	if err = c.closeAutomationMessages(ctx, run, "本次执行已停止"); err != nil {
		return err
	}
	plan := c.Query(ctx).AiAutomation
	_, err = plan.WithContext(ctx).Where(plan.ID.Eq(row.ID), plan.ActiveRunID.Eq(run.ID)).UpdateSimple(plan.ActiveRunID.Value(0))
	return err
}

// closeAutomationMessages 在终态事务中作废残余许可，保留已提交的结果和进行中的审批记录。
func (c *AiAutomationCase) closeAutomationMessages(ctx context.Context, run *models.AiAutomationRun, summary string) error {
	if run.SessionID <= 0 {
		return nil
	}
	approvals := c.aiMessageCase.aiApprovalRepo.Query(ctx).AiToolApproval
	_, err := approvals.WithContext(ctx).Where(approvals.TenantID.Eq(run.TenantID), approvals.UserID.Eq(run.OwnerUserID), approvals.SessionID.Eq(run.SessionID), approvals.Status.In(aiRunRunning, aiRunPending)).UpdateSimple(approvals.Status.Value(aiRunExpired), approvals.CheckpointData.Value([]byte{}))
	if err != nil {
		return err
	}
	query := c.aiMessageCase.aiMessageRepo.Query(ctx).AiMessage
	active := []gen.Condition{query.TenantID.Eq(run.TenantID), query.UserID.Eq(run.OwnerUserID), query.SessionID.Eq(run.SessionID), query.Status.In(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING), int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL))}
	var messages []*models.AiMessage
	messages, err = query.WithContext(ctx).Where(active...).Find()
	if err != nil {
		return err
	}
	for _, message := range messages {
		output := ai.ParseOutputContent(message.OutputContent)
		output.Content = summary
		output.Approval = nil
		_, err = query.WithContext(ctx).Where(active...).Where(query.ID.Eq(message.ID)).UpdateSimple(query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)), query.OutputContent.Value(ai.MarshalOutputContentPayload(output)))
		if err != nil {
			return err
		}
	}
	return nil
}

// Dispatch 扫描持久化计划并并行执行有限批次，任务记录决定跨实例领取权。
func (c *AiAutomationCase) Dispatch(ctx context.Context) error {
	now := time.Now()
	if err := c.recoverAutomationRuns(ctx, now); err != nil {
		return err
	}
	query := c.Query(ctx).AiAutomation
	rows, err := c.List(ctx, repository.Where(query.Status.Eq("active")), repository.Where(query.NextFireAt.Gt(0)), repository.Where(query.NextFireAt.Lte(now.UnixMilli())), repository.Order(query.NextFireAt.Asc()), repository.Limit(100))
	if err != nil {
		return err
	}
	for _, row := range rows {
		if _, err = c.dispatchAutomation(ctx, row.ID, now); err != nil {
			return err
		}
	}
	runQuery := c.runRepo.Query(ctx).AiAutomationRun
	var queued []*models.AiAutomationRun
	queued, err = c.runRepo.List(ctx, repository.Where(runQuery.Status.Eq("queued")), repository.Order(runQuery.ID.Asc()), repository.Limit(4))
	if err != nil {
		return err
	}
dispatch:
	for _, row := range queued {
		select {
		case c.workers <- struct{}{}:
			go func(id int64) {
				defer func() { <-c.workers }()
				if err := c.executeAutomationRun(ctx, id); err != nil {
					log.Error("AiAutomationRun", "error", err)
				}
			}(row.ID)
		default:
			break dispatch
		}
	}

	return c.notifyAutomationRuns(ctx)
}

// executeAutomationRun 领取后重建 owner 身份，再调用普通消息的同一业务入口。
func (c *AiAutomationCase) executeAutomationRun(ctx context.Context, id int64) error {
	run, err := c.claimAutomationRun(ctx, id, time.Now())
	if err != nil {
		return err
	}
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	ctx, err = c.automationOwnerContext(ctx, run)
	if err != nil {
		return c.completeAutomationRun(context.WithoutCancel(ctx), run, "failed", "所有者权限或依赖已失效", "DEPENDENCY_UNAVAILABLE", false, time.Now())
	}
	form := &basev1.AiAutomationForm{}
	if err = json.Unmarshal([]byte(run.Configuration), form); err != nil {
		return c.completeAutomationRun(ctx, run, "failed", "执行配置损坏", "INVALID_CONFIGURATION", false, time.Now())
	}
	if form.Plugins == nil {
		form.Plugins = make([]*basev1.AiPluginSelection, 0)
	}
	if err = c.validateAutomationDependencies(ctx, form, run.Terminal); err != nil {
		return c.completeAutomationRun(ctx, run, "failed", "模型、知识库或插件账号不可用", "DEPENDENCY_UNAVAILABLE", false, time.Now())
	}
	var pool agent.ToolPool
	pool, err = c.pluginCase.ResolveToolPool(ctx, run.Terminal, form.Plugins)
	if err != nil {
		return c.finishAutomationResponse(context.WithoutCancel(ctx), run, nil, err)
	}
	run.ToolRevision = pool.Revision
	query := c.runRepo.Query(ctx).AiAutomationRun
	var result gen.ResultInfo
	result, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.LeaseVersion.Eq(run.LeaseVersion), query.Status.Eq("running"), query.CancelRequested.Eq(0)).UpdateSimple(query.ToolRevision.Value(pool.Revision))
	if err != nil {
		return c.finishAutomationResponse(context.WithoutCancel(ctx), run, nil, err)
	}
	if result.RowsAffected != 1 {
		return c.finishAutomationResponse(context.WithoutCancel(ctx), run, nil, errorsx.Conflict("执行已停止"))
	}
	ctx = automation.ContextWithExecution(ctx, automation.Execution{RunID: run.ID, LeaseVersion: run.LeaseVersion})
	ctx = agent.ContextWithToolPool(ctx, pool)
	ctx = agent.ContextWithToolExecutionObserver(ctx, c.automationToolObserver(run))
	heartbeatDone := make(chan struct{})
	defer close(heartbeatDone)
	go c.heartbeatAutomation(ctx, run, cancel, heartbeatDone)
	var session *models.AiSession
	session, err = c.createAutomationSession(ctx, run, form)
	if err != nil {
		return c.finishAutomationResponse(context.WithoutCancel(ctx), run, nil, err)
	}
	var response *basev1.SendAiMessageResponse
	response, err = c.aiMessageCase.SendAiMessage(ctx, &basev1.SendAiMessageRequest{SessionId: strconv.FormatInt(session.ID, 10), Content: form.Prompt, ProviderId: form.ProviderId, ModelName: form.ModelName, KnowledgeBaseIds: form.KnowledgeBaseIds})
	finishCtx := context.WithoutCancel(ctx)
	if err != nil {
		return c.finishAutomationResponse(finishCtx, run, nil, err)
	}
	return c.finishAutomationResponse(finishCtx, run, response, nil)
}

// automationOwnerContext 重新加载用户与当前角色、部门、租户，后台不保存 JWT。
func (c *AiAutomationCase) automationOwnerContext(ctx context.Context, run *models.AiAutomationRun) (context.Context, error) {
	user, err := c.userRepo.FindByID(ctx, run.OwnerUserID)
	if err != nil {
		return ctx, err
	}
	if user.TenantID != run.TenantID {
		return ctx, errorsx.PermissionDenied("执行所有者租户已变化")
	}
	var auth *authdata.UserTokenPayload
	auth, err = c.loginCase.buildAuthInfo(ctx, user)
	if err != nil {
		return ctx, err
	}
	return agent.ContextWithTerminal(engine.ContextWithAuthClaims(ctx, auth.MakeAuthClaims()), run.Terminal), nil
}

// validateAutomationDependencies 显式依赖失效直接拒绝，禁止静默更换模型或连接。
func (c *AiAutomationCase) validateAutomationDependencies(ctx context.Context, form *basev1.AiAutomationForm, terminal string) error {
	selection, err := c.aiMessageCase.aiRuntime.SelectModel(form.ProviderId, form.ModelName)
	if err != nil {
		return errorsx.InvalidArgument("固定模型不可用").WithCause(err)
	}
	if selection.ProviderID != form.ProviderId || selection.ModelName != form.ModelName {
		return errorsx.Conflict("固定模型已变化")
	}
	for _, id := range form.KnowledgeBaseIds {
		if _, err = c.aiMessageCase.aiKnowledgeEngine.GetKnowledge(ctx, id); err != nil {
			return errorsx.PermissionDenied("知识库已不可用").WithCause(err)
		}
	}
	selections := form.Plugins
	if selections == nil {
		selections = make([]*basev1.AiPluginSelection, 0)
	}
	_, err = c.pluginCase.ResolveToolPool(ctx, terminal, selections)
	return err
}

// createAutomationSession 在计划锁内登记独立冻结结果会话与执行引用。
func (c *AiAutomationCase) createAutomationSession(ctx context.Context, run *models.AiAutomationRun, form *basev1.AiAutomationForm) (*models.AiSession, error) {
	var session *models.AiSession
	err := c.tx.Transaction(ctx, func(txCtx context.Context) error {
		plan, err := c.lockAutomation(txCtx, run.AutomationID)
		if err != nil {
			return err
		}
		if plan.Revision != run.Revision || plan.ActiveRunID != run.ID {
			return errorsx.Conflict("计划或执行已失效")
		}
		if err = c.checkAutomationExecution(txCtx, run, false); err != nil {
			return err
		}
		plugins := plan.Plugins
		if plugins == "" {
			plugins = "[]"
		}
		session = &models.AiSession{TenantID: run.TenantID, UserID: run.OwnerUserID, Terminal: ai.TerminalAdmin, Title: "自动化 · " + form.Name, Summary: form.Prompt, Plugins: plugins, AutomationID: plan.ID, AutomationRunID: run.ID, CreatedAt: time.Now()}
		if run.Terminal == "app" {
			session.Terminal = ai.TerminalApp
		}
		if err = c.aiSessionCase.Create(txCtx, session); err != nil {
			return err
		}
		query := c.runRepo.Query(txCtx).AiAutomationRun
		_, err = query.WithContext(txCtx).Where(query.ID.Eq(run.ID), query.LeaseVersion.Eq(run.LeaseVersion)).UpdateSimple(query.SessionID.Value(session.ID))
		return err
	})
	if err == nil {
		run.SessionID = session.ID
	}
	return session, err
}

// checkAutomationExecution 每次模型或工具边界重核 fencing、任务版本与停止标记。
func (c *AiAutomationCase) checkAutomationExecution(ctx context.Context, run *models.AiAutomationRun, markTool bool) error {
	plan, err := c.FindByID(ctx, run.AutomationID)
	if err != nil {
		return err
	}
	if plan.Revision != run.Revision || plan.ActiveRunID != run.ID || plan.Status == "archived" {
		return errorsx.Conflict("自动化配置已变化")
	}
	query := c.runRepo.Query(ctx).AiAutomationRun
	if !markTool {
		_, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq("running"), query.LeaseVersion.Eq(run.LeaseVersion), query.LeaseUntil.Gt(time.Now().UnixMilli()), query.CancelRequested.Eq(0)).First()
		return err
	}
	var result gen.ResultInfo
	result, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq("running"), query.LeaseVersion.Eq(run.LeaseVersion), query.LeaseUntil.Gt(time.Now().UnixMilli()), query.CancelRequested.Eq(0)).UpdateSimple(query.ToolStarted.Add(1))
	if err != nil {
		return err
	}
	if result.RowsAffected != 1 {
		return errorsx.Conflict("自动化执行已停止或租约失效")
	}
	return nil
}

// automationToolObserver 在审批通过后持久化调用中状态，失联或错误不能自动重放。
func (c *AiAutomationCase) automationToolObserver(run *models.AiAutomationRun) agent.ToolExecutionObserver {
	return agent.ToolExecutionObserver{BeforeModel: func(ctx context.Context) error {
		err := c.checkAutomationExecution(ctx, run, false)
		if err != nil {
			return fmt.Errorf("自动化不能继续模型调用: %w: %w", context.Canceled, err)
		}
		return nil
	}, Before: func(ctx context.Context, _ string) error {
		ownerCtx, err := c.automationOwnerContext(ctx, run)
		if err != nil {
			return err
		}
		var original, current *authdata.UserTokenPayload
		original, err = c.GetAuthInfo(ctx)
		if err != nil {
			return err
		}
		current, err = c.GetAuthInfo(ownerCtx)
		if err != nil {
			return err
		}
		if original.RoleId != current.RoleId || original.RoleCode != current.RoleCode || original.DataScope != current.DataScope || original.DeptId != current.DeptId {
			return errorsx.PermissionDenied("执行身份权限已变化，请重新运行")
		}
		return c.checkAutomationExecution(ctx, run, true)
	}}
}

// heartbeatAutomation 定期续租，丢失租约立即停止后续调用。
func (c *AiAutomationCase) heartbeatAutomation(ctx context.Context, run *models.AiAutomationRun, cancel context.CancelFunc, done <-chan struct{}) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			query := c.runRepo.Query(ctx).AiAutomationRun
			now := time.Now()
			result, err := query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq("running"), query.LeaseVersion.Eq(run.LeaseVersion), query.LeaseUntil.Gt(now.UnixMilli())).UpdateSimple(query.LeaseUntil.Value(now.Add(automationLeaseLifetime).UnixMilli()))
			if err != nil || result.RowsAffected != 1 {
				cancel()
				return
			}
		}
	}
}

// finishAutomationResponse 持久化等待或终态；停止与未知结果不能被成功回复覆盖。
func (c *AiAutomationCase) finishAutomationResponse(ctx context.Context, run *models.AiAutomationRun, response *basev1.SendAiMessageResponse, cause error) error {
	current, err := c.runRepo.FindByID(ctx, run.ID)
	if err != nil {
		return err
	}
	if current.LeaseVersion != run.LeaseVersion || current.Status != "running" {
		return errorsx.Conflict("执行已被恢复流程终止")
	}
	status := "succeeded"
	code := ""
	summary := "本次执行已完成，请查看结果"
	if cause != nil {
		status = "failed"
		code = "EXECUTION_FAILED"
		summary = "本次执行失败，请查看记录"
	}
	if response != nil && len(response.Messages) > 0 {
		message := response.Messages[len(response.Messages)-1]
		if message.Status == basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL {
			status = "waiting_approval"
			summary = "等待本人确认本次工具操作"
		}
		if message.Status == basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED {
			status = "failed"
			code = "EXECUTION_FAILED"
			summary = "本次执行失败，请查看记录"
		}
	}
	if current.CancelRequested != 0 {
		status = "canceled"
		summary = "本次执行已停止"
	}
	// 先确认工具结果已随消息持久化，才能解除未知标记；进程中途退出始终保留标记。
	if response != nil && len(response.Messages) > 0 {
		message := response.Messages[len(response.Messages)-1]
		known := len(message.Tools) > 0 && (message.Status == basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS || message.Status == basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL)
		for _, call := range message.Tools {
			if call.Status != "success" {
				known = false
			}
		}
		if known {
			query := c.runRepo.Query(ctx).AiAutomationRun
			_, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.LeaseVersion.Eq(run.LeaseVersion), query.Status.Eq("running"), query.LeaseUntil.Gt(time.Now().UnixMilli())).UpdateSimple(query.ToolStarted.Value(0))
			if err != nil {
				return err
			}
			current.ToolStarted = 0
		}
	}
	unknown := current.ToolStarted > 0
	if unknown {
		status = "unknown"
		code = "TOOL_RESULT_UNKNOWN"
		summary = "工具已发出但结果未确认，请核对业务结果"
	}
	return c.completeAutomationRun(ctx, run, status, summary, code, unknown, time.Now())
}

// recoverAutomationRuns 回收失效租约和过期待确认，不重放已发出的工具。
func (c *AiAutomationCase) recoverAutomationRuns(ctx context.Context, now time.Time) error {
	query := c.runRepo.Query(ctx).AiAutomationRun
	rows, err := c.runRepo.List(ctx, repository.Where(query.Status.In("running", "waiting_approval")), repository.Order(query.ID.Asc()), repository.Limit(200))
	if err != nil {
		return err
	}
	for _, run := range rows {
		expired := run.Status == "running" && run.LeaseUntil <= now.UnixMilli()
		if run.Status == "waiting_approval" {
			approval := c.aiMessageCase.aiApprovalRepo.Query(ctx).AiToolApproval
			var pending int64
			pending, err = c.aiMessageCase.aiApprovalRepo.Count(ctx, repository.Where(approval.TenantID.Eq(run.TenantID)), repository.Where(approval.UserID.Eq(run.OwnerUserID)), repository.Where(approval.SessionID.Eq(run.SessionID)), repository.Where(approval.Status.Eq(aiRunPending)), repository.Where(approval.ExpiresAt.Gt(now)))
			if err != nil {
				return err
			}
			expired = pending == 0
		}
		if !expired {
			continue
		}
		err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
			plan, err := c.lockAutomation(txCtx, run.AutomationID)
			if err != nil {
				return err
			}
			var current *models.AiAutomationRun
			current, err = c.runRepo.FindByID(txCtx, run.ID)
			if err != nil {
				return err
			}
			if current.Status != run.Status || current.LeaseVersion != run.LeaseVersion || (current.Status == "running" && current.LeaseUntil > now.UnixMilli()) {
				return nil
			}
			status := "expired"
			unknown := int32(0)
			code := "EXECUTION_EXPIRED"
			summary := "执行已过期；未确认结果的外部操作请人工核对"
			if current.Status == "waiting_approval" && current.SessionID > 0 {
				code, summary = "APPROVAL_EXPIRED", "本次确认已过期"
				session := &models.AiSession{ID: current.SessionID, TenantID: current.TenantID, UserID: current.OwnerUserID}
				err = c.aiSessionCase.lockAiSession(txCtx, session)
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err == nil && session.AutomationID == current.AutomationID && session.AutomationRunID == current.ID {
					if err = c.aiMessageCase.expireAiPendingApprovals(txCtx, session, now); err != nil {
						return err
					}
				}
			}
			if current.CancelRequested != 0 && current.ToolStarted == 0 {
				status = "canceled"
				code = ""
				summary = "本次执行已停止"
			} else if current.ToolStarted > 0 {
				status = "unknown"
				unknown = 1
				code = "TOOL_RESULT_UNKNOWN"
				summary = "工具已发出但结果未确认，请核对业务结果"
			}
			runQuery := c.runRepo.Query(txCtx).AiAutomationRun
			_, err = runQuery.WithContext(txCtx).Where(runQuery.ID.Eq(run.ID)).UpdateSimple(runQuery.Status.Value(status), runQuery.ResultUnknown.Value(unknown), runQuery.ErrorCode.Value(code), runQuery.Summary.Value(summary), runQuery.LeaseVersion.Value(current.LeaseVersion+1), runQuery.LeaseUntil.Value(0), runQuery.FinishedAt.Value(now.UnixMilli()), runQuery.Notified.Value(0))
			if err != nil {
				return err
			}
			if err = c.closeAutomationMessages(txCtx, current, summary); err != nil {
				return err
			}
			planQuery := c.Query(txCtx).AiAutomation
			_, err = planQuery.WithContext(txCtx).Where(planQuery.ID.Eq(plan.ID), planQuery.ActiveRunID.Eq(run.ID)).UpdateSimple(planQuery.ActiveRunID.Value(0))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// notifyAutomationRuns 独立重试站内提醒，唯一事件键保证不会重新执行任务。
func (c *AiAutomationCase) notifyAutomationRuns(ctx context.Context) error {
	query := c.runRepo.Query(ctx).AiAutomationRun
	rows, err := c.runRepo.List(ctx, repository.Where(query.Status.NotIn("queued", "running")), repository.Where(query.Notified.Eq(0)), repository.Order(query.ID.Asc()), repository.Limit(100))
	if err != nil {
		return err
	}
	for _, run := range rows {
		actionParams, err := json.Marshal(map[string]string{"automation_id": strconv.FormatInt(run.AutomationID, 10), "run_id": strconv.FormatInt(run.ID, 10), "session_id": strconv.FormatInt(run.SessionID, 10)})
		if err != nil {
			return err
		}
		_, err = notification.Publish(ctx, notification.Message{TenantID: run.TenantID, CategoryCode: "ai_automation", Title: "AI自动化执行更新", Content: run.Summary, ActionType: basev1.MessageActionType_MESSAGE_ACTION_TYPE_VIEW_KEY, ActionTarget: "AI", ActionParams: string(actionParams), Audiences: []notification.Audience{{Type: basev1.MessageAudienceType_MESSAGE_AUDIENCE_TYPE_USER, ID: run.OwnerUserID}}, Source: "ai_automation", IdempotencyKey: fmt.Sprintf("ai:%d:%s", run.ID, run.Status)})
		if err != nil {
			log.Error("AiAutomationNotification", "run", run.ID, "error", err)
			continue
		}
		_, err = query.WithContext(ctx).Where(query.ID.Eq(run.ID), query.Status.Eq(run.Status)).UpdateSimple(query.Notified.Value(1))
		if err != nil {
			return err
		}
	}
	return nil
}

// automationConfiguration 还原持久化依赖，明确空插件集合不退回内置工具。
func automationConfiguration(row *models.AiAutomation) (*basev1.AiAutomationForm, error) {
	form := &basev1.AiAutomationForm{Name: row.Name, Prompt: row.Prompt, Schedule: &basev1.AiAutomationSchedule{}, ProviderId: row.ProviderID, ModelName: row.ModelName, Plugins: make([]*basev1.AiPluginSelection, 0)}
	err := json.Unmarshal([]byte(row.Schedule), form.Schedule)
	if err != nil {
		return nil, errorsx.Internal("计划时间配置损坏").WithCause(err)
	}
	if err = json.Unmarshal([]byte(row.KnowledgeBaseIds), &form.KnowledgeBaseIds); err != nil {
		return nil, errorsx.Internal("计划知识库配置损坏").WithCause(err)
	}
	if err = json.Unmarshal([]byte(row.Plugins), &form.Plugins); err != nil {
		return nil, errorsx.Internal("计划插件配置损坏").WithCause(err)
	}
	if form.Plugins == nil {
		form.Plugins = make([]*basev1.AiPluginSelection, 0)
	}
	return form, nil
}

// automationModel 校验并编码计划配置，凭据仅保留连接引用。
func automationModel(form *basev1.AiAutomationForm) (*models.AiAutomation, error) {
	if form.Name == "" || len([]rune(form.Name)) > 100 || form.Prompt == "" || len([]rune(form.Prompt)) > 16000 || form.ProviderId <= 0 || form.ModelName == "" {
		return nil, errorsx.InvalidArgument("计划名称、指令和固定模型不能为空")
	}
	schedule, err := json.Marshal(form.Schedule)
	if err != nil {
		return nil, err
	}
	var knowledge []byte
	knowledge, err = json.Marshal(form.KnowledgeBaseIds)
	if err != nil {
		return nil, err
	}
	var plugins []byte
	plugins, err = json.Marshal(append([]*basev1.AiPluginSelection{}, form.Plugins...))
	if err != nil {
		return nil, err
	}
	return &models.AiAutomation{Name: form.Name, Prompt: form.Prompt, Schedule: string(schedule), ProviderID: form.ProviderId, ModelName: form.ModelName, KnowledgeBaseIds: string(knowledge), Plugins: string(plugins)}, nil
}
