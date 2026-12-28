package biz

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/callback"
	agentmessage "github.com/liujitcn/kratos-admin/backend/internal/biz/agent/message"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data"
	gendata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	databasegorm "github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/oss/local"
	"gorm.io/driver/mysql"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// TestAiApprovalExpiryReleasesOwnedConversation 验证只有原会话持有人能对过期审批落库，并可领取新一轮生成。
func TestAiApprovalExpiryReleasesOwnedConversation(t *testing.T) {
	for _, previouslyApproved := range []bool{false, true} {
		t.Run(strconv.FormatBool(previouslyApproved), func(t *testing.T) {
			c, ctx, session, message := newAiEventTestCase(t)
			now := time.Now().Add(-time.Minute)
			blocks := ""
			if previouslyApproved {
				blocks = `[{"type":"approval_outcome","approval_id":"earlier","state":"approved","execution":"succeeded"}]`
			}
			output := ai.MarshalReplyContent(&ai.Response{
				Approval:   &ai.Approval{ID: "expired", ExpiresAt: now},
				BlocksJSON: blocks,
			})
			query := c.aiMessageRepo.Query(ctx).AiMessage
			_, err := query.WithContext(ctx).Where(query.ID.Eq(message.ID)).UpdateColumnSimple(
				query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL)),
				query.OutputContent.Value(output),
			)
			if err != nil {
				t.Fatal(err)
			}
			run := &models.AiToolApproval{ID: 301, ApprovalID: "expired", TenantID: session.TenantID, UserID: session.UserID, SessionID: session.ID, MessageID: message.ID, RuntimeState: "{}", PendingCalls: "[]", CheckpointData: []byte("expired checkpoint"), Status: aiRunPending, ExpiresAt: now}
			if err = c.aiApprovalRepo.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			req := &basev1.ListAiMessageRequest{SessionId: "101"}
			other := engine.ContextWithAuthClaims(ctx, (&authdata.UserTokenPayload{TenantId: session.TenantID, UserId: session.UserID + 1}).MakeAuthClaims())
			if _, err = c.ListAiMessage(other, req); err == nil {
				t.Fatal("非属主能读取会话")
			}
			var saved *models.AiToolApproval
			saved, err = c.aiApprovalRepo.FindByID(ctx, run.ID)
			if err != nil || saved.Status != aiRunPending {
				t.Fatalf("非属主更改了审批: %v %+v", err, saved)
			}
			var list *basev1.ListAiMessageResponse
			list, err = c.ListAiMessage(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			item := list.GetMessages()[0]
			assertAiApprovalOutcome(t, item, "expired", "expired", "not_run", true)
			if item.GetOutputContent().GetApproval() != nil || item.GetStatus() != basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS {
				t.Fatalf("过期审批仍在等待: %+v", item)
			}
			saved, err = c.aiApprovalRepo.FindByID(ctx, run.ID)
			if err != nil || saved.Status != aiRunExpired || len(saved.CheckpointData) != 0 {
				t.Fatalf("过期检查点可恢复: %v %+v", err, saved)
			}
			// 旧编号即使再次点击确认，也只能得到原过期结果。
			var decided *basev1.SendAiMessageResponse
			decided, err = c.DecideAiToolApproval(ctx, &basev1.DecideAiToolApprovalRequest{SessionId: "101", MessageId: "201", ApprovalId: "expired", Approved: true})
			if err != nil {
				t.Fatal(err)
			}
			assertAiApprovalOutcome(t, decided.GetMessages()[0], "expired", "expired", "not_run", true)
			if err = c.ensureAiSessionIdle(ctx, session.TenantID, session.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestAiApprovalOutcomeUsesConfirmedToolResult 验证审批的执行状态取自恢复工具的实际处理结果。
func TestAiApprovalOutcomeUsesConfirmedToolResult(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		want  string
		cause error
	}{
		{name: "success", want: "succeeded"},
		{name: "business failure", want: "failed", cause: errorsx.InvalidArgument("操作业务校验失败")},
		{name: "timeout", want: "unknown", cause: context.DeadlineExceeded},
		{name: "remote transport failure", want: "unknown", cause: errorsx.Internal("远端调用失败").WithCause(middleware.ErrToolOutcomeUnknown)},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			c, ctx, session, message := newAiEventTestCase(t)
			store, err := data.NewAiCheckPointStore(c.aiApprovalRepo)
			if err != nil {
				t.Fatal(err)
			}
			executions := 0
			value := utils.NewTool(&schema.ToolInfo{Name: "write_counter", Desc: "变更计数"}, func(context.Context, map[string]any) (string, error) {
				executions++
				return `{"count":42}`, scenario.cause
			})
			c.aiRuntime = &ai.Runtime{Runtime: agent.NewRuntime(agent.RuntimeConfig{
				Client:          &agent.AssistantClient{AgenticModel: &approvalTestModel{}, ContextWindow: 32768, MaxOutputTokens: 1024, DisableStreaming: true},
				AdminTools:      []agent.Tool{value},
				Checker:         approvalTestChecker{},
				CheckPointStore: store,
			})}
			run := &models.AiToolApproval{ID: 301, ApprovalID: "seed", TenantID: session.TenantID, UserID: session.UserID, SessionID: session.ID, MessageID: message.ID, RuntimeState: "{}", PendingCalls: "[]", CheckpointData: []byte{}, Status: aiRunRunning, ExpiresAt: time.Now().Add(time.Minute)}
			if err = c.aiApprovalRepo.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			var reply *ai.Response
			reply, err = c.aiRuntime.Run(ctx, ai.RuntimeInput{CheckPointID: "301", Terminal: "admin", Content: "更新计数"})
			if err != nil || reply.Pending == nil || executions != 0 {
				t.Fatalf("工具未进入审批: %v %+v", err, reply)
			}
			if err = c.saveAiRuntime(ctx, run, reply, aiRunCompleted); err != nil {
				t.Fatal(err)
			}
			if err = c.finishAiMessage(ctx, session, message, reply, 0, 0, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err != nil {
				t.Fatal(err)
			}
			req := &basev1.DecideAiToolApprovalRequest{SessionId: "101", MessageId: "201", ApprovalId: reply.Approval.ID, Approved: true}
			var response *basev1.SendAiMessageResponse
			response, err = c.DecideAiToolApproval(ctx, req)
			if err != nil || executions != 1 {
				t.Fatalf("审批执行次数=%d，err=%v", executions, err)
			}
			assertAiApprovalOutcome(t, response.GetMessages()[0], req.GetApprovalId(), "approved", scenario.want, false)
			if scenario.want == "unknown" {
				assertAiReplyErrorCode(t, response.GetMessages()[0].GetOutputContent().GetBlocksJson(), "TOOL_OUTCOME_UNKNOWN")
			}
			if _, err = c.DecideAiToolApproval(ctx, req); err == nil || executions != 1 {
				t.Fatal("旧确认重复执行")
			}
			var refreshed *basev1.ListAiMessageResponse
			refreshed, err = c.ListAiMessage(ctx, &basev1.ListAiMessageRequest{SessionId: "101"})
			if err != nil {
				t.Fatal(err)
			}
			assertAiApprovalOutcome(t, refreshed.GetMessages()[0], req.GetApprovalId(), "approved", scenario.want, false)
		})
	}
}

// TestAiReplyFailureUsesAuthoritativeError 验证失败状态依据错误类型生成，模型报错文本不参与分类。
func TestAiReplyFailureUsesAuthoritativeError(t *testing.T) {
	c := &AiMessageCase{}
	for _, scenario := range []struct {
		name  string
		cause error
		tools []ai.ToolUsage
		want  string
	}{
		{name: "timeout", cause: fmt.Errorf("provider: %w", context.DeadlineExceeded), want: "REPLY_TIMEOUT"},
		{name: "stopped", cause: fmt.Errorf("stream: %w", context.Canceled), want: "REPLY_STOPPED"},
		{name: "permission", cause: fmt.Errorf("business: %w", errorsx.PermissionDenied("无权访问")), want: "PERMISSION_DENIED"},
		{name: "untyped", cause: errors.New("MODEL_TIMEOUT"), want: ""},
		{name: "model timeout after known tool failure", cause: context.DeadlineExceeded, tools: []ai.ToolUsage{{Type: "function", Status: "error"}}, want: "REPLY_TIMEOUT"},
		{name: "tool result unknown", cause: fmt.Errorf("tool transport: %w", middleware.ErrToolOutcomeUnknown), want: "TOOL_OUTCOME_UNKNOWN"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			reply := c.buildAiFailedReply(t.Context(), &ai.Response{Tools: scenario.tools}, scenario.cause, "", "")
			assertAiReplyErrorCode(t, reply.BlocksJSON, scenario.want)
		})
	}
}

// TestAiReplyUnknownOutcomeBlocksRegeneration 验证外部结果未确认时不能重生成覆盖原消息。
func TestAiReplyUnknownOutcomeBlocksRegeneration(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		blocks string
	}{
		{name: "reply error", blocks: `[{"type":"reply_error","code":"TOOL_OUTCOME_UNKNOWN"}]`},
		{name: "approval outcome", blocks: `[{"type":"approval_outcome","approval_id":"approval-1","state":"approved","execution":"unknown"}]`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			c, ctx, _, message := newAiEventTestCase(t)
			query := c.aiMessageRepo.Query(ctx).AiMessage
			_, err := query.WithContext(ctx).Where(query.ID.Eq(message.ID)).UpdateColumnSimple(
				query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)),
				query.OutputContent.Value(ai.MarshalReplyContent(&ai.Response{BlocksJSON: scenario.blocks})),
			)
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.RegenerateAiMessage(ctx, &basev1.RegenerateAiMessageRequest{SessionId: "101", MessageId: "201"})
			if !errors.Is(err, errorsx.Conflict("")) {
				t.Fatalf("结果未知时未阻止重生成: %v", err)
			}
		})
	}
}

