package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/tool"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/bi/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/query"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/biz"
	modelconfig "github.com/liujitcn/kratos-kit/ai/model"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/database/gorm/driver"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
)

// TestBuildBiCardGuideBlocksRendersQueryPreview 验证展示实际列、保留建卡来源并限制预览行数。
func TestBuildBiCardGuideBlocksRendersQueryPreview(t *testing.T) {
	blocks := buildBiCardGuideBlocks(agent.ToolUsage{Status: "success", Output: `{"title":"指标概览","chart_type":"metric_grid","query":{"source_code":"test"},"result":{"query_record_id":7,"columns":[{"code":"total","name":"数量","unit":"件"}],"rows":[{"values":["9007199254740999"]},{"values":["2"]},{"values":["3"]},{"values":["4"]},{"values":["5"]},{"values":["6"]},{"values":["7"]},{"values":["8"]}],"truncated":true}}`})
	if len(blocks) != 1 || blocks[0]["type"] != "bi_query_result" || blocks[0]["chart_type"] != "metric_grid" || blocks[0]["query_record_id"] != int64(7) {
		t.Fatalf("查询预览未保留真实建卡来源: %v", blocks)
	}
	raw, err := json.Marshal(blocks[0])
	if err != nil {
		t.Fatal(err)
	}
	var block struct {
		Columns []struct {
			Name string `json:"name"`
			Unit string `json:"unit"`
		} `json:"columns"`
		Rows []struct {
			Values []string `json:"values"`
		} `json:"rows"`
		RowCount  int  `json:"row_count"`
		Truncated bool `json:"truncated"`
	}
	if err = json.Unmarshal(raw, &block); err != nil {
		t.Fatal(err)
	}
	if len(block.Columns) != 1 || block.Columns[0].Name != "数量" || block.Columns[0].Unit != "件" || len(block.Rows) != 6 || block.Rows[0].Values[0] != "9007199254740999" || block.RowCount != 8 || !block.Truncated {
		t.Fatalf("查询预览未保留列、值或裁剪状态: %+v", block)
	}
}

