package biz

import (
	"testing"
	"time"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
)

// TestWorkflowAllPages 验证创建、办结与提交顺序不一致时跨页不重不漏，已办单页仍按办结时间排序。
func TestWorkflowAllPages(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.WorkflowTask), new(models.WorkflowInstance), new(models.WorkflowDefinition), new(models.BaseUser))
	tasks := NewWorkflowTaskCase(nil, data.NewWorkflowTaskRepository(store), nil, data.NewWorkflowInstanceRepository(store), data.NewWorkflowDefinitionRepository(store), data.NewBaseUserRepository(store))
	now := time.Now().Truncate(time.Second)
	var err error
	for _, i := range []int64{1, 2} {
		task := &models.WorkflowTask{ID: i, TenantID: 1, AssigneeUserID: 2, InstanceID: i, Status: workflowStatusTaskApproved, CreatedAt: now.Add(-time.Duration(4-i) * time.Hour), UpdatedAt: now.Add(-time.Duration(i) * time.Minute)}
		if err = client.Create(task).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, i := range []int64{3, 4, 5} {
		instance := &models.WorkflowInstance{ID: i, TenantID: 1, ApplicantUserID: 2, CreatedAt: now.Add(-time.Duration(i) * time.Hour)}
		if i != 5 {
			submit := now.Add(time.Duration(i-5) * time.Minute)
			instance.SubmitAt = &submit
		}
		if err = client.Create(instance).Error; err != nil {
			t.Fatal(err)
		}
	}
	var items []*adminv1.MyWorkflowTaskItem
	var total int64
	for page, want := range []int64{4, 3, 2, 1, 5} {
		items, total, err = tasks.pageMyAll(t.Context(), 1, 2, &adminv1.PageMyWorkflowTaskRequest{PageNum: int64(page + 1), PageSize: 1})
		if err != nil || total != 5 || len(items) != 1 || items[0].InstanceId != want {
			t.Fatalf("第 %d 页期望实例 %d, total=%d items=%v err=%v", page+1, want, total, items, err)
		}
	}
	items, total, err = tasks.pageMyDone(t.Context(), 1, 2, &adminv1.PageMyWorkflowTaskRequest{PageNum: 1, PageSize: 1, ListType: adminv1.WorkflowListType_WORKFLOW_LIST_TYPE_DONE})
	if err != nil || total != 2 || len(items) != 1 || items[0].TaskId != 1 {
		t.Fatalf("已办单页顺序错误: %v, %v", items, err)
	}
}