// TestAiApprovedOutcomeAllowsRegeneration 验证已确认且结果明确的操作可以重新生成并重新走流程。
func TestAiApprovedOutcomeAllowsRegeneration(t *testing.T) {
	for _, execution := range []string{"succeeded", "failed"} {
		blocks := `[{"type":"approval_outcome","approval_id":"approval-1","state":"approved","execution":"` + execution + `"}]`
		if !canRegenerateAiApproval(blocks) {
			t.Fatalf("已确认且结果明确的 %s 操作不允许重新生成", execution)
		}
	}
}

// assertAiReplyErrorCode 核对回复块展示的服务端错误类型。
func assertAiReplyErrorCode(t *testing.T, raw, want string) {
	t.Helper()
	var blocks []struct{ Type, Code string }
	if raw != "" {
		err := json.Unmarshal([]byte(raw), &blocks)
		if err != nil {
			t.Fatal(err)
		}
	}
	got := ""
	for _, block := range blocks {
		if block.Type == "reply_error" {
			got = block.Code
		}
	}
	if got != want {
		t.Fatalf("错误类型=%q，期望%q", got, want)
	}
}

// assertAiApprovalOutcome 验证发送响应和刷新响应共同使用的审批块格式。
func assertAiApprovalOutcome(t *testing.T, item *basev1.AiMessage, id, state, execution string, retryable bool) {
	t.Helper()
	var blocks []struct {
		Type      string
		ID        string `json:"approval_id"`
		State     string
		Execution string
		Retryable bool
	}
	raw := item.GetOutputContent().GetBlocksJson()
	err := json.Unmarshal([]byte(raw), &blocks)
	if err != nil {
		t.Fatalf("审批块无法解析: %s | %v", raw, err)
	}
	for _, block := range blocks {
		if block.Type == "approval_outcome" && block.ID == id {
			if block.State != state || block.Execution != execution || block.Retryable != retryable {
				t.Fatalf("审批块=%+v，期望 %s/%s/%t", block, state, execution, retryable)
			}
			return
		}
	}
	t.Fatalf("缺少审批块 %q: %s", id, raw)
}

type approvalTestModel struct {
	calls               int
	toolName, arguments string
}

// Generate 通过动态发现选择指定测试工具，未指定时沿用计数工具，恢复后返回正文。
func (m *approvalTestModel) Generate(context.Context, []*schema.AgenticMessage, ...model.Option) (*schema.AgenticMessage, error) {
	if m.toolName == "" {
		m.toolName, m.arguments = "write_counter", "{}"
	}
	m.calls++
	switch m.calls {
	case 1:
		return &schema.AgenticMessage{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: []*schema.ContentBlock{
			schema.NewContentBlock(&schema.FunctionToolCall{CallID: "search-1", Name: "tool_search", Arguments: `{"query":"select:` + m.toolName + `"}`}),
		}}, nil
	case 2:
		return &schema.AgenticMessage{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: []*schema.ContentBlock{
			schema.NewContentBlock(&schema.FunctionToolCall{CallID: "write-1", Name: m.toolName, Arguments: m.arguments}),
		}}, nil
	default:
		return agentmessage.AIText("操作回复"), nil
	}
}

// Stream 复用确定性的测试模型输出。
func (m *approvalTestModel) Stream(ctx context.Context, input []*schema.AgenticMessage, opts ...model.Option) (*schema.StreamReader[*schema.AgenticMessage], error) {
	value, err := m.Generate(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.AgenticMessage{value}), nil
}

type approvalTestChecker struct{}

// ToolConfigs 只开放用于复现审批的写入工具。
func (approvalTestChecker) ToolConfigs(context.Context, string, []string) (map[string]agent.ToolConfig, error) {
	return map[string]agent.ToolConfig{"write_counter": {Enabled: true}}, nil
}

// PrepareToolCall 在工具实际执行前要求确认。
func (approvalTestChecker) PrepareToolCall(_ context.Context, _ string, _ string, arguments string) (string, bool, error) {
	return arguments, true, nil
}

// TestAiEventReadOnly 验证补读不会偷偷过期消息、恢复模型或执行工具。
func TestAiEventReadOnly(t *testing.T) {
	c, ctx, session, message := newAiEventTestCase(t)
	query := c.aiMessageRepo.Query(ctx).AiMessage
	old := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	_, err := query.WithContext(ctx).Where(query.ID.Eq(message.ID)).UpdateColumnSimple(query.UpdatedAt.Value(old), query.CreatedAt.Value(old))
	if err != nil {
		t.Fatal(err)
	}
	var response *basev1.ListAiMessageEventResponse
	response, err = c.ListAiMessageEvent(ctx, &basev1.ListAiMessageEventRequest{SessionId: strconv.FormatInt(session.ID, 10), MessageId: strconv.FormatInt(message.ID, 10)})
	if err != nil {
		t.Fatal(err)
	}
	if response.Messages[0].Status != basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING {
		t.Fatal("只读事件接口改变了消息状态")
	}
}