// TestAskBiQueryEmitsOnlyCatalogClarification 验证嵌套模型只能提出当前目录中可查询的指标口径。
func TestAskBiQueryEmitsOnlyCatalogClarification(t *testing.T) {
	for _, test := range []struct {
		name    string
		answer  string
		allowed bool
	}{
		{name: "当前项目可用指标", answer: `{"clarification":{"source_code":"orders","measure_codes":["paid","net"]}}`, allowed: true},
		{name: "模型虚构指标", answer: `{"clarification":{"source_code":"orders","measure_codes":["paid","invented"]}}`},
		{name: "其他项目数据源", answer: `{"clarification":{"source_code":"another_project","measure_codes":["paid","net"]}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			cards, _ := newBiWorkflowTestCases(t, test.answer)
			queries := cards.biQueryCase
			err := queries.biSourceCase.registry.Register(biClarificationTestSource{})
			if err != nil {
				t.Fatal(err)
			}
			var client *model.AssistantClient
			client, err = queries.modelStore.ResolveAssistantClient(1, "test")
			if err != nil {
				t.Fatal(err)
			}
			ctx := agent.ContextWithAssistantClient(biCardTestContext(1, 10, 42), client)
			handler := middleware.NewToolMetricsHandler(nil, nil)
			var wrapped func(context.Context, string, ...tool.Option) (string, error)
			wrapped, err = handler.WrapInvokableToolCall(ctx, func(ctx context.Context, _ string, _ ...tool.Option) (string, error) {
				_, askErr := queries.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "统计销售额"})
				return "", askErr
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var output string
			output, err = wrapped(ctx, "{}")
			if err != nil {
				t.Fatal(err)
			}
			blocks := buildBiCardGuideBlocks(agent.ToolUsage{Status: "error", Input: `{"question":"统计销售额"}`, Output: output})
			if !test.allowed {
				if len(blocks) != 0 || strings.Contains(output, "invented") || strings.Contains(output, "another_project") {
					t.Fatalf("不可用口径不得进入对话: %s %v", output, blocks)
				}
				return
			}
			if len(blocks) != 1 || blocks[0]["type"] != "bi_query_clarification" || blocks[0]["question"] != "统计销售额" {
				t.Fatalf("缺少可交互的澄清选项: %s %v", output, blocks)
			}
			if !strings.Contains(output, "实付销售额") || !strings.Contains(output, "净销售额") || !strings.Contains(output, "订单数据") {
				t.Fatalf("澄清应使用目录的原始名称: %s", output)
			}
		})
	}
}

// biClarificationTestSource 提供可由当前查询范围读取的指标目录。
type biClarificationTestSource struct{ biQueryRecordTestSource }

// Code 返回澄清测试使用的数据源编码。
func (biClarificationTestSource) Code() string { return "orders" }

// Descriptor 返回两项已定义的销售额指标。
func (biClarificationTestSource) Descriptor(context.Context, bi.Scope) (bi.SourceDescriptor, error) {
	return bi.SourceDescriptor{Code: "orders", Name: "订单数据", Measures: []bi.MeasureDescriptor{
		{Code: "paid", Name: "实付销售额", Type: bi.FieldTypeNumber, Unit: "元"},
		{Code: "net", Name: "净销售额", Type: bi.FieldTypeNumber, Unit: "元"},
	}}, nil
}

// TestBuildBiCardGuideBlocksHandlesEmptyRows 验证空结果保留真实查询范围并省略建卡动作。
func TestBuildBiCardGuideBlocksHandlesEmptyRows(t *testing.T) {
	blocks := buildBiCardGuideBlocks(agent.ToolUsage{Status: "success", Input: `{"question":"统计今天的订单"}`, Output: `{"query":{"source_code":"test","time_range":{"field":"date","start":"2026-11-25","end":"2026-11-26","end_exclusive":true}},"result":{"query_record_id":7}}`})
	if len(blocks) != 1 || blocks[0]["type"] != "bi_query_empty" || blocks[0]["question"] != "统计今天的订单" || blocks[0]["query_record_id"] != nil || blocks[0]["query"] == nil {
		t.Fatalf("空结果没有保留查询范围或错误地展示建卡来源: %v", blocks)
	}
}

// TestBuildBiCardGuideBlocksUsesTypedPermission 验证权限提示依赖服务端原因，不从文案推断。
func TestBuildBiCardGuideBlocksUsesTypedPermission(t *testing.T) {
	blocks := buildBiCardGuideBlocks(agent.ToolUsage{Status: "error", Output: `{"error":"internal summary","reason":"PERMISSION_DENIED"}`})
	if len(blocks) != 1 || blocks[0]["type"] != "bi_permission_denied" || blocks[0]["code"] != "PERMISSION_DENIED" {
		t.Fatalf("权限原因未生成结构化提示: %v", blocks)
	}
	blocks = buildBiCardGuideBlocks(agent.ToolUsage{Status: "error", Output: `{"error":"PERMISSION_DENIED"}`})
	if len(blocks) != 0 {
		t.Fatalf("文案不应生成权限提示: %v", blocks)
	}
}

// TestAskBiQueryUsesSelectedModel 验证问数实际调用指定模型、沿用对话模型，并拒绝无效选择。
func TestAskBiQueryUsesSelectedModel(t *testing.T) {
	for _, test := range []struct {
		name         string
		providerID   int64
		modelName    string
		useChatModel bool
		wantClient   int
		wantError    bool
	}{
		{name: "未指定时使用默认模型", wantClient: 0},
		{name: "选择同供应商的另一个模型", providerID: 1, modelName: "model-b", wantClient: 1},
		{name: "按供应商区分同名模型", providerID: 2, modelName: "model-b", wantClient: 2},
		{name: "对话工具沿用本轮模型", providerID: 1, modelName: "model-a", useChatModel: true, wantClient: 2},
		{name: "供应商无效", providerID: 9, modelName: "model-a", wantError: true},
		{name: "模型无效", providerID: 1, modelName: "missing", wantError: true},
		{name: "模型选择不完整", providerID: 1, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			securityRuntimeConfig := securityconfig.Current()
			securityRuntimeConfig.AIAllowedCIDRs = []string{"127.0.0.1/32"}
			securityconfig.Set(securityRuntimeConfig)
			t.Cleanup(func() { securityconfig.Set(securityconfig.Default()) })
			var calls [3]atomic.Int32
			providers := []model.ProviderModel{
				{ProviderID: 1, Config: &modelconfig.ModelConfig{ModelName: "model-a"}},
				{ProviderID: 1, Config: &modelconfig.ModelConfig{ModelName: "model-b"}},
				{ProviderID: 2, Config: &modelconfig.ModelConfig{ModelName: "model-b"}},
			}
			for index, provider := range providers {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
					var payload struct {
						Model string `json:"model"`
					}
					err := json.NewDecoder(request.Body).Decode(&payload)
					if err != nil {
						t.Error(err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if payload.Model != provider.Config.ModelName {
						t.Errorf("模型请求 = %q，期望 %q", payload.Model, provider.Config.ModelName)
					}
					calls[index].Add(1)
					w.Header().Set("Content-Type", "application/json")
					if err = json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"query":{"source_code":"test","measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`}, "finish_reason": "stop"}},
					}); err != nil {
						t.Error(err)
					}
				}))
				t.Cleanup(server.Close)
				provider.Config.Provider = modelconfig.ProviderOpenAICompatible
				provider.Config.APIKey = "test"
				provider.Config.BaseURL = server.URL
			}
			modelStore := model.NewRegistry()
			modelStore.Replace(providers)
			registry := bi.NewRegistry()
			err := registry.Register(biQueryRecordTestSource{})
			if err != nil {
				t.Fatal(err)
			}
			ctx := biCardTestContext(1, 10, 42)
			if test.useChatModel {
				var client *model.AssistantClient
				client, err = modelStore.ResolveAssistantClient(2, "model-b")
				if err != nil {
					t.Fatal(err)
				}
				ctx = agent.ContextWithAssistantClient(ctx, client)
			}
			store := newBiQueryRecordTestStore(t)
			baseCase := &biz.BaseCase{}
			sourceCase := NewBiSourceCase(baseCase, store, data.NewBiSourceRepository(store), registry, nil, data.NewBiCardRepository(store), data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), nil)
			c := NewBiQueryCase(baseCase, sourceCase, modelStore, data.NewBiQueryRepository(store))
			_, err = c.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "统计用户数量", ProviderId: test.providerID, ModelName: test.modelName})
			if test.wantError {
				if err == nil || !strings.Contains(err.Error(), "AI供应商或模型选择无效") {
					t.Fatalf("无效选择未被拒绝: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			for index := range calls {
				want := int32(0)
				if !test.wantError && index == test.wantClient {
					want = 1
				}
				if got := calls[index].Load(); got != want {
					t.Errorf("客户端 %d 调用次数 = %d，期望 %d", index, got, want)
				}
			}
		})
	}
}

