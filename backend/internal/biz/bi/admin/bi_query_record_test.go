package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/bi/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/query"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/biz"
	modelconfig "github.com/liujitcn/kratos-kit/ai/model"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	databaseGorm "github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/database/gorm/driver"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// TestAskBiQueryPersistsRecords 验证新版问数的成功和失败均能从记录页接口读取。
func TestAskBiQueryPersistsRecords(t *testing.T) {
	plan := `{"query":{"source_code":"test","measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`
	tests := []struct {
		name        string
		question    string
		modelStatus int
		output      string
		queryErr    error
		cancelQuery bool
		wantError   string
		wantChart   string
	}{
		{name: "成功", modelStatus: http.StatusOK, output: plan, wantChart: "metric"},
		{name: "条件统计不要求分组", question: "按照以下条件统计用户总数：状态为启用", modelStatus: http.StatusOK, output: plan, wantChart: "metric"},
		{name: "部门过滤不要求分组", question: "按部门为研发筛选后统计用户总数", modelStatus: http.StatusOK, output: plan, wantChart: "metric"},
		{name: "部门分组不能退化为总数", question: "按部门统计用户数量", modelStatus: http.StatusOK, output: plan, wantError: "问题要求分组统计，但查询计划未选择分组维度"},
		{name: "显式分组不能遗漏", question: "按地区分组统计用户数量", modelStatus: http.StatusOK, output: plan, wantError: "问题要求分组统计，但查询计划未选择分组维度"},
		{name: "英文分组不能遗漏", question: "Count users grouped by department", modelStatus: http.StatusOK, output: plan, wantError: "问题要求分组统计，但查询计划未选择分组维度"},
		{name: "指标网格建议", modelStatus: http.StatusOK, output: strings.Replace(plan, `"metric"`, `"metric_grid"`, 1), wantChart: "metric_grid"},
		{name: "图型建议不匹配", modelStatus: http.StatusOK, output: strings.Replace(plan, `"metric"`, `"pie"`, 1), wantChart: "metric"},
		{name: "未启用模型", wantError: "AI供应商或模型选择无效"},
		{name: "模型调用失败", modelStatus: http.StatusBadRequest, wantError: "BI 问数生成失败"},
		{name: "模型拒绝回答", modelStatus: http.StatusOK, output: `{"error":"问题超出数据范围"}`, wantError: "问题超出数据范围"},
		{name: "未生成查询计划", modelStatus: http.StatusOK, output: `{}`, wantError: "BI 问数未生成完整查询计划，请检查数据源是否配置了所需指标和维度"},
		{name: "查询计划为空", modelStatus: http.StatusOK, output: `{"query":null}`, wantError: "BI 问数未生成完整查询计划，请检查数据源是否配置了所需指标和维度"},
		{name: "未选择指标", modelStatus: http.StatusOK, output: `{"query":{"source_code":"test","measures":[]}}`, wantError: "BI 问数未生成完整查询计划，请检查数据源是否配置了所需指标和维度"},
		{name: "未选择数据源", modelStatus: http.StatusOK, output: `{"query":{"measures":[{"code":"count"}]}}`, wantError: "BI 问数未生成完整查询计划，请检查数据源是否配置了所需指标和维度"},
		{name: "分组维度确实超限", modelStatus: http.StatusOK, output: `{"query":{"source_code":"test","dimensions":["a","b","c"],"measures":[{"code":"count"}]}}`, wantError: "BI 查询维度、指标或过滤条件超出限制"},
		{name: "查询执行失败", modelStatus: http.StatusOK, output: plan, queryErr: errors.New("数据源连接失败"), wantError: "执行 BI 查询失败"},
		{name: "查询取消", modelStatus: http.StatusOK, output: plan, queryErr: context.Canceled, cancelQuery: true, wantError: "执行 BI 查询失败"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := newBiQueryRecordTestStore(t)
			ctx := biCardTestContext(1, 10, 42)
			askCtx, cancel := context.WithCancel(ctx)
			t.Cleanup(cancel)
			registry := bi.NewRegistry()
			source := biQueryRecordTestSource{queryErr: test.queryErr}
			if test.cancelQuery {
				source.cancel = cancel
			}
			err := registry.Register(source)
			if err != nil {
				t.Fatal(err)
			}
			modelStore := model.NewRegistry()
			if test.modelStatus != 0 {
				securityRuntimeConfig := securityconfig.Current()
				securityRuntimeConfig.AIAllowedCIDRs = []string{"127.0.0.1/32"}
				securityconfig.Set(securityRuntimeConfig)
				t.Cleanup(func() { securityconfig.Set(securityconfig.Default()) })
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(test.modelStatus)
					if encodeErr := json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": test.output}, "finish_reason": "stop"}},
					}); encodeErr != nil {
						t.Error(encodeErr)
					}
				}))
				t.Cleanup(server.Close)
				modelStore.Replace([]model.ProviderModel{{Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOpenAICompatible, ModelName: "test", APIKey: "test", BaseURL: server.URL, MaxRetries: 0}}})
			}
			baseCase := &biz.BaseCase{}
			sourceCase := NewBiSourceCase(baseCase, store, data.NewBiSourceRepository(store), registry, nil, data.NewBiCardRepository(store), data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), nil)
			queryRepo := data.NewBiQueryRepository(store)
			c := NewBiQueryCase(baseCase, sourceCase, modelStore, queryRepo)
			question := test.question
			if question == "" {
				question = "统计用户数量"
			}
			var answer *adminv1.AskBiQueryResponse
			answer, err = c.AskBiQuery(askCtx, &adminv1.AskBiQueryRequest{Question: question})
			if test.wantError == "" && err != nil || test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("问数结果错误: %v, wantError=%q", err, test.wantError)
			}
			if test.wantError == "" && answer.ChartType != test.wantChart {
				t.Fatalf("未按结果结构修正图型建议: got=%q want=%q", answer.ChartType, test.wantChart)
			}
			recordCase := NewBiQueryRecordCase(baseCase, queryRepo, data.NewBiCardRepository(store), data.NewBaseUserRepository(store))
			var page *adminv1.PageBiQueryResponse
			page, err = recordCase.PageBiQuery(ctx, &adminv1.PageBiQueryRequest{PageNum: 1, PageSize: 10})
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != 1 || len(page.Queries) != 1 {
				t.Fatalf("问数完成后记录页仍为空: %v", page)
			}
			var record *adminv1.BiQueryRecord
			record, err = recordCase.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: page.Queries[0].Id})
			if err != nil {
				t.Fatal(err)
			}
			if record.Question != question || record.TenantId != 1 || record.UserId != 10 || record.ProjectId != 42 {
				t.Fatalf("问数内容或认证身份未正确保存: %v", record)
			}
			if test.wantError != "" {
				if record.Status != adminv1.BiQueryStatus_BI_QUERY_STATUS_FAILED || !strings.Contains(record.ErrorMsg, test.wantError) {
					t.Fatalf("失败原因未保存: %v", record)
				}
				return
			}
			if record.Status != adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS || record.RowCount != 1 || len(record.GetResult().GetColumns()) != 1 || record.GetResult().Columns[0].Name != "用户数量" || len(record.GetResult().GetRows()) != 1 || record.Result.Rows[0].Values[0] != "3" || record.Result.QueryRecordId != record.Id {
				t.Fatalf("成功结果快照未保存: %v", record)
			}
			if record.SourceCode != "test" || record.QueryJson == "" || len(record.QueryHash) != 64 {
				t.Fatalf("查询计划或数据源未保存: %v", record)
			}
			if record.ChartType != test.wantChart {
				t.Fatalf("问数图表类型未保存: got=%q want=%q", record.ChartType, test.wantChart)
			}
		})
	}
}