// TestAiEventIsolationAndCancellation 验证事件隔离、内部缓存隐藏、断流持久终态与旧运行拒写。
func TestAiEventIsolationAndCancellation(t *testing.T) {
	c, ctx, session, message := newAiEventTestCase(t)
	parent, cancel := context.WithCancel(ctx)
	runCtx, _, err := c.startAiMessageEvents(parent, session, message, nil)
	if err != nil {
		t.Fatal(err)
	}
	callback.EmitActivity(runCtx, callback.Activity{ID: "call-1", Phase: "tool", Status: "running", ToolName: "read"})
	execution := runCtx.Value(aiExecutionContextKey{}).(*dto.AiExecution)
	if err = c.recordAiMessageEvent(runCtx, execution, "context_summary", map[string]any{"secret": "internal"}); err != nil {
		t.Fatal(err)
	}
	cancel()
	callback.EmitActivity(runCtx, callback.Activity{ID: "call-1", Phase: "tool", Status: "failed", ToolName: "read"})
	if err = c.finishAiMessage(runCtx, session, message, &ai.Response{Content: "请求已取消，已发出的外部操作结果未知，不能自动重试"}, 0, 1, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED)); err != nil {
		t.Fatal(err)
	}
	req := &basev1.ListAiMessageEventRequest{SessionId: strconv.FormatInt(session.ID, 10), MessageId: strconv.FormatInt(message.ID, 10)}
	var page *basev1.ListAiMessageEventResponse
	page, err = c.ListAiMessageEvent(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 3 || page.Events[2].Event != "error" || page.RunId != execution.RunID {
		t.Fatalf("持久事件不完整或泄露内部事件: %+v", page.Events)
	}
	for i, event := range page.Events {
		if i > 0 && event.Id <= page.Events[i-1].Id {
			t.Fatal("事件顺序不稳定")
		}
	}
	req.AfterId = page.NextCursor
	var next *basev1.ListAiMessageEventResponse
	next, err = c.ListAiMessageEvent(ctx, req)
	if err != nil || len(next.Events) != 0 {
		t.Fatalf("游标重复读取: %v %+v", err, next)
	}
	for _, owner := range []*authdata.UserTokenPayload{{TenantId: 7, UserId: 4}, {TenantId: 8, UserId: 3}} {
		_, err = c.ListAiMessageEvent(engine.ContextWithAuthClaims(ctx, owner.MakeAuthClaims()), req)
		if err == nil {
			t.Fatal("跨用户或跨租户读取成功")
		}
	}
	if err = c.recordAiMessageEvent(ctx, execution, "activity", dto.AiStreamPayload{}); err == nil {
		t.Fatal("已结束运行仍能追加事件")
	}
	if err = c.markAiMessageGenerating(ctx, session, message, ai.InputContentPayload{}); err != nil {
		t.Fatal(err)
	}
	var newCtx context.Context
	newCtx, _, err = c.startAiMessageEvents(ctx, session, message, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer newCtx.Value(aiExecutionContextKey{}).(*dto.AiExecution).Cancel(nil)
	callback.EmitActivity(newCtx, callback.Activity{ID: "new", Phase: "reasoning", Status: "running"})
	if err = c.recordAiMessageEvent(ctx, execution, "activity", dto.AiStreamPayload{}); err == nil {
		t.Fatal("旧执行可以污染新运行")
	}
	page, err = c.ListAiMessageEvent(ctx, req)
	if err != nil || len(page.Events) != 1 || page.RunId == execution.RunID {
		t.Fatalf("补读混入旧运行: %v %+v", err, page)
	}
}

// TestAiEventTerminalRequiresCommit 验证保存失败时不能伪造终态，让客户端继续只读核实结果。
func TestAiEventTerminalRequiresCommit(t *testing.T) {
	c, ctx, session, message := newAiEventTestCase(t)
	sent := 0
	runCtx, emitter, err := c.startAiMessageEvents(ctx, session, message, dto.AiStreamEmitterFunc(func(dto.AiStreamEvent, dto.AiStreamPayload) error {
		sent++
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer runCtx.Value(aiExecutionContextKey{}).(*dto.AiExecution).Cancel(nil)
	if err = emitter.EmitAiStream(dto.AiStreamEventError, dto.AiStreamPayload{}); err == nil || sent != 0 {
		t.Fatal("尚未持久化的错误被当作权威终态发送")
	}
	if err = c.finishAiMessage(runCtx, session, message, &ai.Response{Content: "done"}, 0, 1, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err != nil {
		t.Fatal(err)
	}
	if err = emitter.EmitAiStream(dto.AiStreamEventFinish, dto.AiStreamPayload{}); err != nil || sent != 1 {
		t.Fatalf("已持久终态未正常发送: %v", err)
	}
}

// TestCreateAiMemoryJobIsIdempotent 验证同一成功消息重复入队时只保留一条任务。
func TestCreateAiMemoryJobIsIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&models.AiMemoryJob{}); err != nil {
		t.Fatal(err)
	}
	var sqlDB *sql.DB
	sqlDB, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := sqlDB.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var store *gendata.Data
	store, err = gendata.NewData(map[string]*databasegorm.Client{databasegorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}
	c := &AiMessageCase{aiMemoryJobRepo: gendata.NewAiMemoryJobRepository(store)}
	ctx := t.Context()
	session := &models.AiSession{ID: 101, TenantID: 7, UserID: 3}
	message := &models.AiMessage{
		ID:           201,
		TenantID:     session.TenantID,
		UserID:       session.UserID,
		SessionID:    session.ID,
		InputContent: ai.MarshalInputContentPayload(ai.InputContentPayload{Content: "记住我喜欢喝茶"}),
		Status:       int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS),
	}
	if err = c.createAiMemoryJob(ctx, session, message); err != nil {
		t.Fatal(err)
	}
	if err = c.createAiMemoryJob(ctx, session, message); err != nil {
		t.Fatal(err)
	}
	query := c.aiMemoryJobRepo.Query(ctx).AiMemoryJob
	items, err := query.WithContext(ctx).
		Where(query.MessageID.Eq(message.ID), query.JobType.Eq(aiMemoryJobTypeExtract)).
		Find()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("重复入队后任务数 = %d，期望 1", len(items))
	}
}

// TestAiEventPaginationAndDeletion 验证分页无遗漏、非法游标拒绝以及删除同步清理所有内部事件。
func TestAiEventPaginationAndDeletion(t *testing.T) {
	for _, deleteSession := range []bool{false, true} {
		t.Run(strconv.FormatBool(deleteSession), func(t *testing.T) {
			c, ctx, session, message := newAiEventTestCase(t)
			runCtx, _, err := c.startAiMessageEvents(ctx, session, message, nil)
			if err != nil {
				t.Fatal(err)
			}
			for i := range 102 {
				callback.EmitActivity(runCtx, callback.Activity{ID: strconv.Itoa(i), Phase: "tool", Status: "completed"})
			}
			if err = c.finishAiMessage(runCtx, session, message, &ai.Response{Content: "done"}, 0, 1, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err != nil {
				t.Fatal(err)
			}
			req := &basev1.ListAiMessageEventRequest{SessionId: "101", MessageId: "201"}
			var page *basev1.ListAiMessageEventResponse
			page, err = c.ListAiMessageEvent(ctx, req)
			if err != nil || len(page.Events) != 100 || !page.HasMore {
				t.Fatalf("首屏分页错误: %v %+v", err, page)
			}
			req.AfterId = page.NextCursor
			page, err = c.ListAiMessageEvent(ctx, req)
			if err != nil || len(page.Events) != 3 || page.HasMore || page.Events[2].Event != "finish" {
				t.Fatalf("尾屏遗漏终态: %v %+v", err, page)
			}
			for _, cursor := range []string{"-1", "invalid", "9223372036854775808"} {
				req.AfterId = cursor
				if _, err = c.ListAiMessageEvent(ctx, req); err == nil {
					t.Fatalf("非法游标被接受: %s", cursor)
				}
			}
			req.AfterId = ""
			req.MessageId = "999"
			if _, err = c.ListAiMessageEvent(ctx, req); err == nil {
				t.Fatal("不存在的消息被接受")
			}
			if deleteSession {
				_, err = c.aiSessionCase.DeleteAiSession(ctx, &basev1.DeleteAiSessionRequest{Id: "101"})
			} else {
				err = c.DeleteAiMessage(ctx, &basev1.DeleteAiMessageRequest{SessionId: "101", MessageId: "201"})
			}
			if err != nil {
				t.Fatal(err)
			}
			query := c.aiMessageRepo.Query(ctx).AiMessageEvent
			var count int64
			count, err = query.WithContext(ctx).Count()
			if err != nil || count != 0 {
				t.Fatalf("删除后遗留事件: count=%d err=%v", count, err)
			}
		})
	}
}

// TestAiMessageToolsRemainBlocked 验证补读、审批和会话入口不会成为Agent或MCP递归调用工具。
func TestAiMessageToolsRemainBlocked(t *testing.T) {
	for _, name := range []string{"base_v1_ai_message_service_list_ai_message_event", "base_v1_ai_message_service_decide_ai_tool_approval", "base_v1_ai_session_service_list_ai_message"} {
		if !agentToolBlocked(&models.BaseAPI{ToolName: name, Method: "GET"}) {
			t.Fatalf("会话工具未封闭: %s", name)
		}
	}
}

// TestAiApprovalDecisionIsSingleUse 验证同一确认编号处理后不能再次领取，拒绝不执行冻结操作。
func TestAiApprovalDecisionIsSingleUse(t *testing.T) {
	c, ctx, session, message := newAiEventTestCase(t)
	c.aiRuntime = &ai.Runtime{Runtime: agent.NewRuntime(agent.RuntimeConfig{})}
	query := c.aiMessageRepo.Query(ctx).AiMessage
	output := ai.MarshalReplyContent(&ai.Response{Approval: &ai.Approval{ID: "single-use"}})
	_, err := query.WithContext(ctx).Where(query.ID.Eq(message.ID)).UpdateColumnSimple(query.Status.Value(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL)), query.OutputContent.Value(output))
	if err != nil {
		t.Fatal(err)
	}
	run := &models.AiToolApproval{ID: 301, ApprovalID: "single-use", TenantID: session.TenantID, UserID: session.UserID, SessionID: session.ID, MessageID: message.ID, RuntimeState: `{"terminal":"admin"}`, PendingCalls: `[{"name":"write","interrupt_id":"call-1"}]`, CheckpointData: []byte("frozen"), Status: aiRunPending, ExpiresAt: time.Now().Add(time.Minute)}
	if err = c.aiApprovalRepo.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	req := &basev1.DecideAiToolApprovalRequest{SessionId: "101", MessageId: "201", ApprovalId: "single-use", Approved: false}
	var response *basev1.SendAiMessageResponse
	response, err = c.DecideAiToolApproval(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	assertAiApprovalOutcome(t, response.GetMessages()[0], "single-use", "rejected", "not_run", false)
	if _, err = c.DecideAiToolApproval(ctx, req); err == nil {
		t.Fatal("同一审批被重复领取")
	}
	var saved *models.AiToolApproval
	saved, err = c.aiApprovalRepo.FindByID(ctx, run.ID)
	if err != nil || saved.Status != aiRunRejected || len(saved.CheckpointData) != 0 {
		t.Fatalf("审批拒绝后仍可恢复: %v %+v", err, saved)
	}
}

// newAiEventTestCase 用独立内存数据库构造消息链路，按需创建测试所需的附加表。
func newAiEventTestCase(t *testing.T, additionalModels ...any) (*AiMessageCase, context.Context, *models.AiSession, *models.AiMessage) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	tables := []any{&models.AiSession{}, &models.AiMessage{}, &models.AiToolApproval{}, &models.AiMessageEvent{}, &models.AiFile{}}
	if err = db.AutoMigrate(append(tables, additionalModels...)...); err != nil {
		t.Fatal(err)
	}
	installTestTenantScope(t, db)
	// SQLite 的 BIGINT 主键不等同 INTEGER ROWID，用测试回调模拟MySQL自增，不改生成模型。
	var eventID atomic.Int64
	if err = db.Callback().Create().Before("gorm:create").Register("test_event_id", func(tx *gorm.DB) {
		if tx.Statement.Schema.Table == models.TableNameAiMessageEvent {
			tx.Statement.SetColumn("ID", eventID.Add(1))
		}
	}); err != nil {
		t.Fatal(err)
	}
	var sqlDB *sql.DB
	sqlDB, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := sqlDB.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var store *gendata.Data
	store, err = gendata.NewData(map[string]*databasegorm.Client{databasegorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}
	messageRepo := gendata.NewAiMessageRepository(store)
	approvalRepo := gendata.NewAiToolApprovalRepository(store)
	sessionCase := NewAiSessionCase(&biz.BaseCase{}, gendata.NewTransaction(store), gendata.NewAiSessionRepository(store), messageRepo, approvalRepo, nil, nil, nil)
	c := &AiMessageCase{BaseCase: &biz.BaseCase{}, tx: store, aiMessageRepo: messageRepo, aiApprovalRepo: approvalRepo, aiSessionCase: sessionCase, aiFileCase: NewAiFileCase(&biz.BaseCase{}, gendata.NewAiFileRepository(store))}
	claims := (&authdata.UserTokenPayload{TenantId: 7, UserId: 3}).MakeAuthClaims()
	ctx := engine.ContextWithAuthClaims(t.Context(), claims)
	now := time.Now().Truncate(time.Millisecond)
	session := &models.AiSession{ID: 101, TenantID: 7, UserID: 3, Title: "test", Plugins: "[]", CreatedAt: now, UpdatedAt: now}
	if err = sessionCase.Create(ctx, session); err != nil {
		t.Fatal(err)
	}
	message := &models.AiMessage{ID: 201, TenantID: 7, UserID: 3, SessionID: session.ID, InputContent: "{}", OutputContent: "{}", Attachments: "[]", Tools: "[]", Token: "{}", Status: 1, CreatedAt: now, UpdatedAt: now}
	if err = messageRepo.Create(ctx, message); err != nil {
		t.Fatal(err)
	}
	return c, ctx, session, message
}

// installTestTenantScope 给测试库安装与 kratos-kit 数据隔离回调同语义的租户条件注入；
// 测试库不经 kit 客户端引导，缺失时查询/更新/删除不再自动按登录租户收敛。
func installTestTenantScope(t *testing.T, db *gorm.DB) {
	t.Helper()
	scope := func(tx *gorm.DB) {
		authInfo, err := auth.FromContext(tx.Statement.Context)
		if err != nil || authInfo == nil || authInfo.TenantCode == databasegorm.DefaultTenantCode || authInfo.TenantId <= 0 {
			return
		}
		if tx.Statement.Schema == nil {
			return
		}
		if _, hasTenant := tx.Statement.Schema.FieldsByDBName["tenant_id"]; !hasTenant {
			return
		}
		tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{clause.Eq{Column: clause.Column{Table: clause.CurrentTable, Name: "tenant_id"}, Value: authInfo.TenantId}}})
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test_tenant_scope", scope); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Row().Before("gorm:row").Register("test_tenant_scope", scope); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test_tenant_scope", scope); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test_tenant_scope", scope); err != nil {
		t.Fatal(err)
	}
}