// TestAskBiQueryRetriesInvalidPlan 验证校验失败时回喂错误重试一次，语义拒绝与不可修复错误不重试。
func TestAskBiQueryRetriesInvalidPlan(t *testing.T) {
	securityRuntimeConfig := securityconfig.Current()
	securityRuntimeConfig.AIAllowedCIDRs = []string{"127.0.0.1/32"}
	securityconfig.Set(securityRuntimeConfig)
	t.Cleanup(func() { securityconfig.Set(securityconfig.Default()) })
	for _, test := range []struct {
		name        string
		first       string
		second      string
		wantCalls   int32
		wantErrPart string
	}{
		{
			name:      "维度不存在时修正重试",
			first:     `{"query":{"source_code":"test","dimensions":["no_such_dim"],"measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`,
			second:    `{"query":{"source_code":"test","measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`,
			wantCalls: 2,
		},
		{
			name:        "语义拒绝不重试",
			first:       `{"error":"缺少所需指标"}`,
			wantCalls:   1,
			wantErrPart: "缺少所需指标",
		},
		{
			name:        "重试后仍失败则透传",
			first:       `{"query":{"source_code":"test","dimensions":["no_such_dim"],"measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`,
			second:      `{"query":{"source_code":"test","dimensions":["still_bad"],"measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`,
			wantCalls:   2,
			wantErrPart: "BI 维度不存在",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				attempt := calls.Add(1)
				content := test.first
				if attempt >= 2 {
					content = test.second
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}, "finish_reason": "stop"}},
				}); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			modelStore := model.NewRegistry()
			modelStore.Replace([]model.ProviderModel{{ProviderID: 1, Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOpenAICompatible, ModelName: "model-a", APIKey: "test", BaseURL: server.URL, MaxRetries: 0}}})
			registry := bi.NewRegistry()
			if err := registry.Register(biQueryRecordTestSource{}); err != nil {
				t.Fatal(err)
			}
			ctx := biCardTestContext(1, 10, 42)
			store := newBiQueryRecordTestStore(t)
			baseCase := &biz.BaseCase{}
			sourceCase := NewBiSourceCase(baseCase, store, data.NewBiSourceRepository(store), registry, nil, data.NewBiCardRepository(store), data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), nil)
			c := NewBiQueryCase(baseCase, sourceCase, modelStore, data.NewBiQueryRepository(store))
			_, err := c.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "统计用户数量", ProviderId: 1, ModelName: "model-a"})
			if got := calls.Load(); got != test.wantCalls {
				t.Fatalf("模型调用次数 = %d，期望 %d", got, test.wantCalls)
			}
			if test.wantErrPart == "" {
				if err != nil {
					t.Fatalf("修正重试后仍失败: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErrPart) {
				t.Fatalf("错误未透传: %v", err)
			}
		})
	}
}

// TestAskOutputNormalize 验证空串编码被丢弃、空白编码被修剪。
func TestAskOutputNormalize(t *testing.T) {
	var output dto.AskOutput
	if err := json.Unmarshal([]byte(`{"query":{"source_code":" test ","dimensions":[" ","","status"],"measures":[{"code":" count "},{"code":""}],"filters":[{"field":"","operator":"eq"},{"field":" status ","operator":"eq","values":["1"]}],"orders":[{"field":"  ","direction":"asc"},{"field":"status","direction":"asc"}],"time_range":{"field":" created_at ","start":"2026-01-01","end":"2026-02-01"}},"chart_type":"bar","title":"t"}`), &output); err != nil {
		t.Fatal(err)
	}
	output.Normalize()
	if output.Query.SourceCode != "test" || len(output.Query.Dimensions) != 1 || output.Query.Dimensions[0] != "status" {
		t.Fatalf("维度未归一化: %+v", output.Query)
	}
	if len(output.Query.Measures) != 1 || output.Query.Measures[0].Code != "count" {
		t.Fatalf("指标未归一化: %+v", output.Query.Measures)
	}
	if len(output.Query.Filters) != 1 || output.Query.Filters[0].Field != "status" {
		t.Fatalf("过滤未归一化: %+v", output.Query.Filters)
	}
	if len(output.Query.Orders) != 1 || output.Query.Orders[0].Field != "status" {
		t.Fatalf("排序未归一化: %+v", output.Query.Orders)
	}
	if output.Query.TimeRange.Field != "created_at" {
		t.Fatalf("时间范围字段未归一化: %+v", output.Query.TimeRange)
	}
}

// TestQueryScopeForAuthDefaultTenantAllowsAllData 验证默认租户的全项目授权会启用跨租户查询范围。
func TestQueryScopeForAuthDefaultTenantAllowsAllData(t *testing.T) {
	defaultAuth := &authdata.UserTokenPayload{TenantId: 1, TenantCode: gorm.DefaultTenantCode, UserId: 10, TenantProjects: []authdata.TenantProjectScope{{TenantId: 1, ProjectId: []int64{0}}}}
	scope, err := queryScopeForAuth(defaultAuth)
	if err != nil {
		t.Fatal(err)
	}
	if !scope.AllTenants || scope.ProjectCount() != 0 {
		t.Fatalf("默认租户未启用全量查询范围: %+v", scope)
	}
	ordinaryAuth := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "tenant", UserId: 20, TenantProjects: []authdata.TenantProjectScope{{TenantId: 2, ProjectId: []int64{0}}}}
	scope, err = queryScopeForAuth(ordinaryAuth)
	if err != nil {
		t.Fatal(err)
	}
	if scope.AllTenants || scope.ProjectCount() != 0 {
		t.Fatalf("普通租户不应启用跨租户查询范围: %+v", scope)
	}
}

