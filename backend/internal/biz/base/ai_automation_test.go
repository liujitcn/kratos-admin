package biz

import (
	"testing"
	"time"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
)

// TestAiAutomationRecoveryPreservesApprovalOutcome 验证后台到期和租约丢失均保留准确的审批结果。
func TestAiAutomationRecoveryPreservesApprovalOutcome(t *testing.T) {
	for _, scenario := range []struct {
		name           string
		runStatus      string
		approvalStatus int32
		messageStatus  basev1.AiMessageStatus
		wantRun        string
		wantState      string
		wantExecution  string
	}{
		{"pending approval expires", "waiting_approval", aiRunPending, basev1.AiMessageStatus_AI_MESSAGE_STATUS_WAITING_APPROVAL, "expired", "expired", "not_run"},
		{"approved tool loses lease", "running", aiRunRunning, basev1.AiMessageStatus_AI_MESSAGE_STATUS_GENERATING, "unknown", "approved", "unknown"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			c, ctx, session, message := newAiEventTestCase(t, &models.AiAutomation{}, &models.AiAutomationRun{})
			automation := NewAiAutomationCase(c.BaseCase, c.tx, data.NewAiAutomationRepository(c.aiMessageRepo), data.NewAiAutomationRunRepository(c.aiMessageRepo), nil, c.aiSessionCase, c, nil, nil)
			now := time.Now().Truncate(time.Millisecond)
			plan := &models.AiAutomation{ID: 401, TenantID: session.TenantID, OwnerUserID: session.UserID, ActiveRunID: 402, Revision: 1, Status: "active", KnowledgeBaseIds: "[]", Plugins: "[]", Schedule: "{}"}
			err := automation.Create(ctx, plan)
			if err != nil {
				t.Fatal(err)
			}
			run := &models.AiAutomationRun{ID: plan.ActiveRunID, AutomationID: plan.ID, TenantID: session.TenantID, OwnerUserID: session.UserID, SessionID: session.ID, Status: scenario.runStatus, Configuration: "{}", LeaseVersion: 1, LeaseUntil: now.Add(-time.Minute).UnixMilli()}
			output := &ai.Response{Approval: &ai.Approval{ID: "current", ExpiresAt: now}}
			if scenario.approvalStatus == aiRunRunning {
				run.ToolStarted = 1
				output.Approval = nil
				output.BlocksJSON = `[{"type":"approval_outcome","approval_id":"current","state":"approved","execution":"unknown"}]`
			}
			if err = automation.runRepo.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			sessionQuery := c.aiSessionCase.Query(ctx).AiSession
			_, err = sessionQuery.WithContext(ctx).Where(sessionQuery.ID.Eq(session.ID)).UpdateColumnSimple(sessionQuery.AutomationID.Value(plan.ID), sessionQuery.AutomationRunID.Value(run.ID))
			if err != nil {
				t.Fatal(err)
			}
			messageQuery := c.aiMessageRepo.Query(ctx).AiMessage
			_, err = messageQuery.WithContext(ctx).Where(messageQuery.ID.Eq(message.ID)).UpdateColumnSimple(messageQuery.Status.Value(int32(scenario.messageStatus)), messageQuery.OutputContent.Value(ai.MarshalReplyContent(output)))
			if err != nil {
				t.Fatal(err)
			}
			approval := &models.AiToolApproval{ID: 301, ApprovalID: "current", TenantID: session.TenantID, UserID: session.UserID, SessionID: session.ID, MessageID: message.ID, RuntimeState: "{}", PendingCalls: "[]", CheckpointData: []byte("checkpoint"), Status: scenario.approvalStatus, ExpiresAt: now}
			if err = c.aiApprovalRepo.Create(ctx, approval); err != nil {
				t.Fatal(err)
			}
			if err = automation.recoverAutomationRuns(ctx, now); err != nil {
				t.Fatal(err)
			}
			run, err = automation.runRepo.FindByID(ctx, run.ID)
			if err != nil || run.Status != scenario.wantRun || run.LeaseVersion != 2 {
				t.Fatalf("自动化执行未终止: %v %+v", err, run)
			}
			plan, err = automation.FindByID(ctx, plan.ID)
			if err != nil || plan.ActiveRunID != 0 {
				t.Fatalf("计划仍然被占用: %v %+v", err, plan)
			}
			approval, err = c.aiApprovalRepo.FindByID(ctx, approval.ID)
			if err != nil || approval.Status != aiRunExpired || len(approval.CheckpointData) != 0 {
				t.Fatalf("审批检查点仍可恢复: %v %+v", err, approval)
			}
			message, err = c.aiMessageRepo.FindByID(ctx, message.ID)
			if err != nil {
				t.Fatal(err)
			}
			item := c.ToDTO(message)
			assertAiApprovalOutcome(t, item, approval.ApprovalID, scenario.wantState, scenario.wantExecution, false)
			if item.GetOutputContent().GetApproval() != nil {
				t.Fatal("已终止的执行仍显示待审批")
			}
		})
	}
}