var generatedTestDSNFlag = flag.String("generated-test-dsn", "", "生成文件持久化集成测试数据库 DSN")

// TestGeneratedFilesRespectOutboundPolicy 验证转存登记成功，以及安全拒绝时的可见提示。
func TestGeneratedFilesRespectOutboundPolicy(t *testing.T) {
	previous := securityconfig.Current()
	t.Cleanup(func() { securityconfig.Set(previous) })
	for _, allowed := range []bool{false, true} {
		name := "拒绝私网"
		if allowed {
			name = "精确授权后转存"
		}
		t.Run(name, func(t *testing.T) {
			c, ctx, _, _ := newAiEventTestCase(t)
			c.OSS = local.NewOSS(t.TempDir())
			var requested atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requested.Store(true)
				_, _ = w.Write([]byte("%PDF-1.4 test"))
			}))
			t.Cleanup(server.Close)
			config := securityconfig.Default()
			if allowed {
				config.AIAllowedCIDRs = []string{"127.0.0.1/32"}
			}
			securityconfig.Set(config)
			signedURL := server.URL + "/files/test?exp=123&sig=secret"
			reply := &ai.Response{Content: "[下载](" + strings.ReplaceAll(signedURL, "&", `\&`) + ")", Tools: []agent.ToolUsage{{Output: `{"download_url":"` + signedURL + `","filename":"验证.pdf"}`}}}
			c.persistGeneratedToolFiles(ctx, 7, reply, nil)
			if requested.Load() != allowed || (len(reply.Attachments) == 1) != allowed {
				t.Fatalf("出站边界或附件转存结果错误: requested=%v attachments=%d", requested.Load(), len(reply.Attachments))
			}
			if !allowed {
				if !strings.Contains(reply.BlocksJSON, "generated_file_issue") || strings.Contains(reply.Content, server.URL) {
					t.Fatal("文件转存失败仍静默显示生成成功")
				}
				return
			}
			page, err := c.aiFileCase.PageAiFile(ctx, &basev1.PageAiFileRequest{PageNum: 1, PageSize: 10})
			if err != nil || page.Total != 1 || page.Files[0].SourceType != aiFileSourceGenerated {
				t.Fatalf("生成成果未登记: %v, %v", page, err)
			}
			var stored []byte
			stored, err = c.OSS.GetFileByte(strings.TrimPrefix(reply.Attachments[0].Url, "/data/"))
			if err != nil || string(stored) != "%PDF-1.4 test" || reply.Content != "[下载]("+reply.Attachments[0].Url+")" {
				t.Fatalf("持久文件内容或正文链接错误: %q, %v", stored, err)
			}
		})
	}
}

// TestCollectGeneratedProducts 验证工具输出的结构化产物与裸链接两类解析形态。
func TestCollectGeneratedProducts(t *testing.T) {
	// Gotenberg 真实输出形态：外层 content parts，内层 JSON 携带无后缀签名链接与 filename。
	output := `[{"type":"text","text":"{\"download_url\": \"http://192.168.60.83:8002/files/2JVMRX0l9tznRFzHOCSqNPGx?exp=1794556954&sig=abc\", \"filename\": \"html.pdf\", \"bytes\": 546606, \"expires_at\": \"2026-11-13T08:02:34+00:00\"}"}]`
	products := collectGeneratedProducts([]agent.ToolUsage{{Name: "gotenberg", Output: output}})
	if len(products) != 1 {
		t.Fatalf("结构化产物数量 = %d, 期望 1", len(products))
	}
	if products[0].downloadURL != "http://192.168.60.83:8002/files/2JVMRX0l9tznRFzHOCSqNPGx?exp=1794556954&sig=abc" {
		t.Fatalf("解析链接 = %s", products[0].downloadURL)
	}
	if products[0].filename != "html.pdf" {
		t.Fatalf("解析文件名 = %s, 期望 html.pdf", products[0].filename)
	}
	if products[0].expiresAt != "2026-11-13T08:02:34+00:00" {
		t.Fatalf("未保留工具返回的有效期: %s", products[0].expiresAt)
	}
	reply := &ai.Response{Content: "汇总已完成"}
	reportGeneratedFileFailure(reply, products[0], "拉取", errors.New("链接到期"))
	var blocks []dto.AiGeneratedFileIssueBlock
	err := json.Unmarshal([]byte(reply.BlocksJSON), &blocks)
	if err != nil || len(blocks) != 1 || blocks[0].Type != "generated_file_issue" || blocks[0].Name != "html.pdf" || blocks[0].ExpiresAt != products[0].expiresAt || reply.Content != "汇总已完成" {
		t.Fatalf("产物失败应保留汇总并附带有效期: %+v, %v, %s", blocks, err, reply.Content)
	}

	// 裸链接兜底：带文档后缀的普通链接。
	products = collectGeneratedProducts([]agent.ToolUsage{{Name: "tool", Output: "已生成文件 https://example.com/data/report.docx 请查收。"}})
	if len(products) != 1 || products[0].filename != "report.docx" {
		t.Fatalf("裸链接解析结果 = %+v", products)
	}

	// 非文档链接必须被拦截，避免任意接口地址被当作文件拉取。
	products = collectGeneratedProducts([]agent.ToolUsage{{Name: "tool", Output: "详情见 http://example.com/api/detail?id=1"}})
	if len(products) != 0 {
		t.Fatalf("非文档链接不应产生产物 = %+v", products)
	}

}