// TestConfiguredSQLPreservesDatabaseOrder 防止返回前再次按数值排序破坏数据库字符串排序和 Top-N 顺序。
func TestConfiguredSQLPreservesDatabaseOrder(t *testing.T) {
	cards, _ := newBiWorkflowTestCases(t)
	db := cards.GormClients[gorm.DefaultClientName].DB
	err := db.AutoMigrate(&modelTestOrder{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&[]modelTestOrder{{ID: 1, TenantID: 1, Shop: "2"}, {ID: 2, TenantID: 1, Shop: "10"}, {ID: 3, TenantID: 1, Shop: "9"}}).Error; err != nil {
		t.Fatal(err)
	}
	model := dto.ConfiguredSourceSchema{BaseTable: "orders", ModelRevision: 1, Tables: []dto.ConfiguredSourceTable{{Key: "orders", Name: "model_test_orders", TenantColumn: "tenant_id", Fields: map[string]bi.FieldType{"shop": bi.FieldTypeString}}}, Dimensions: []dto.ConfiguredSourceDimension{{Code: "shop", Name: "门店", Type: bi.FieldTypeString, Table: "orders", Column: "shop"}}, Measures: []dto.ConfiguredSourceMeasure{{Code: "count", Name: "笔数", Type: bi.FieldTypeNumber, Expression: "COUNT(*)", Revision: 1}}}
	var payload []byte
	payload, err = json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	identity := &authdata.UserTokenPayload{TenantId: 1, TenantCode: gorm.DefaultTenantCode, UserId: 10, DataScope: gorm.DataScopeAll, TenantProjects: []authdata.TenantProjectScope{{TenantId: 1, ProjectId: []int64{0}}}}
	ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	if err = cards.biQueryCase.biSourceCase.sourceRepo.Create(ctx, &models.BiSource{TenantID: 1, Code: "ordered", Name: "排序", SourceName: gorm.DefaultClientName, Status: 1, Version: 1, MaxRows: 100, SchemaJSON: string(payload)}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		direction string
		want      []string
	}{
		{direction: "asc", want: []string{"10", "2"}},
		{direction: "desc", want: []string{"9", "2"}},
	} {
		t.Run(test.direction, func(t *testing.T) {
			var result bi.QueryResult
			result, err = cards.biQueryCase.execute(ctx, bi.Scope{TenantID: 1, UserID: 10}, bi.QuerySpec{SourceCode: "ordered", Dimensions: []string{"shop"}, Measures: []bi.MeasureSpec{{Code: "count"}}, Orders: []bi.OrderSpec{{Field: "shop", Direction: test.direction}}, Limit: 2}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Rows) != 2 || !result.Truncated {
				t.Fatal("Top-N 未正确裁剪或缺少截断标记")
			}
			for index, expected := range test.want {
				if result.Rows[index][0] != expected {
					t.Errorf("第%d行=%s，数据库字符串排序应为%s", index+1, result.Rows[index][0], expected)
				}
			}
		})
	}
}

// TestResolveRelativeTime 验证问数时间范围相对表达式的折叠与报错边界。
func TestResolveRelativeTime(t *testing.T) {
	now := time.Date(2026, 11, 13, 15, 30, 0, 0, time.Local)
	cases := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "裸now折叠为当前时间", value: "now", want: "2026-11-13 15:30:00"},
		{name: "按天回退", value: "now-30d", want: "2026-10-14 15:30:00"},
		{name: "按小时回退", value: "now-24h", want: "2026-11-12 15:30:00"},
		{name: "按周回退", value: "now-2w", want: "2026-10-30 15:30:00"},
		{name: "按月回退", value: "now-1m", want: "2026-10-13 15:30:00"},
		{name: "大小写与空格容忍", value: " NOW-3D ", want: "2026-11-10 15:30:00"},
		{name: "绝对时间交给日历解析", value: "2026-01-01 00:00:00"},
		{name: "非法单位报错", value: "now-3x", wantErr: true},
		{name: "缺少数值报错", value: "now-d", wantErr: true},
		{name: "正向偏移报错", value: "now+3d", wantErr: true},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			instant, relative, err := resolveRelativeTime(item.value, now)
			if item.wantErr {
				if err == nil {
					t.Fatalf("期望报错，实际返回 %v", instant)
				}
				return
			}
			if err != nil {
				t.Fatalf("期望成功，实际报错: %v", err)
			}
			if relative != (item.want != "") || relative && instant.Format(time.DateTime) != item.want {
				t.Fatalf("期望 %q，实际 %v，相对时间 %v", item.want, instant, relative)
			}
		})
	}
}