// TestRetryBiQueryUpdatesRecord 验证重试会更新原失败记录而不是新增记录。
func TestRetryBiQueryUpdatesRecord(t *testing.T) {
	store := newBiQueryRecordTestStore(t)
	ctx := biCardTestContext(1, 10, 42)
	registry := bi.NewRegistry()
	err := registry.Register(biQueryRecordTestSource{})
	if err != nil {
		t.Fatal(err)
	}
	securityRuntimeConfig := securityconfig.Current()
	securityRuntimeConfig.AIAllowedCIDRs = []string{"127.0.0.1/32"}
	securityconfig.Set(securityRuntimeConfig)
	t.Cleanup(func() { securityconfig.Set(securityconfig.Default()) })
	modelStatus := http.StatusBadRequest
	modelOutput := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(modelStatus)
		if encodeErr := json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": modelOutput}, "finish_reason": "stop"}},
		}); encodeErr != nil {
			t.Error(encodeErr)
		}
	}))
	t.Cleanup(server.Close)
	modelStore := model.NewRegistry()
	modelStore.Replace([]model.ProviderModel{{Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOpenAICompatible, ModelName: "test", APIKey: "test", BaseURL: server.URL, MaxRetries: 0}}})
	baseCase := &biz.BaseCase{}
	sourceCase := NewBiSourceCase(baseCase, store, data.NewBiSourceRepository(store), registry, nil, data.NewBiCardRepository(store), data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), nil)
	queryRepo := data.NewBiQueryRepository(store)
	queries := NewBiQueryCase(baseCase, sourceCase, modelStore, queryRepo)
	answer, err := queries.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "统计用户数量"})
	if err == nil || answer != nil {
		t.Fatalf("首次问数应失败: answer=%v err=%v", answer, err)
	}
	records := NewBiQueryRecordCase(baseCase, queryRepo, data.NewBiCardRepository(store), data.NewBaseUserRepository(store))
	page, err := records.PageBiQuery(ctx, &adminv1.PageBiQueryRequest{PageNum: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.Queries) != 1 {
		t.Fatalf("失败记录未保存: page=%v err=%v", page, err)
	}
	recordID := page.Queries[0].Id
	modelStatus = http.StatusOK
	modelOutput = `{"query":{"source_code":"test","measures":[{"code":"count"}]},"chart_type":"metric","title":"用户数量"}`
	answer, err = queries.RetryBiQuery(ctx, &adminv1.RetryBiQueryRequest{Id: recordID})
	if err != nil || answer == nil || answer.Result.GetQueryRecordId() != recordID {
		t.Fatalf("重试未更新原记录: answer=%v err=%v", answer, err)
	}
	page, err = records.PageBiQuery(ctx, &adminv1.PageBiQueryRequest{PageNum: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.Queries) != 1 || page.Queries[0].Id != recordID || page.Queries[0].Status != adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS {
		t.Fatalf("重试生成了新记录或状态未更新: page=%v err=%v", page, err)
	}
}

// TestBiExecutionsUseQueryRecords 验证预览和仪表盘执行共用查询表，并保留上下文、失败和截断信息。
func TestBiExecutionsUseQueryRecords(t *testing.T) {
	tests := []struct {
		name      string
		dashboard bool
		truncated bool
		queryErr  error
	}{
		{name: "预览"},
		{name: "仪表盘", dashboard: true},
		{name: "结果截断", truncated: true},
		{name: "执行失败", queryErr: errors.New("数据源连接失败")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := newBiQueryRecordTestStore(t)
			ctx := biCardTestContext(1, 10, 42)
			registry := bi.NewRegistry()
			err := registry.Register(biQueryRecordTestSource{queryErr: test.queryErr, truncated: test.truncated})
			if err != nil {
				t.Fatal(err)
			}
			baseCase := &biz.BaseCase{}
			queryRepo := data.NewBiQueryRepository(store)
			sourceCase := NewBiSourceCase(baseCase, store, data.NewBiSourceRepository(store), registry, nil, data.NewBiCardRepository(store), data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), nil)
			c := NewBiQueryCase(baseCase, sourceCase, nil, queryRepo)
			spec := &adminv1.BiQuerySpec{SourceCode: "test", Measures: []*adminv1.BiMeasureSpec{{Code: "count"}}}
			if test.dashboard {
				_, err = c.execute(ctx, bi.Scope{TenantID: 1, UserID: 10, ProjectID: 42}, fromProtoQuerySpec(spec), &dto.BiQueryRecordContext{DashboardID: 7, DashboardVersion: 2, WidgetID: "users"})
			} else {
				_, err = c.PreviewBiQuery(ctx, &adminv1.PreviewBiQueryRequest{Query: spec})
			}
			if (err != nil) != (test.queryErr != nil) {
				t.Fatalf("执行结果错误: %v", err)
			}
			recordCase := NewBiQueryRecordCase(baseCase, queryRepo, data.NewBiCardRepository(store), data.NewBaseUserRepository(store))
			var page *adminv1.PageBiQueryResponse
			page, err = recordCase.PageBiQuery(ctx, &adminv1.PageBiQueryRequest{PageNum: 1, PageSize: 10, SourceCode: "test"})
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != 0 {
				t.Fatalf("手动执行不应进入问数历史: %v", page)
			}
			var rows []*models.BiQuery
			rows, err = queryRepo.List(ctx)
			if err != nil || len(rows) != 1 {
				t.Fatalf("执行记录缺失: %v", err)
			}
			var record *adminv1.BiQueryRecord
			record, err = recordCase.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: rows[0].ID})
			if err != nil {
				t.Fatal(err)
			}
			if record.Question != "" || record.SourceCode != "test" || record.ProjectId != 42 || record.QueryJson == "" || len(record.QueryHash) != 64 {
				t.Fatalf("语义查询未完整保存: %v", record)
			}
			if test.dashboard && (record.DashboardId != 7 || record.DashboardVersion != 2 || record.WidgetId != "users") {
				t.Fatalf("仪表盘上下文未保存: %v", record)
			}
			if test.queryErr != nil {
				if record.Status != adminv1.BiQueryStatus_BI_QUERY_STATUS_FAILED || !strings.Contains(record.ErrorMsg, "数据源连接失败") {
					t.Fatalf("执行失败未保存: %v", record)
				}
			} else if record.Status != adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS || (record.Truncated == 1) != test.truncated || len(record.GetResult().GetRows()) != 1 {
				t.Fatalf("执行结果或截断标记未保存: %v", record)
			}
		})
	}
}