// TestGeneratedFilesSkipHTMLAndDuplicates 验证网页链接按非文件跳过，且同名同体积产物跨轮只登记一次。
func TestGeneratedFilesSkipHTMLAndDuplicates(t *testing.T) {
	previous := securityconfig.Current()
	t.Cleanup(func() { securityconfig.Set(previous) })
	config := securityconfig.Default()
	config.AIAllowedCIDRs = []string{"127.0.0.1/32"}
	securityconfig.Set(config)
	c, ctx, _, _ := newAiEventTestCase(t)
	c.OSS = local.NewOSS(t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("payload"))
	}))
	t.Cleanup(server.Close)

	// 场景一：裸链接指向网页（text/html），应按非文件链接跳过并提示未登记。
	htmlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>README 页面</body></html>"))
	}))
	t.Cleanup(htmlServer.Close)
	htmlReply := &ai.Response{Tools: []agent.ToolUsage{{Output: "文档见 " + htmlServer.URL + "/repo/main/README_zh.md"}}}
	c.persistGeneratedToolFiles(ctx, 7, htmlReply, nil)
	if len(htmlReply.Attachments) != 0 || !strings.Contains(htmlReply.BlocksJSON, "generated_file_issue") {
		t.Fatalf("网页链接不应登记附件: attachments=%d blocks=%s", len(htmlReply.Attachments), htmlReply.BlocksJSON)
	}

	// 场景二：同名同体积产物在第二轮审批恢复中不再重复登记。
	bareURL := server.URL + "/out/report.txt"
	first := &ai.Response{Content: "已生成 " + bareURL, Tools: []agent.ToolUsage{{Output: "已生成文件 " + bareURL}}}
	c.persistGeneratedToolFiles(ctx, 7, first, nil)
	if len(first.Attachments) != 1 {
		t.Fatalf("首轮应登记附件: %d", len(first.Attachments))
	}
	page, err := c.aiFileCase.PageAiFile(ctx, &basev1.PageAiFileRequest{PageNum: 1, PageSize: 10})
	if err != nil || page.Total != 1 {
		t.Fatalf("首轮登记结果: total=%d, %v", page.Total, err)
	}
	second := &ai.Response{Tools: []agent.ToolUsage{{Output: "已生成文件 " + bareURL}}}
	c.persistGeneratedToolFiles(ctx, 7, second, first.Attachments)
	if len(second.Attachments) != 0 {
		t.Fatalf("跨轮重复产物不应再次登记: %d", len(second.Attachments))
	}
	page, err = c.aiFileCase.PageAiFile(ctx, &basev1.PageAiFileRequest{PageNum: 1, PageSize: 10})
	if err != nil || page.Total != 1 {
		t.Fatalf("跨轮登记应保持一份: total=%d, %v", page.Total, err)
	}
	if requests.Load() < 2 {
		t.Fatalf("两轮都应尝试拉取原始链接: %d", requests.Load())
	}
}

// TestPersistGeneratedToolFilesIntegration 验证生成文件拉取、转存、登记与正文链接替换的完整链路。
func TestPersistGeneratedToolFilesIntegration(t *testing.T) {
	dsn := *generatedTestDSNFlag
	if dsn == "" {
		t.Skip("使用 -args -generated-test-dsn=... 指向测试库以执行数据库集成测试")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&models.AiFile{}); err != nil {
		t.Fatal(err)
	}
	store, err := gendata.NewData(map[string]*databasegorm.Client{databasegorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}

	ossClient := local.NewOSS(t.TempDir())
	baseCase := &biz.BaseCase{OSS: ossClient}
	aiFileCase := NewAiFileCase(baseCase, gendata.NewAiFileRepository(store))

	// 模拟 Gotenberg：返回无扩展名签名链接与 filename，正文 PDF 字节固定。
	pdfBytes := []byte("%PDF-1.4 测试内容")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(pdfBytes)
	}))
	defer server.Close()
	signedURL := server.URL + "/files/2JVMRX0l9tznRFzHOCSqNPGx?exp=1794556954&sig=abc"
	output := `[{"type":"text","text":"{\"download_url\": \"` + signedURL + `\", \"filename\": \"安全策略.pdf\", \"bytes\": ` + "13" + `}"}]`

	reply := &ai.Response{
		Content: "已生成文件，下载链接：" + signedURL,
		Tools:   []agent.ToolUsage{{Name: "gotenberg_pdf", Status: "success", Output: output}},
	}
	c := &AiMessageCase{BaseCase: baseCase, aiFileCase: aiFileCase}
	c.persistGeneratedToolFiles(context.Background(), 7, reply, nil)

	if len(reply.Attachments) != 1 {
		t.Fatalf("附件数量 = %d, 期望 1", len(reply.Attachments))
	}
	attachment := reply.Attachments[0]
	if attachment.Name != "安全策略.pdf" {
		t.Fatalf("附件文件名 = %s", attachment.Name)
	}
	if attachment.MimeType != "application/pdf" {
		t.Fatalf("附件 MIME = %s", attachment.MimeType)
	}
	if !strings.Contains(attachment.Url, "/data/ai/generated/") {
		t.Fatalf("附件链接未指向持久地址 = %s", attachment.Url)
	}
	if strings.Contains(reply.Content, signedURL) {
		t.Fatalf("正文仍包含临时签名链接")
	}
	if !strings.Contains(reply.Content, attachment.Url) {
		t.Fatalf("正文未替换为持久链接 = %s", reply.Content)
	}

	// 本地对象存储应真实落盘，且字节内容与源一致。
	objectPath := strings.TrimPrefix(attachment.Url, "/data/")
	stored, err := ossClient.GetFileByte(objectPath)
	if err != nil {
		t.Fatalf("对象未落盘: %v", err)
	}
	if string(stored) != string(pdfBytes) {
		t.Fatalf("落盘内容与源不一致")
	}

	// 数据库应登记为生成文件。
	row, err := store.Query(context.Background()).AiFile.WithContext(context.Background()).
		Where(store.Query(context.Background()).AiFile.TenantID.Eq(7)).First()
	if err != nil {
		t.Fatalf("查询生成文件失败: %v", err)
	}
	if row.SourceType != "generated" {
		t.Fatalf("来源类型 = %s, 期望 generated", row.SourceType)
	}
	if row.FileName != "安全策略.pdf" || row.Extension != "pdf" || row.Size != int64(len(pdfBytes)) {
		t.Fatalf("文件元数据异常 = %s/%s/%d", row.FileName, row.Extension, row.Size)
	}
	if !strings.HasPrefix(row.LinkURL, "ai/generated/") {
		t.Fatalf("对象路径 = %s, 期望 ai/generated/ 前缀", row.LinkURL)
	}
	if row.ContentHash == "" || row.AccessMode == 0 {
		t.Fatalf("内容哈希或访问方式未填充")
	}
}

var approvalTestDSNFlag = flag.String("approval-test-dsn", "", "独立审批集成测试数据库 DSN")