// TestBindYearToDate 跨年刷新时按报表时区重新计算同一份保存计划的时间边界。
func TestBindYearToDate(t *testing.T) {
	execution := &dto.CardExecution{ReportTimezone: "Asia/Shanghai", Parameters: []dto.ExecutionParameter{
		{Position: 1, Kind: "time_start"}, {Position: 2, Kind: "time_end"},
	}}
	spec := bi.QuerySpec{TimeRange: &bi.TimeRangeSpec{Field: "created", Start: "start_of_year", End: "now", EndExclusive: true}}
	for _, item := range []struct {
		now  time.Time
		want []any
	}{
		{time.Date(2026, time.December, 31, 15, 59, 59, 0, time.UTC), []any{"2026-01-01 00:00:00", "2026-12-31 23:59:59"}},
		{time.Date(2026, time.December, 31, 16, 0, 1, 0, time.UTC), []any{"2027-01-01 00:00:00", "2027-01-01 00:00:01"}},
	} {
		got, err := bindExecutionParameters(execution, spec, bi.Scope{}, 0, item.now)
		if err != nil || !slices.Equal(got, item.want) {
			t.Fatalf("时间 %s 得到 %v, %v，预期 %v", item.now, got, err, item.want)
		}
	}
}

// TestBindRelativeRangeAcrossDaylightSaving 验证回拨后的两个 01:30 能作为不同的实际时间边界。
func TestBindRelativeRangeAcrossDaylightSaving(t *testing.T) {
	now := time.Date(2026, time.November, 1, 6, 30, 0, 123456000, time.UTC)
	execution := &dto.CardExecution{Driver: "postgres", ReportTimezone: "America/New_York", TimeRangeInstant: true, Parameters: []dto.ExecutionParameter{
		{Position: 1, Kind: "time_start"}, {Position: 2, Kind: "time_end"},
	}}
	spec := bi.QuerySpec{TimeRange: &bi.TimeRangeSpec{Field: "created", Start: "now-1h", End: "now", EndExclusive: true}}
	got, err := bindExecutionParameters(execution, spec, bi.Scope{}, 0, now)
	want := []any{"2026-11-01 05:30:00.123456+00:00", "2026-11-01 06:30:00.123456+00:00"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("回拨区间应保留两个实际时刻，得到 %v, %v", got, err)
	}
	spec.TimeRange.Start, spec.TimeRange.End = "2026-11-01T01:30:00.123456-04:00", "2026-11-01T01:30:00.123456-05:00"
	got, err = bindExecutionParameters(execution, spec, bi.Scope{}, 0, now)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("带偏移的固定区间得到 %v, %v，预期 %v", got, err, want)
	}
}

// TestRequireRequestedGrouping 验证月度拆分与订阅周期描述不会混淆。
func TestRequireRequestedGrouping(t *testing.T) {
	for _, question := range []string{
		"开通了每月续费的用户总数是多少",
		"按月付费的用户共有多少人",
		"有多少用户启用了按月查看账单的功能",
		"How many users have a monthly subscription?",
		"How many users pay by month?",
	} {
		if err := requireRequestedGrouping(question, bi.QuerySpec{}); err != nil {
			t.Errorf("总数问法 %q 被拒绝：%v", question, err)
		}
	}
	for _, question := range []string{"按月统计新增用户数", "每月分别新增了多少用户", "今年每个月新增多少用户", "Show a monthly breakdown of sales"} {
		if err := requireRequestedGrouping(question, bi.QuerySpec{}); err == nil {
			t.Errorf("明确的月度拆分 %q 没有要求月度分组", question)
		}
		spec := bi.QuerySpec{GroupingOptions: []bi.GroupingOption{{Field: "created", TimeGrain: "month"}}}
		if err := requireRequestedGrouping(question, spec); err != nil {
			t.Errorf("月度查询 %q 被拒绝：%v", question, err)
		}
	}
}

// TestBindUnixMillis 验证毫秒时间轴按报表时区解析绝对和滚动边界。
func TestBindUnixMillis(t *testing.T) {
	execution := &dto.CardExecution{Driver: "doris", ReportTimezone: "Asia/Shanghai", TimeRangeInstant: true, TimeRangeUnixMillis: true,
		Parameters: []dto.ExecutionParameter{{Position: 1, Kind: "time_enabled"}, {Position: 2, Kind: "time_start"}, {Position: 3, Kind: "time_end"}}}
	now := time.Date(2026, 12, 8, 16, 0, 0, 123456000, time.UTC)
	start := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC)
	for _, item := range []struct {
		name      string
		timeRange *bi.TimeRangeSpec
		days      int32
		want      []any
	}{
		{"固定日期", &bi.TimeRangeSpec{Field: "acc_time", Start: "2026-12-01", End: "2026-12-09", EndExclusive: true}, 0, []any{1, start.UnixMilli(), end.UnixMilli()}},
		{"滚动时间", &bi.TimeRangeSpec{Field: "acc_time", Start: "now-1h", End: "now", EndExclusive: true}, 0, []any{1, now.Add(-time.Hour).UnixMilli() + 1, now.UnixMilli() + 1}},
		{"近7日", &bi.TimeRangeSpec{Field: "acc_time", EndExclusive: true}, 7, []any{1, end.AddDate(0, 0, -6).UnixMilli(), end.AddDate(0, 0, 1).UnixMilli()}},
		{"不筛选", nil, 0, []any{0, nil, nil}},
	} {
		t.Run(item.name, func(t *testing.T) {
			got, err := bindExecutionParameters(execution, bi.QuerySpec{TimeRange: item.timeRange}, bi.Scope{}, item.days, now)
			if err != nil || !slices.Equal(got, item.want) {
				t.Fatalf("毫秒时间参数得到 %v, %v，预期 %v", got, err, item.want)
			}
		})
	}
}