// TestBiQueryRecordsRespectScope 验证统一后的查询记录和结果快照不能跨租户、项目读取。
func TestBiQueryRecordsRespectScope(t *testing.T) {
	store := newBiQueryRecordTestStore(t)
	queryRepo := data.NewBiQueryRepository(store)
	for _, record := range []*models.BiQuery{
		{ID: 1, TenantID: 1, ProjectID: 42, UserID: 10, Question: "查询用户", SourceCode: "users"},
		{ID: 2, TenantID: 2, ProjectID: 42, UserID: 10, Question: "查询用户", SourceCode: "users"},
		{ID: 3, TenantID: 1, ProjectID: 43, UserID: 10, Question: "查询用户", SourceCode: "users"},
		{ID: 4, TenantID: 1, ProjectID: 42, UserID: 10, Question: "查询日志", SourceCode: "logs"},
	} {
		err := queryRepo.Create(t.Context(), record)
		if err != nil {
			t.Fatal(err)
		}
	}
	c := NewBiQueryRecordCase(&biz.BaseCase{}, queryRepo, data.NewBiCardRepository(store), data.NewBaseUserRepository(store))
	ctx := biCardTestContext(1, 10, 42)
	page, err := c.PageBiQuery(ctx, &adminv1.PageBiQueryRequest{PageNum: 1, PageSize: 10, SourceCode: "users"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Queries) != 1 || page.Queries[0].Id != 1 {
		t.Fatalf("查询记录的租户、项目或数据源过滤失效: %v", page)
	}
	for _, id := range []int64{2, 3} {
		if _, err = c.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: id}); err == nil {
			t.Fatalf("允许读取其他租户或项目的记录: %d", id)
		}
	}
	if _, err = c.GetBiQuery(biCardTestContext(1, 20, 42), &adminv1.GetBiQueryRequest{Id: 1}); err == nil {
		t.Fatal("其他用户读到了问数结果快照")
	}
	cardRepo := data.NewBiCardRepository(store)
	err = cardRepo.Create(t.Context(), &models.BiCard{ID: 1, TenantID: 1, ProjectID: 42, OwnerID: 10, SourceCode: "users", QueryRecordID: 1, Name: "用户卡片"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.DeleteBiQuery(ctx, &adminv1.DeleteBiQueryRequest{Id: 1}); err == nil || !strings.Contains(err.Error(), "该问数已保存为卡片") {
		t.Fatalf("卡片来源记录应拒绝删除: %v", err)
	}
	if _, err = c.DeleteBiQuery(ctx, &adminv1.DeleteBiQueryRequest{Id: 4}); err != nil {
		t.Fatalf("未保存为卡片的记录应可删除: %v", err)
	}
	if _, err = c.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: 4}); err == nil {
		t.Fatal("删除后的记录仍可读取")
	}
	for _, id := range []int64{2, 3} {
		if _, err = c.DeleteBiQuery(ctx, &adminv1.DeleteBiQueryRequest{Id: id}); err == nil {
			t.Fatalf("允许删除其他租户或项目的记录: %d", id)
		}
	}
}

