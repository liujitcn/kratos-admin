package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/eino-contrib/jsonschema"
	"github.com/go-kratos/kratos/v3/errors"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/plugin"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/data"
)

// TestAgentWorkflowToolSchema 验证审批任务参数使用整数枚举契约。
func TestAgentWorkflowToolSchema(t *testing.T) {
	registered, err := adminv1.NewWorkflowTaskServicePageMyWorkflowTaskAgentTool(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw := publishedAgentSchema(t, registered, "/system.admin.v1.WorkflowTaskService/PageMyWorkflowTask")
	for _, test := range []struct {
		value string
		valid bool
	}{
		{`1`, true}, {`"WORKFLOW_LIST_TYPE_PENDING"`, true},
		{`"1"`, false}, {`"pending"`, false}, {`999`, false},
	} {
		err = plugin.ValidateArguments(raw, `{"list_type":`+test.value+`}`)
		if (err == nil) != test.valid {
			t.Errorf("枚举 %s 的工具契约校验结果不符: %v", test.value, err)
		}
	}
}

// TestAgentProjectToolSchema 验证模型看到的分页默认值、数值边界和表单必填项。
func TestAgentProjectToolSchema(t *testing.T) {
	page, err := adminv1.NewBaseTenantProjectServicePageBaseTenantProjectAgentTool(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw := publishedAgentSchema(t, page, adminv1.OperationBaseTenantProjectServicePageBaseTenantProject)
	var input jsonschema.Schema
	if err = json.Unmarshal([]byte(raw), &input); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]float64{"page_num": 1, "page_size": 10} {
		field, ok := input.Properties.Get(key)
		if !ok || field.Default != want {
			t.Errorf("%s 缺少默认值 %v: %s", key, want, raw)
		}
	}
	for _, args := range []string{`{}`, `{"page_num":1,"page_size":1}`, `{"page_num":1000000,"page_size":100}`} {
		if err = plugin.ValidateArguments(raw, args); err != nil {
			t.Errorf("合法分页参数 %s 被拒绝: %v", args, err)
		}
	}
	for _, args := range []string{`{"page_num":0}`, `{"page_num":1000001}`, `{"page_size":0}`, `{"page_size":101}`} {
		if err = plugin.ValidateArguments(raw, args); err == nil {
			t.Errorf("越界分页参数 %s 被放行", args)
		}
	}
	var create tool.InvokableTool
	create, err = adminv1.NewBaseTenantProjectServiceCreateBaseTenantProjectAgentTool(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw = publishedAgentSchema(t, create, adminv1.OperationBaseTenantProjectServiceCreateBaseTenantProject)
	if err = plugin.ValidateArguments(raw, `{}`); err == nil {
		t.Error("创建工具未声明项目表单必填")
	}
}

// publishedAgentSchema 按内置工具同步和加载流程取得模型实际可见的契约。
func publishedAgentSchema(t *testing.T, registered tool.BaseTool, operation string) string {
	t.Helper()
	info, err := registered.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var value *jsonschema.Schema
	value, err = info.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	raw, err = json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = agentToolSchema(operation, raw)
	if err != nil {
		t.Fatal(err)
	}
	var exposed tool.BaseTool
	exposed, err = agentToolWithSchema(t.Context(), registered, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	info, err = exposed.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	value, err = info.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestAgentPageDefaults 验证仅补全缺失字段，保留租户限制、显式参数和各接口的分页约定。
func TestAgentPageDefaults(t *testing.T) {
	ctx := engine.ContextWithAuthClaims(t.Context(), (&data.UserTokenPayload{TenantId: 7, UserId: 3}).MakeAuthClaims())
	const project = adminv1.OperationBaseTenantProjectServicePageBaseTenantProject
	var err error
	var prepared string
	for _, test := range []struct {
		operation, input string
		page, size       int64
	}{
		{project, `{}`, 1, 10},
		{project, `{"page_num":3}`, 3, 10},
		{project, `{"pageSize":30}`, 1, 30},
		{project, `{"pageNum":"2","page_size":100}`, 2, 100},
		{adminv1.OperationBaseFileServicePageBaseFile, `{}`, 1, 20},
		{adminv1.OperationBaseApiLogServicePageBaseApiLog, `{}`, 1, 10},
	} {
		prepared, err = prepareAgentToolArguments(ctx, test.operation, test.input)
		if err != nil {
			t.Errorf("%s %s: %v", test.operation, test.input, err)
			continue
		}
		var fields map[string]int64
		if err = json.Unmarshal([]byte(prepared), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["page_num"] != test.page || fields["page_size"] != test.size || fields["tenant_id"] != 7 {
			t.Errorf("%s %s 生成的参数不符: %s", test.operation, test.input, prepared)
		}
	}
	for _, input := range []string{
		`{"pageNum":0}`, `{"page_size":0}`, `{"page_size":101}`, `{"page_num":1000001}`,
		`{"page_num":1,"pageNum":2}`, `{"page_num":1,"page_num":2}`, `{"other":1}`,
	} {
		_, err = prepareAgentToolArguments(ctx, project, input)
		if errors.Reason(err) != errorsx.ReasonInvalidArgument {
			t.Errorf("非法分页输入 %s 未被拒绝: %v", input, err)
		}
	}
	_, err = prepareAgentToolArguments(ctx, project, `{"tenant_id":8}`)
	if errors.Reason(err) != errorsx.ReasonPermissionDenied {
		t.Fatalf("越权租户未被拒绝: %v", err)
	}
	prepared, err = prepareAgentToolArguments(ctx, basev1.OperationAiPluginServiceListAiPluginTool, `{"plugin_id":"1"}`)
	if err != nil || strings.Contains(prepared, "page_") || !strings.Contains(prepared, `"plugin_id":"1"`) {
		t.Fatalf("默认不分页的工具参数被改写: %s, %v", prepared, err)
	}
}

// TestAgentToolArgumentFeedback 验证模型可按字段修正参数，且收不到原始输入或内部错误。
func TestAgentToolArgumentFeedback(t *testing.T) {
	ctx := engine.ContextWithAuthClaims(t.Context(), (&data.UserTokenPayload{TenantId: 7, UserId: 3}).MakeAuthClaims())
	handler := middleware.NewToolMetricsHandler(nil, nil)
	wrapped, err := handler.WrapInvokableToolCall(ctx, func(ctx context.Context, args string, _ ...tool.Option) (string, error) {
		return prepareAgentToolArguments(ctx, adminv1.OperationBaseTenantProjectServicePageBaseTenantProject, args)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args   string
		fields []string
	}{
		{`{"name":"private-input","page_num":0,"page_size":101}`, []string{"page_num", "page_size"}},
		{`{"page_num":"private-input"}`, nil},
	} {
		var output string
		output, err = wrapped(ctx, test.args)
		if err != nil {
			t.Fatal(err)
		}
		var failure struct {
			Reason  string `json:"reason"`
			Details struct {
				InvalidFields []string `json:"invalid_fields"`
			} `json:"details"`
			Note string `json:"note"`
		}
		if err = json.Unmarshal([]byte(output), &failure); err != nil {
			t.Fatal(err)
		}
		if failure.Reason != errorsx.ReasonInvalidArgument || !slices.Equal(failure.Details.InvalidFields, test.fields) || !strings.Contains(failure.Note, "correct") {
			t.Errorf("工具参数纠错信息不符: %s", output)
		}
		if strings.Contains(output, "private-input") || strings.Contains(output, "metadata") {
			t.Errorf("工具参数错误泄漏了原始值或内部信息: %s", output)
		}
	}
}

// TestPrepareAgentToolArguments 验证枚举名与数值均可执行，非法值和重复字段仍被拒绝。
func TestPrepareAgentToolArguments(t *testing.T) {
	for _, value := range []string{`1`, `"WORKFLOW_LIST_TYPE_PENDING"`} {
		prepared, err := prepareAgentToolArguments(t.Context(), "/system.admin.v1.WorkflowTaskService/PageMyWorkflowTask", fmt.Sprintf(`{"list_type":%s,"page_num":1,"page_size":10}`, value))
		if err != nil || !strings.Contains(prepared, `"list_type":1`) {
			t.Fatalf("合法枚举未转换为执行参数: %s, %v", prepared, err)
		}
	}
	for _, arguments := range []string{
		`{"list_type":999,"page_num":1,"page_size":10}`,
		`{"list_type":1,"listType":2,"page_num":1,"page_size":10}`,
		`{"list_type":"1","page_num":1,"page_size":10}`,
	} {
		_, err := prepareAgentToolArguments(t.Context(), "/system.admin.v1.WorkflowTaskService/PageMyWorkflowTask", arguments)
		if err == nil {
			t.Fatalf("非法参数被放行: %s", arguments)
		}
	}
}