// TestBiGroupingWorkflow 用真实数据库核对保存模型、问数、调整、历史、建卡、刷新与发布。
func TestBiGroupingWorkflow(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := os.Getenv("BI_GROUPING_TEST_" + strings.ToUpper(dialect) + "_DSN")
			if dsn == "" {
				t.Skip("设置 BI_GROUPING_TEST_MYSQL_DSN 或 BI_GROUPING_TEST_POSTGRES_DSN 指向空的测试库")
			}
			if driver.Opens[dialect] == nil {
				if dialect == "mysql" {
					driver.Opens[dialect] = mysql.Open
				} else {
					driver.Opens[dialect] = postgres.Open
				}
				t.Cleanup(func() { delete(driver.Opens, dialect) })
			}
			client, cleanup, err := gorm.NewGormClient(&configv1.Data_Database{Driver: dialect, Source: dsn}, gorm.WithName("grouping_test"))
			if err != nil {
				t.Fatal("无法打开 BI 测试库")
			}
			t.Cleanup(cleanup)
			var db *sql.DB
			db, err = client.DB.DB()
			if err != nil {
				t.Fatal(err)
			}
			// 强制使用同一连接，执行后核对宿主连接没有残留报表时区。
			db.SetMaxOpenConns(1)
			var schema, originalZone string
			schema, originalZone = seedBiGroupingTestData(t, db, dialect)
			cards, dashboards := newBiWorkflowTestCases(t)
			cards.GormClients["grouping_test"] = client
			queries := cards.biQueryCase
			sources := queries.biSourceCase
			sources.authorizer = modelTestAuthorizer{}
			identity := &authdata.UserTokenPayload{TenantId: 1, TenantCode: gorm.DefaultTenantCode, UserId: 10, DataScope: gorm.DataScopeAll, TenantProjects: []authdata.TenantProjectScope{{TenantId: 1, ProjectId: []int64{0}}}}
			ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
			source := &models.BiSource{TenantID: 1, Code: "grouping_test", Name: "测试用户", SourceName: "grouping_test", Driver: dialect, SchemaName: schema, Status: 1, Version: 1, MaxRows: 100, SchemaJSON: "{}"}
			if err = sources.sourceRepo.Create(ctx, source); err != nil {
				t.Fatal(err)
			}
			users, departments := sourceTableKey(schema, "bi_test_users"), sourceTableKey(schema, "bi_test_departments")
			var saved *adminv1.BiSource
			saved, err = sources.SaveBiSourceModel(ctx, &adminv1.SaveBiSourceModelRequest{Id: source.ID, ExpectedSourceVersion: 1, Model: &adminv1.BiSourceModel{
				BaseTable: users, ReportTimezone: "Asia/Shanghai",
				Tables:    []*adminv1.BiSourceModelTable{{Key: users, TenantColumn: "tenant_id"}, {Key: departments, TenantColumn: "tenant_id"}},
				Relations: []*adminv1.BiSourceRelation{{LeftTable: users, LeftColumn: "dept_id", RightTable: departments, RightColumn: "id", JoinType: "left"}},
				Dimensions: []*adminv1.BiSourceDimension{
					{Code: "created", Name: "创建时间", Type: "date", Filterable: true, Table: users, Column: "created_at"},
					{Code: "dept", Name: "部门", Type: "string", Filterable: true, Table: departments, Column: "name", Hierarchy: &adminv1.BiSourceHierarchy{ParentColumn: "parent_id", RootId: "0"}},
				},
				Measures: []*adminv1.BiSourceMeasure{{Code: "users", Name: "新增用户数", Type: "number", Expression: "COUNT(id)"}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var body json.RawMessage
				decodeErr := json.NewDecoder(req.Body).Decode(&body)
				if decodeErr != nil || !strings.Contains(string(body), "timeGrains") || !strings.Contains(string(body), "hierarchyLevels") {
					t.Error("问数未收到日期粒度和部门层级目录", decodeErr)
				}
				w.Header().Set("Content-Type", "application/json")
				const answer = `{"query":{"source_code":"grouping_test","dimensions":["created","dept"],"grouping_options":[{"field":"created","time_grain":"month"},{"field":"dept","hierarchy_level":2}],"measures":[{"code":"users"}],"time_range":{"field":"created","start":"2026-01-01","end":"2026-04-01","end_exclusive":true},"orders":[{"field":"created","direction":"asc"},{"field":"dept","direction":"asc"}]},"chart_type":"line","title":"各二级部门每月新增用户数"}`
				encodeErr := json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": answer}, "finish_reason": "stop"}}})
				if encodeErr != nil {
					t.Error(encodeErr)
				}
			}))
			t.Cleanup(server.Close)
			queries.modelStore = model.NewRegistry()
			queries.modelStore.Replace([]model.ProviderModel{{ProviderID: 1, Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOpenAICompatible, ModelName: "test", APIKey: "test", BaseURL: server.URL}}})
			var asked *adminv1.AskBiQueryResponse
			asked, err = queries.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "2026年一季度各二级部门每月新增多少用户", ProviderId: 1, ModelName: "test"})
			if err != nil {
				t.Fatal(err)
			}
			assertBiGroupingRows(t, asked.Result, map[string]string{
				"2026-01-01|研发 / 平台 (#12)": "2", "2026-01-01|研发 / 平台 (#14)": "1", "2026-01-01|研发 / 平台 (#17)": "1",
				"2026-01-01|研发 / 直属 (#11)": "1", "2026-01-01|未归类": "2", "2026-02-01|研发 / 平台 (#14)": "1", "2026-02-01|未归类": "1",
			})
			refine := &adminv1.RefineBiQueryRequest{
				QueryRecordId: asked.Result.QueryRecordId, Dimensions: asked.Query.Dimensions,
				TimeRange:       &adminv1.BiTimeRangeSpec{Field: "created", Start: "2026-02-01", End: "2026-03-01", EndExclusive: true},
				GroupingOptions: []*adminv1.BiGroupingOption{{Field: "created", TimeGrain: "month"}, {Field: "dept", HierarchyLevel: 1}},
			}
			identity.UserId = 11
			if _, err = queries.RefineBiQuery(engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims()), refine); err == nil {
				t.Fatal("其他账号可以调整本人历史查询")
			}
			var refined *adminv1.AskBiQueryResponse
			refined, err = queries.RefineBiQuery(ctx, refine)
			if err != nil {
				t.Fatal(err)
			}
			if asked.Result.QueryRecordId == refined.Result.QueryRecordId {
				t.Fatal("调整覆盖了原始问数记录")
			}
			want := map[string]string{"2026-02-01|研发 (#11)": "1", "2026-02-01|未归类": "1"}
			assertBiGroupingRows(t, refined.Result, want)
			records := NewBiQueryRecordCase(cards.BaseCase, queries.biQueryRepo, cards.cardRepo, data.NewBaseUserRepository(sources.tx.(*data.Data)))
			var history *adminv1.BiQueryRecord
			history, err = records.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: refined.Result.QueryRecordId})
			if err != nil || !biQuerySpecMatches(history.GetQueryJson(), fromProtoQuerySpec(refined.Query)) {
				t.Fatal("历史未保存调整后的查询计划", err)
			}
			assertBiGroupingRows(t, history.GetResult(), want)
			var card *adminv1.BiCard
			card, err = cards.SaveBiCard(ctx, &adminv1.SaveBiCardRequest{ExpectedSourceVersion: saved.Version, Card: &adminv1.BiCardForm{Name: "一级部门每月新增", Query: refined.Query, QueryRecordId: history.GetId(), ChartType: "line"}})
			if err != nil {
				t.Fatal(err)
			}
			var result *adminv1.BiQueryResult
			result, err = cards.GetBiCardData(ctx, &adminv1.GetBiCardDataRequest{Id: card.Id})
			if err != nil {
				t.Fatal(err)
			}
			assertBiGroupingRows(t, result, want)
			var dashboard *adminv1.BiDashboard
			layout := fmt.Sprintf(`{"schemaVersion":4,"name":"测试仪表盘","cards":[{"id":"monthly","card_id":%d,"x":0,"y":0,"w":6,"h":4}]}`, card.Id)
			dashboard, err = dashboards.SaveBiDashboard(ctx, &adminv1.SaveBiDashboardRequest{Dashboard: &adminv1.BiDashboard{Code: "grouping_test", Name: "测试仪表盘", SchemaJson: layout}})
			if err != nil {
				t.Fatal(err)
			}
			dashboard, err = dashboards.PublishBiDashboard(ctx, &adminv1.PublishBiDashboardRequest{Id: dashboard.Id, Version: dashboard.DraftVersion})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO bi_test_users VALUES (13,1,13,'2026-02-20 10:00:00')"); err != nil { //nolint:forbidigo // 固定测试数据。
				t.Fatal(err)
			}
			var published *adminv1.BiDashboardDataResponse
			published, err = dashboards.GetBiDashboardData(ctx, &adminv1.GetBiDashboardDataRequest{Id: dashboard.Id})
			if err != nil || len(published.GetCards()) != 1 {
				t.Fatal("仪表盘没有读出已发布的卡片", err)
			}
			want["2026-02-01|研发 (#11)"] = "2"
			assertBiGroupingRows(t, published.Cards[0].Result, want)
			t.Run("回拨边界", func(t *testing.T) {
				assertBiTimestampFallback(t, ctx, db, dialect, schema)
			})
			if zone := readBiGroupingTestZone(t, db, dialect); zone != originalZone {
				t.Fatalf("宿主连接时区从 %q 变为 %q", originalZone, zone)
			}
		})
	}
}