// TestMultiProjectQueryRecords 验证历史快照绑定授权集合，并在授权变化后重新校验。
func TestMultiProjectQueryRecords(t *testing.T) {
	store := newBiQueryRecordTestStore(t)
	repo := data.NewBiQueryRepository(store)
	sources := &BiSourceCase{BaseCase: &biz.BaseCase{}, sourceRepo: data.NewBiSourceRepository(store), registry: bi.NewRegistry()}
	queries := &BiQueryCase{BaseCase: &biz.BaseCase{}, biQueryRepo: repo, biSourceCase: sources}
	records := NewBiQueryRecordCase(&biz.BaseCase{}, repo, data.NewBiCardRepository(store), data.NewBaseUserRepository(store))
	contextFor := func(tenantID, userID int64, projects ...int64) context.Context {
		identity := &authData.UserTokenPayload{TenantId: tenantID, TenantCode: "TEST", UserId: userID, DataScope: databaseGorm.DataScopeAll, TenantProjects: []authData.TenantProjectScope{{TenantId: tenantID, ProjectId: projects}}}
		return engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	}
	ctx := contextFor(1, 10, 43, 42)
	scope, err := queries.scope(ctx)
	if err != nil || projectScopeKey(scope) != "[42 43]" {
		t.Fatalf("多项目授权范围解析失败: %v, %v", scope, err)
	}
	model := dto.ConfiguredSourceSchema{BaseTable: "users", Tables: []dto.ConfiguredSourceTable{{Key: "users", Name: "users", TenantColumn: "tenant_id", ProjectColumn: "project_id", Fields: map[string]bi.FieldType{"tenant_id": bi.FieldTypeNumber, "project_id": bi.FieldTypeNumber}}}, Measures: []dto.ConfiguredSourceMeasure{{Code: "count", Name: "人数", Type: bi.FieldTypeNumber, Expression: "COUNT(*)", Revision: 1}}}
	var encoded []byte
	encoded, err = json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	if err = sources.sourceRepo.Create(ctx, &models.BiSource{ID: 1, TenantID: 1, Code: "users", Driver: "mysql", Host: "fixture", SchemaJSON: string(encoded), Status: 1, MaxRows: 100}); err != nil {
		t.Fatal(err)
	}
	spec := bi.QuerySpec{SourceCode: "users", Measures: []bi.MeasureSpec{{Code: "count"}}}
	var execution *dto.CardExecution
	execution, err = sources.compile(ctx, scope, spec)
	if err != nil {
		t.Fatal(err)
	}
	result := bi.QueryResult{Columns: []bi.ResultColumn{{Code: "count", Type: bi.FieldTypeNumber}}, Rows: [][]string{{"12"}}}
	id := queries.recordQuery(ctx, scope, spec, result, nil, &dto.BiQueryRecordContext{Question: "查可见项目用户数", StartedAt: time.Now(), Execution: execution})
	if id <= 0 {
		t.Fatal("多项目查询记录未保存")
	}
	if err = queries.updateQueryChartType(ctx, scope, id, "metric"); err != nil {
		t.Fatal(err)
	}
	for _, other := range []struct {
		scope    bi.Scope
		question string
	}{
		{bi.Scope{TenantID: 1, UserID: 10}, "租户级记录"},
		{bi.Scope{TenantID: 1, UserID: 10, ProjectID: 42}, "单项目记录"},
		{bi.Scope{TenantID: 1, UserID: 10, ProjectIDs: []int64{42, 44}}, "其他项目集合"},
		{bi.Scope{TenantID: 2, UserID: 10, ProjectIDs: []int64{42, 43}}, "其他租户"},
		{bi.Scope{TenantID: 1, UserID: 20, ProjectIDs: []int64{42, 43}}, "其他用户"},
	} {
		execution, err = query.CompileScoped("mysql", 100, model, spec, other.scope)
		if err != nil {
			t.Fatal(err)
		}
		if queries.recordQuery(contextFor(other.scope.TenantID, other.scope.UserID, 0), other.scope, spec, result, nil, &dto.BiQueryRecordContext{Question: other.question, StartedAt: time.Now(), Execution: execution}) <= 0 {
			t.Fatal("测试记录未保存")
		}
	}
	var reused *models.BiQuery
	reused, err = queries.findReusableQueryRecord(ctx, scope, spec)
	if err != nil || reused == nil || reused.ID != id {
		t.Fatalf("相同数量的其他授权集合混入重复问数: %v, %v", reused, err)
	}
	var page *adminv1.PageBiQueryResponse
	page, err = records.PageBiQuery(contextFor(1, 10, 42, 43), &adminv1.PageBiQueryRequest{PageNum: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.Queries) != 1 || page.Queries[0].Id != id {
		t.Fatalf("项目集合分页过滤失败: %v, %v", page, err)
	}
	if _, err = queries.findOwnedAskRecord(ctx, scope, id); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []context.Context{contextFor(1, 10, 42, 44), contextFor(1, 10, 42), contextFor(2, 10, 42, 43), contextFor(1, 20, 42, 43)} {
		if _, err = records.GetBiQuery(changed, &adminv1.GetBiQueryRequest{Id: id}); err == nil {
			t.Fatal("变更后的授权范围读到了旧查询快照")
		}
		if _, err = records.DeleteBiQuery(changed, &adminv1.DeleteBiQueryRequest{Id: id}); err == nil {
			t.Fatal("变更后的授权范围删除了旧查询快照")
		}
		var changedScope bi.Scope
		changedScope, err = queries.scope(changed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = queries.findOwnedAskRecord(changed, changedScope, id); err == nil {
			t.Fatal("变更后的授权范围复用了旧查询")
		}
	}
	if _, err = queries.findOwnedAskRecord(contextFor(1, 10, 0), bi.Scope{TenantID: 1, UserID: 10}, id); err == nil {
		t.Fatal("多项目历史查询不可直接保存为整租户卡片")
	}
	if _, err = records.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	// 保持原登录令牌，模拟平台项目授权在请求间实时变更。
	liveProjects := []int64{42, 43}
	ConfigureProjectAccess(queries, records, sources, func(context.Context) (map[int64][]int64, error) {
		return map[int64][]int64{1: liveProjects}, nil
	})
	if err = sources.requireLiveScope(ctx, scope); err != nil {
		t.Fatal(err)
	}
	liveProjects = []int64{42, 44}
	if _, err = records.GetBiQuery(ctx, &adminv1.GetBiQueryRequest{Id: id}); err == nil {
		t.Fatal("未刷新令牌时读取到撤销项目授权前的快照")
	}
	if err = sources.requireLiveScope(ctx, scope); err == nil {
		t.Fatal("撤销项目授权后仍可执行旧范围")
	}
	liveProjects = nil
	if _, err = queries.scope(ctx); err == nil {
		t.Fatal("实时授权全部撤销后仍可问数")
	}
}

// newBiQueryRecordTestStore 创建隔离数据库，通过真实仓储验证问数写入和分页读取。
func newBiQueryRecordTestStore(t *testing.T) *data.Data {
	t.Helper()
	driver.Opens["bi-query-record-test-sqlite"] = sqlite.Open
	modelList := []any{&models.BiQuery{}, &models.BiSource{}, &models.BiCard{}, &models.BaseUser{}}
	client, cleanup, err := databaseGorm.NewGormClient(&configv1.Data_Database{Driver: "bi-query-record-test-sqlite", Source: filepath.Join(t.TempDir(), "records.db")}, databaseGorm.WithMigrateModels(modelList...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	for _, item := range modelList {
		stmt := &gorm.Statement{DB: client.DB}
		if err = stmt.Parse(item); err != nil {
			t.Fatal(err)
		}
		stmt.Schema.FieldsByName["ID"].DataType = schema.Int
	}
	if err = client.AutoMigrate(modelList...); err != nil {
		t.Fatal(err)
	}
	var store *data.Data
	store, err = data.NewData(map[string]*databaseGorm.Client{databaseGorm.DefaultClientName: client})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// biQueryRecordTestSource 提供不依赖外部业务数据库的固定查询结果。
type biQueryRecordTestSource struct {
	queryErr  error
	cancel    context.CancelFunc
	truncated bool
}

// Code 返回测试数据源编码。
func (biQueryRecordTestSource) Code() string { return "test" }

// Descriptor 返回测试数据源支持的计数指标。
func (biQueryRecordTestSource) Descriptor(context.Context, bi.Scope) (bi.SourceDescriptor, error) {
	return bi.SourceDescriptor{Code: "test", Measures: []bi.MeasureDescriptor{{Code: "count", Name: "用户数量", Type: bi.FieldTypeNumber, Revision: 1}}}, nil
}

// Execute 返回测试结果或指定的执行错误。
func (s biQueryRecordTestSource) Execute(context.Context, bi.Scope, bi.QuerySpec) (bi.QueryResult, error) {
	if s.cancel != nil {
		s.cancel()
	}
	return bi.QueryResult{Columns: []bi.ResultColumn{{Code: "count", Name: "用户数量", Type: bi.FieldTypeNumber}}, Rows: [][]string{{"3"}}, Truncated: s.truncated}, s.queryErr
}