// TestAiMessageRecoveryIntegration 验证过期生成可解除阻塞且旧运行不能覆盖新一轮结果。
func TestAiMessageRecoveryIntegration(t *testing.T) {
	store := newAiApprovalTestData(t)
	for _, scenario := range []struct {
		name         string
		runStatus    int32
		active       bool
		freshMessage bool
	}{{"orphan", -1, false, false}, {"expired_run", aiRunRunning, false, false}, {"unfinished_save", aiRunCompleted, false, false}, {"active_orphan", -1, true, true}, {"active_run", aiRunRunning, true, false}, {"direct_delete", aiRunRunning, false, false}, {"direct_lookup", -1, false, false}} {
		t.Run(scenario.name, func(t *testing.T) {
			var err error
			messageRepo := gendata.NewAiMessageRepository(store)
			approvalRepo := gendata.NewAiToolApprovalRepository(store)
			sessionCase := NewAiSessionCase(&biz.BaseCase{}, gendata.NewTransaction(store), gendata.NewAiSessionRepository(store), messageRepo, approvalRepo, nil, nil, nil)
			c := &AiMessageCase{BaseCase: &biz.BaseCase{}, tx: store, aiMessageRepo: messageRepo, aiApprovalRepo: approvalRepo, aiSessionCase: sessionCase}
			now := time.Now().Truncate(time.Millisecond)
			startedAt := now.Add(-11 * time.Minute)
			if scenario.freshMessage {
				startedAt = now
			}
			session := &models.AiSession{TenantID: 7, UserID: 3, Terminal: ai.TerminalAdmin, CreatedAt: startedAt, UpdatedAt: startedAt}
			if err = sessionCase.Create(t.Context(), session); err != nil {
				t.Fatal(err)
			}
			item := &models.AiMessage{TenantID: 7, UserID: 3, SessionID: session.ID, InputContent: "{}", OutputContent: "{}", Attachments: "[]", Tools: "[]", Token: "{}", Status: int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING), CreatedAt: startedAt, UpdatedAt: startedAt}
			if err = messageRepo.Create(t.Context(), item); err != nil {
				t.Fatal(err)
			}
			payload := &authdata.UserTokenPayload{TenantId: 7, UserId: 3}
			ctx := engine.ContextWithAuthClaims(t.Context(), payload.MakeAuthClaims())
			var run *models.AiToolApproval
			if scenario.runStatus >= 0 {
				expiresAt := now.Add(-time.Minute)
				if scenario.active {
					expiresAt = now.Add(time.Minute)
				}
				run = &models.AiToolApproval{ApprovalID: uuid.NewString(), TenantID: 7, UserID: 3, SessionID: session.ID, MessageID: item.ID, RuntimeState: "{}", PendingCalls: "[]", CheckpointData: []byte("stale checkpoint"), Status: scenario.runStatus, ExpiresAt: expiresAt, CreatedAt: startedAt, UpdatedAt: startedAt}
				if err = approvalRepo.Create(ctx, run); err != nil {
					t.Fatal(err)
				}
				if scenario.name == "expired_run" && c.saveAiRuntime(ctx, run, nil, aiRunCompleted) == nil {
					t.Fatal("过期运行在清理前仍能保存或续期")
				}
			}
			sessionID := strconv.FormatInt(session.ID, 10)
			messageID := strconv.FormatInt(item.ID, 10)
			outsider := &authdata.UserTokenPayload{TenantId: 7, UserId: 4}
			_, err = c.ListAiMessage(engine.ContextWithAuthClaims(ctx, outsider.MakeAuthClaims()), &basev1.ListAiMessageRequest{SessionId: sessionID})
			if err == nil {
				t.Fatal("非属主可以访问并恢复会话")
			}
			if scenario.name == "direct_delete" {
				if err = c.DeleteAiMessage(ctx, &basev1.DeleteAiMessageRequest{SessionId: sessionID, MessageId: messageID}); err != nil {
					t.Fatalf("未刷新也应能删除过期生成: %v", err)
				}
				return
			}
			var current *models.AiMessage
			if scenario.name == "direct_lookup" {
				current, _, err = c.findCurrentUserMessage(ctx, sessionID, messageID)
			} else {
				_, err = c.ListAiMessage(ctx, &basev1.ListAiMessageRequest{SessionId: sessionID})
				if err == nil {
					current, err = messageRepo.FindByID(ctx, item.ID)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario.active {
				if current.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING) {
					t.Fatal("仍有效的生成被提前终止")
				}
				if err = c.ensureAiSessionIdle(ctx, session.TenantID, session.ID); err == nil {
					t.Fatal("仍有效的生成未阻止新一轮请求")
				}
				return
			}
			if current.Status != int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED) {
				t.Fatalf("过期生成仍阻塞会话: status=%d", current.Status)
			}
			if err = c.ensureAiSessionIdle(ctx, session.TenantID, session.ID); err != nil {
				t.Fatal(err)
			}
			if run != nil && scenario.runStatus == aiRunRunning {
				var saved *models.AiToolApproval
				saved, err = approvalRepo.FindByID(ctx, run.ID)
				if err != nil {
					t.Fatal(err)
				}
				if saved.Status != aiRunExpired || len(saved.CheckpointData) != 0 {
					t.Fatalf("过期运行仍保留可恢复的快照: status=%d bytes=%d", saved.Status, len(saved.CheckpointData))
				}
				if err = c.saveAiRuntime(ctx, run, nil, aiRunCompleted); err == nil {
					t.Fatal("过期运行仍可保存状态")
				}
			}
			if err = c.finishAiMessage(ctx, session, item, &ai.Response{Content: "late result"}, 0, 0, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err == nil {
				t.Fatal("过期请求覆盖了恢复后的消息")
			}
			if err = c.markAiMessageGenerating(ctx, session, current, ai.InputContentPayload{}); err != nil {
				t.Fatal(err)
			}
			if err = c.finishAiMessage(ctx, session, item, &ai.Response{Content: "late result"}, 0, 0, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err == nil {
				t.Fatal("过期请求覆盖了新一轮生成")
			}
			if err = c.finishAiMessage(ctx, session, current, &ai.Response{Content: "new result"}, 0, 0, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err != nil {
				t.Fatalf("当前轮结果未正常保存: %v", err)
			}
		})
	}
}

// newAiApprovalTestData 在独立测试库内按生成模型准备审批与消息表。
func newAiApprovalTestData(t *testing.T) *gendata.Data {
	t.Helper()
	dsn := *approvalTestDSNFlag
	if dsn == "" {
		t.Skip("使用 -args -approval-test-dsn=... 指向独立测试库以执行数据库集成测试")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&models.AiSession{}, &models.AiMessage{}, &models.AiToolApproval{}, &models.AiMessageEvent{}); err != nil {
		t.Fatal(err)
	}
	var store *gendata.Data
	store, err = gendata.NewData(map[string]*databasegorm.Client{databasegorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// TestAiShortcutResumeAndRetry 验证继续和重试都使用已授权的动作和服务端保存的结果。
func TestAiShortcutResumeAndRetry(t *testing.T) {
	c, ctx, session, source := newAiEventTestCase(t, &models.AiShortcut{}, &models.BaseUser{})
	store := c.tx.(*gendata.Data)
	query := store.Query(ctx).AiMessage
	db := query.WithContext(ctx).UnderlyingDB() //nolint:forbidigo // 仅为 SQLite 测试表注册 BIGINT 主键自增回调。
	err := db.Callback().Create().Before("gorm:create").Register("test_shortcut_message_id", func(tx *gorm.DB) {
		if tx.Statement.Schema.Table == models.TableNameAiMessage {
			tx.Statement.SetColumn("ID", source.ID+1)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionQuery := store.Query(ctx).AiSession
	if _, err = sessionQuery.WithContext(ctx).Where(sessionQuery.ID.Eq(session.ID)).UpdateSimple(sessionQuery.Terminal.Value(ai.TerminalAdmin)); err != nil {
		t.Fatal(err)
	}
	c.baseUserCase = NewBaseUserCase(c.BaseCase, gendata.NewBaseUserRepository(store))
	if err = c.baseUserCase.Create(ctx, &models.BaseUser{ID: session.UserID, TenantID: session.TenantID, UserName: "tester"}); err != nil {
		t.Fatal(err)
	}
	c.aiRuntime = &ai.Runtime{Runtime: agent.NewRuntime(agent.RuntimeConfig{})}
	repo := gendata.NewAiShortcutRepository(store)
	c.aiToolCase = NewAiToolCase(c.BaseCase, c.aiRuntime, repo, nil)
	const flow = "ai-shortcut/7/1"
	shortcut := &models.AiShortcut{
		ID: 7, TenantID: session.TenantID, Terminal: ai.TerminalAdmin, Status: int32(commonv1.Status_STATUS_ENABLE), Revision: 1,
		NodeConfig: `{
			"nodes":[{"id":"start","type":"START","step":"start"},{"id":"confirm","type":"CONFIRM","step":"confirm"},
				{"id":"branch","type":"BRANCH","step":"branch"},{"id":"matched","type":"CONFIRM","step":"matched"},{"id":"end","type":"END","step":"end"}],
			"edges":[{"from":"start","to":"confirm"},{"from":"confirm","to":"branch"},
				{"from":"branch","to":"matched","condition":"allowed == true"},{"from":"branch","to":"end","condition":"default"},{"from":"matched","to":"end"}]
		}`,
	}
	if err = repo.Create(ctx, shortcut); err != nil {
		t.Fatal(err)
	}
	reply := &ai.Response{
		Flow: flow, Step: "confirm", FlowResult: new(`{"allowed":true}`),
		BlocksJSON: fmt.Sprintf(`[{"action":{"flow":%q,"step":"confirm","type":"shortcut_continue"}}]`, flow),
	}
	const success = basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS
	if err = c.finishAiMessage(ctx, session, source, reply, 0, 0, int32(success)); err != nil {
		t.Fatal(err)
	}
	sessionID := strconv.FormatInt(session.ID, 10)
	sourceID := strconv.FormatInt(source.ID, 10)
	var response *basev1.SendAiMessageResponse
	response, err = c.SendAiMessage(ctx, &basev1.SendAiMessageRequest{
		SessionId: sessionID, Content: "继续",
		Action: &basev1.AiAction{
			Flow: flow, Step: "confirm", Type: "shortcut_continue",
			SourceMessageId: sourceID, FlowVersion: source.ID, ActionId: sourceID + ":0",
			PayloadJson: `{"allowed":false}`,
		},
	})
	if err != nil || len(response.GetMessages()) != 1 || response.Messages[0].GetOutputContent().GetStep() != "matched" {
		t.Fatalf("继续未使用服务端保存的结果: %v %v", response, err)
	}
	message := response.Messages[0]
	response, err = c.RegenerateAiMessage(ctx, &basev1.RegenerateAiMessageRequest{SessionId: sessionID, MessageId: message.GetId()})
	if err != nil || len(response.GetMessages()) != 1 || response.Messages[0].GetOutputContent().GetStep() != "matched" {
		t.Fatalf("重新生成没有恢复同一流程步骤: %v %v", response, err)
	}
	const failed = basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED
	target := query.WithContext(ctx).Where(query.ID.Eq(source.ID + 1))
	if _, err = target.UpdateSimple(query.Status.Value(int32(failed))); err != nil {
		t.Fatal(err)
	}
	retry := &basev1.RetryAiUserMessageRequest{SessionId: sessionID, MessageId: message.GetId()}
	response, err = c.RetryAiUserMessage(ctx, retry)
	if err != nil || len(response.GetMessages()) != 1 || response.Messages[0].GetOutputContent().GetStep() != "matched" {
		t.Fatalf("重试没有恢复同一流程步骤: %v %v", response, err)
	}
	if _, err = target.UpdateSimple(
		query.Status.Value(int32(failed)),
		query.InputContent.Value(ai.MarshalInputContent("继续", nil, "")),
		query.OutputContent.Value(ai.MarshalEmptyOutputContent()),
		query.Tools.Value(ai.MarshalTools([]ai.ToolUsage{{Name: "read", CallID: ai.ShortcutToolCallPrefix + "read"}})),
	); err != nil {
		t.Fatal(err)
	}
	if _, err = c.RetryAiUserMessage(ctx, retry); err == nil {
		t.Fatal("缺少原始动作的旧流程被当作普通消息执行")
	}
}

// gatedAiRunModel 在模型阶段阻塞，直到测试放行或运行上下文取消。
type gatedAiRunModel struct {
	lastInput string
	startOnce sync.Once
	started   chan struct{}
	release   chan struct{}
}

// markStarted 关闭首次进入模型调用的通知。
func (m *gatedAiRunModel) markStarted() {
	m.startOnce.Do(func() { close(m.started) })
}

// Generate 阻塞到放行或上下文取消，供非流式路径使用。
func (m *gatedAiRunModel) Generate(ctx context.Context, messages []*schema.AgenticMessage, _ ...model.Option) (*schema.AgenticMessage, error) {
	m.lastInput = agentmessage.Text(messages[len(messages)-1])
	m.markStarted()
	select {
	case <-m.release:
		return agentmessage.AIText("完成回复"), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Stream 阻塞到放行或上下文取消，随后送出完整回复文本。
func (m *gatedAiRunModel) Stream(ctx context.Context, messages []*schema.AgenticMessage, _ ...model.Option) (*schema.StreamReader[*schema.AgenticMessage], error) {
	m.lastInput = agentmessage.Text(messages[len(messages)-1])
	reader, writer := schema.Pipe[*schema.AgenticMessage](1)
	go func() {
		defer writer.Close()
		m.markStarted()
		select {
		case <-m.release:
			writer.Send(agentmessage.AIText("完成回复"), nil)
		case <-ctx.Done():
			writer.Send(nil, ctx.Err())
		}
	}()
	return reader, nil
}

// newGatedAiRuntimeCase 构造带阻塞模型的内存库消息链路，用于验证生成解耦与停止语义。
func newGatedAiRuntimeCase(t *testing.T) (*AiMessageCase, context.Context, *models.AiSession, *gatedAiRunModel) {
	t.Helper()
	c, ctx, session, message := newAiEventTestCase(t, &models.BaseUser{}, &models.AiShortcut{})
	store := c.tx.(*gendata.Data)
	var err error
	// SQLite 测试表没有 BIGINT 自增，为后续生成的助手消息与运行记录显式分配主键。
	db := store.Query(ctx).AiMessage.WithContext(ctx).UnderlyingDB() //nolint:forbidigo // 仅为 SQLite 测试表注册 BIGINT 主键回调。
	err = db.Callback().Create().Before("gorm:create").Register("test_gated_message_id", func(tx *gorm.DB) {
		if tx.Statement.Schema.Table == models.TableNameAiMessage {
			tx.Statement.SetColumn("ID", message.ID+1)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var approvalID atomic.Int64
	approvalID.Store(300)
	err = db.Callback().Create().Before("gorm:create").Register("test_gated_approval_id", func(tx *gorm.DB) {
		if tx.Statement.Schema.Table == models.TableNameAiToolApproval {
			tx.Statement.SetColumn("ID", approvalID.Add(1))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	c.baseUserCase = NewBaseUserCase(c.BaseCase, gendata.NewBaseUserRepository(store))
	if err = c.baseUserCase.Create(ctx, &models.BaseUser{ID: session.UserID, TenantID: session.TenantID, UserName: "tester"}); err != nil {
		t.Fatal(err)
	}
	// 结束基线消息让会话空闲，后续发送才能创建新一轮生成。
	if err = c.finishAiMessage(ctx, session, message, &ai.Response{Content: "上一条回复"}, 0, 0, int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS)); err != nil {
		t.Fatal(err)
	}
	var checkpointStore *data.AiCheckPointStore
	checkpointStore, err = data.NewAiCheckPointStore(c.aiApprovalRepo)
	if err != nil {
		t.Fatal(err)
	}
	runModel := &gatedAiRunModel{started: make(chan struct{}), release: make(chan struct{})}
	c.aiRuntime = &ai.Runtime{Runtime: agent.NewRuntime(agent.RuntimeConfig{
		Client:          &agent.AssistantClient{AgenticModel: runModel, ContextWindow: 32768, MaxOutputTokens: 1024},
		CheckPointStore: checkpointStore,
	})}
	return c, ctx, session, runModel
}

// TestAiShortcutPromptSnapshot 验证快捷提问的展示内容、模型输入、历史与重试互不混淆。
func TestAiShortcutPromptSnapshot(t *testing.T) {
	c, ctx, session, runModel := newGatedAiRuntimeCase(t)
	close(runModel.release)
	store := c.tx.(*gendata.Data)
	repo := gendata.NewAiShortcutRepository(store)
	c.aiToolCase = NewAiToolCase(c.BaseCase, c.aiRuntime, repo, nil)
	const prompt = "请按菜单路径给出操作指引"
	const extra = "\n怎么新增用户？\n列出步骤"
	record := &models.AiShortcut{ID: 8, TenantID: session.TenantID, Terminal: ai.TerminalAdmin, Status: int32(commonv1.Status_STATUS_ENABLE), ShortcutKey: "guide", Title: "导航助手", Prompt: prompt}
	err := repo.Create(ctx, record)
	if err != nil {
		t.Fatal(err)
	}
	req := &basev1.SendAiMessageRequest{SessionId: "101", Content: record.Title + extra, ShortcutKey: new("managed:guide")}
	if _, err = c.aiToolCase.resolveShortcutPrompt(ctx, ai.TerminalApp, req); err == nil {
		t.Fatal("不应使用其他终端的快捷入口")
	}
	var response *basev1.SendAiMessageResponse
	response, err = c.SendAiMessage(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	message := response.GetMessages()[0]
	if message.GetInputContent().GetContent() != req.Content || message.GetInputContent().GetShortcutPrompt() != prompt || runModel.lastInput != prompt+extra {
		t.Fatalf("展示或模型输入不正确：%v / %q", message.GetInputContent(), runModel.lastInput)
	}
	query := repo.Query(ctx).AiShortcut
	if _, err = query.WithContext(ctx).Where(query.ID.Eq(record.ID)).UpdateSimple(query.Prompt.Value("新提示词")); err != nil {
		t.Fatal(err)
	}
	var history []ai.Message
	history, err = c.buildHistory(ctx, session.TenantID, session.ID)
	if err != nil || len(history) < 2 || history[len(history)-2].Content != prompt+extra {
		t.Fatalf("历史未使用原始提示词：%v / %v", history, err)
	}
	runModel.lastInput = ""
	_, err = c.UpdateAiMessage(ctx, &basev1.UpdateAiMessageRequest{SessionId: req.SessionId, MessageId: message.GetId(), Content: record.Title})
	if !errors.Is(err, errorsx.Conflict("")) || runModel.lastInput != "" {
		t.Fatalf("快捷提问不应允许编辑或触发模型：%q / %v", runModel.lastInput, err)
	}
	response, err = c.RegenerateAiMessage(ctx, &basev1.RegenerateAiMessageRequest{SessionId: req.SessionId, MessageId: message.GetId()})
	if err != nil || runModel.lastInput != prompt+extra || response.GetMessages()[0].GetInputContent().GetShortcutPrompt() != prompt || response.GetMessages()[0].GetInputContent().GetContent() != req.Content {
		t.Fatalf("编辑被拒后重试未保留原始提示词和补充内容：%q / %v", runModel.lastInput, err)
	}
}

// TestAiPlainMessageEdit 验证手动输入快捷标题的普通消息仍可编辑并重新生成。
func TestAiPlainMessageEdit(t *testing.T) {
	c, ctx, _, runModel := newGatedAiRuntimeCase(t)
	close(runModel.release)
	response, err := c.SendAiMessage(ctx, &basev1.SendAiMessageRequest{SessionId: "101", Content: "导航助手"})
	if err != nil {
		t.Fatal(err)
	}
	req := &basev1.UpdateAiMessageRequest{SessionId: "101", MessageId: response.GetMessages()[0].GetId(), Content: "如何新增用户？"}
	response, err = c.UpdateAiMessage(ctx, req)
	if err != nil || runModel.lastInput != req.Content || response.GetMessages()[0].GetInputContent().GetContent() != req.Content {
		t.Fatalf("普通消息编辑未生效：%q / %v", runModel.lastInput, err)
	}
}

// TestAiMessageRunSurvivesDisconnectedRequest 验证浏览器请求取消后生成继续完成并落成功终态。
func TestAiMessageRunSurvivesDisconnectedRequest(t *testing.T) {
	c, ctx, _, runModel := newGatedAiRuntimeCase(t)
	reqCtx, cancelReq := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- c.StreamAiMessage(reqCtx, &basev1.SendAiMessageRequest{SessionId: "101", Content: "你好"}, dto.AiStreamEmitterFunc(func(dto.AiStreamEvent, dto.AiStreamPayload) error { return nil }))
	}()
	select {
	case <-runModel.started:
	case runErr := <-done:
		t.Fatalf("生成在进入模型前结束: %v", runErr)
	}
	// 模拟浏览器连接断开：请求上下文取消不再终止生成，放行后模型结果照常落库。
	cancelReq()
	time.Sleep(50 * time.Millisecond)
	close(runModel.release)
	var err error
	if err = <-done; err != nil {
		t.Fatalf("连接断开后生成未继续完成: %v", err)
	}
	var list *basev1.ListAiMessageResponse
	list, err = c.ListAiMessage(ctx, &basev1.ListAiMessageRequest{SessionId: "101"})
	if err != nil {
		t.Fatal(err)
	}
	messages := list.GetMessages()
	last := messages[len(messages)-1]
	if last.GetStatus() != basev1.AiMessageStatus_AI_MESSAGE_STATUS_SUCCESS || !strings.Contains(last.GetOutputContent().GetContent(), "完成回复") {
		t.Fatalf("断开连接后回复未成功落库: %+v", last)
	}
	remaining := 0
	c.aiSessionCase.aiRuns.Range(func(_, _ any) bool {
		remaining++
		return true
	})
	if remaining != 0 {
		t.Fatalf("运行结束后仍有 %d 条未清理的执行注册", remaining)
	}
}

// TestStopAiMessageCancelsGeneratingRun 验证停止接口取消进行中的生成并写入可读终态。
func TestStopAiMessageCancelsGeneratingRun(t *testing.T) {
	c, ctx, session, runModel := newGatedAiRuntimeCase(t)
	done := make(chan error, 1)
	go func() {
		done <- c.StreamAiMessage(ctx, &basev1.SendAiMessageRequest{SessionId: "101", Content: "你好"}, dto.AiStreamEmitterFunc(func(dto.AiStreamEvent, dto.AiStreamPayload) error { return nil }))
	}()
	select {
	case <-runModel.started:
	case runErr := <-done:
		t.Fatalf("生成在进入模型前结束: %v", runErr)
	}
	query := c.aiMessageRepo.Query(ctx).AiMessage
	generating, err := query.WithContext(ctx).Where(query.TenantID.Eq(session.TenantID), query.SessionID.Eq(session.ID), query.Status.Eq(int32(basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING))).First()
	if err != nil {
		t.Fatal(err)
	}
	var response *basev1.SendAiMessageResponse
	response, err = c.StopAiMessage(ctx, &basev1.StopAiMessageRequest{SessionId: "101", MessageId: strconv.FormatInt(generating.ID, 10)})
	if err != nil || len(response.GetMessages()) != 1 {
		t.Fatalf("停止生成失败: %v %+v", err, response)
	}
	if err = <-done; err != nil {
		t.Fatalf("停止后流式响应异常: %v", err)
	}
	var list *basev1.ListAiMessageResponse
	list, err = c.ListAiMessage(ctx, &basev1.ListAiMessageRequest{SessionId: "101"})
	if err != nil {
		t.Fatal(err)
	}
	messages := list.GetMessages()
	last := messages[len(messages)-1]
	if last.GetStatus() != basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED {
		t.Fatalf("停止后消息状态 = %v", last.GetStatus())
	}
	output := last.GetOutputContent()
	if output.GetContent() != "The generation was stopped before completion." || strings.Contains(output.GetFallbackReason(), "context canceled") {
		t.Fatalf("停止文案未收敛: %q %q", output.GetContent(), output.GetFallbackReason())
	}
	assertAiReplyErrorCode(t, output.GetBlocksJson(), "REPLY_STOPPED")
	if _, err = c.StopAiMessage(ctx, &basev1.StopAiMessageRequest{SessionId: "101", MessageId: strconv.FormatInt(generating.ID, 10)}); !errors.Is(err, errorsx.Conflict("")) {
		t.Fatalf("已停止消息重复停止应冲突: %v", err)
	}
}

// TestDeleteAiSessionCancelsGeneratingRun 验证删除会话终止本进程内进行中的生成运行。
func TestDeleteAiSessionCancelsGeneratingRun(t *testing.T) {
	c, ctx, _, runModel := newGatedAiRuntimeCase(t)
	done := make(chan error, 1)
	go func() {
		done <- c.StreamAiMessage(ctx, &basev1.SendAiMessageRequest{SessionId: "101", Content: "你好"}, dto.AiStreamEmitterFunc(func(dto.AiStreamEvent, dto.AiStreamPayload) error { return nil }))
	}()
	select {
	case <-runModel.started:
	case runErr := <-done:
		t.Fatalf("生成在进入模型前结束: %v", runErr)
	}
	var err error
	if _, err = c.aiSessionCase.DeleteAiSession(ctx, &basev1.DeleteAiSessionRequest{Id: "101"}); err != nil {
		t.Fatalf("删除会话失败: %v", err)
	}
	if err = <-done; err != nil {
		t.Fatalf("删除会话后流式响应异常: %v", err)
	}
	remaining := 0
	c.aiSessionCase.aiRuns.Range(func(_, _ any) bool {
		remaining++
		return true
	})
	if remaining != 0 {
		t.Fatalf("删除会话后仍有 %d 条未清理的执行注册", remaining)
	}
}

// TestStopAiMessageWithoutInProcessRunFallsBackToStoreState 验证进程内无运行时按生成版本直接终止并保持幂等冲突。
func TestStopAiMessageWithoutInProcessRunFallsBackToStoreState(t *testing.T) {
	c, ctx, _, _ := newAiEventTestCase(t)
	var response *basev1.SendAiMessageResponse
	var err error
	response, err = c.StopAiMessage(ctx, &basev1.StopAiMessageRequest{SessionId: "101", MessageId: "201"})
	if err != nil || len(response.GetMessages()) != 1 {
		t.Fatalf("兜底停止失败: %v %+v", err, response)
	}
	message := response.GetMessages()[0]
	if message.GetStatus() != basev1.AiMessageStatus_AI_MESSAGE_STATUS_FAILED {
		t.Fatalf("兜底停止未落失败态: %+v", message)
	}
	output := message.GetOutputContent()
	if output.GetContent() != "The generation was stopped before completion." {
		t.Fatalf("兜底停止文案 = %q", output.GetContent())
	}
	assertAiReplyErrorCode(t, output.GetBlocksJson(), "REPLY_STOPPED")
	if _, err = c.StopAiMessage(ctx, &basev1.StopAiMessageRequest{SessionId: "101", MessageId: "201"}); !errors.Is(err, errorsx.Conflict("")) {
		t.Fatalf("已终止消息重复停止应冲突: %v", err)
	}
}