// seedBiGroupingTestData 用 UTC 构造月界、小数秒、同名部门、直属、孤儿和跨租户样本。
func seedBiGroupingTestData(t *testing.T, db *sql.DB, driver string) (string, string) {
	t.Helper()
	ctx := t.Context()
	schemaSQL, setZone, timeType := "SELECT DATABASE()", "SET SESSION time_zone = '+00:00'", "TIMESTAMP(6)"
	if driver == "postgres" {
		schemaSQL, setZone, timeType = "SELECT current_schema()", "SET TIME ZONE 'UTC'", "TIMESTAMPTZ(6)"
	}
	var schema string
	err := db.QueryRowContext(ctx, schemaSQL).Scan(&schema) //nolint:forbidigo // 仅查询测试数据库的 schema。
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		setZone,
		"CREATE TABLE bi_test_departments (id BIGINT PRIMARY KEY, tenant_id BIGINT NOT NULL, parent_id BIGINT, name VARCHAR(60) NOT NULL)",
		"CREATE TABLE bi_test_users (id BIGINT PRIMARY KEY, tenant_id BIGINT NOT NULL, dept_id BIGINT, created_at " + timeType + " NOT NULL)",
		"INSERT INTO bi_test_departments VALUES (11,1,0,'研发'),(12,1,11,'平台'),(13,1,12,'客户端'),(14,1,11,'平台'),(15,1,90,'孤儿'),(16,1,0,'研发'),(17,1,16,'平台'),(21,2,0,'其他租户'),(22,2,21,'其他租户二级')",
		`INSERT INTO bi_test_users VALUES (1,1,13,'2025-12-31 16:00:00'),(2,1,13,'2026-01-31 15:59:59.999999'),(3,1,14,'2026-01-31 16:00:00'),
		(4,1,11,'2026-01-10 00:00:00'),(5,1,15,'2026-01-10 00:00:00'),(6,1,NULL,'2026-01-10 00:00:00'),(7,1,22,'2026-02-10 00:00:00'),
		(8,2,22,'2026-01-10 00:00:00'),(9,1,13,'2025-12-31 15:59:59.999999'),(10,1,13,'2026-03-31 16:00:00'),(11,1,14,'2026-01-10 00:00:00'),(12,1,17,'2026-01-10 00:00:00'),
		(14,1,13,'2026-11-01 05:30:00.123456'),(15,1,13,'2026-11-01 06:30:00.123456'),(16,1,13,'2026-11-01 05:30:00.123455')`,
	} {
		if _, err = db.ExecContext(ctx, statement); err != nil { //nolint:forbidigo // 固定测试建表与数据。
			t.Fatal(err)
		}
		if table, ok := strings.CutPrefix(statement, "CREATE TABLE "); ok {
			table, _, _ = strings.Cut(table, " ")
			t.Cleanup(func() {
				if _, cleanupErr := db.ExecContext(context.WithoutCancel(ctx), "DROP TABLE "+table); cleanupErr != nil { //nolint:forbidigo // 只清理本次成功创建的测试表。
					t.Error(cleanupErr)
				}
			})
		}
	}
	return schema, readBiGroupingTestZone(t, db, driver)
}

// assertBiTimestampFallback 核对两个同名时刻分别落在相邻的实时区间内。
func assertBiTimestampFallback(t *testing.T, ctx context.Context, db *sql.DB, driver, schema string) {
	t.Helper()
	const table = "bi_test_users"
	physicalType := "timestamp"
	if driver == "postgres" {
		physicalType = "timestamp with time zone"
	}
	model := dto.ConfiguredSourceSchema{BaseTable: table, ReportTimezone: "America/New_York",
		Tables:     []dto.ConfiguredSourceTable{{Key: table, SchemaName: schema, Name: table, Fields: map[string]bi.FieldType{"id": bi.FieldTypeNumber}}},
		Dimensions: []dto.ConfiguredSourceDimension{{Code: "created", Table: table, Column: "created_at", Type: bi.FieldTypeDate, Filterable: true, DatabaseType: physicalType}},
		Measures:   []dto.ConfiguredSourceMeasure{{Code: "ids", Type: bi.FieldTypeNumber, Expression: "SUM(id)", Revision: 1}},
	}
	spec := bi.QuerySpec{SourceCode: "grouping_test", Dimensions: []string{"created"}, Measures: []bi.MeasureSpec{{Code: "ids"}},
		GroupingOptions: []bi.GroupingOption{{Field: "created", TimeGrain: "day"}},
		TimeRange:       &bi.TimeRangeSpec{Field: "created", Start: "now-1h", End: "now", EndExclusive: true},
	}
	execution, err := query.Compile(driver, 100, model, spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		hour int
		id   string
	}{{6, "14"}, {7, "15"}} {
		now := time.Date(2026, time.November, 1, item.hour, 30, 0, 123456000, time.UTC)
		var args []any
		args, err = bindExecutionParameters(execution, spec, bi.Scope{}, 0, now)
		if err != nil {
			t.Fatal(err)
		}
		var result bi.QueryResult
		result, err = executeConfiguredDefinition(ctx, &configuredDatabase{db: db, driver: driver}, execution, args, execution.Limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Rows) != 1 || !slices.Equal(result.Rows[0], []string{"2026-11-01", item.id}) {
			t.Fatalf("截止 %s 应只命中记录 %s，得到 %+v", now, item.id, result.Rows)
		}
	}
}

// readBiGroupingTestZone 读取测试连接的会话时区。
func readBiGroupingTestZone(t *testing.T, db *sql.DB, driver string) string {
	t.Helper()
	statement := "SELECT @@session.time_zone"
	if driver == "postgres" {
		statement = "SHOW TimeZone"
	}
	var zone string
	err := db.QueryRowContext(t.Context(), statement).Scan(&zone) //nolint:forbidigo // 只读固定的测试会话属性。
	if err != nil {
		t.Fatal(err)
	}
	return zone
}

// assertBiGroupingRows 校验每一个分组的键和指标，并拒绝重复或截断。
func assertBiGroupingRows(t *testing.T, result *adminv1.BiQueryResult, want map[string]string) {
	t.Helper()
	got := make(map[string]string, len(result.GetRows()))
	for _, row := range result.GetRows() {
		if len(row.Values) != 3 {
			t.Fatalf("结果不是月份、部门和新增用户数: %v", row)
		}
		got[row.Values[0]+"|"+row.Values[1]] = row.Values[2]
	}
	if result.GetTruncated() || len(got) != len(result.GetRows()) || !maps.Equal(got, want) {
		t.Fatalf("分组对账失败：得到 %v，期望 %v", got, want)
	}
}
