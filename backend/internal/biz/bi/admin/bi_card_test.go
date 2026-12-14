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

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/bi/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/biz"
	modelconfig "github.com/liujitcn/kratos-kit/ai/model"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authzengine "github.com/liujitcn/kratos-kit/auth/authz/engine"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	databaseGorm "github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/database/gorm/driver"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// TestBiCardSourceAndIsolation 验证问数只复用智能问数记录，卡片拒绝预览来源和跨账号引用。
func TestBiCardSourceAndIsolation(t *testing.T) {
	c, _ := newBiWorkflowTestCases(t)
	ctx := biCardTestContext(1, 10, 42)
	spec := &adminv1.BiQuerySpec{SourceCode: "test", Measures: []*adminv1.BiMeasureSpec{{Code: "count"}}}
	manual, err := c.biQueryCase.PreviewBiQuery(ctx, &adminv1.PreviewBiQueryRequest{Query: spec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.SaveBiCard(ctx, &adminv1.SaveBiCardRequest{Card: &adminv1.BiCardForm{Name: "禁止手动预览来源", Query: spec, ChartType: "metric", QueryRecordId: manual.QueryRecordId}}); err == nil {
		t.Fatal("手动预览绕过了智能问数来源限制")
	}
	var asked *adminv1.AskBiQueryResponse
	asked, err = c.biQueryCase.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "统计用户数"})
	if err != nil {
		t.Fatal(err)
	}
	result := asked.Result
	if err != nil || result.QueryRecordId <= 0 {
		t.Fatalf("查询未生成可引用记录: %v %v", result, err)
	}
	if result.QueryRecordId == manual.QueryRecordId {
		t.Fatal("智能问数复用了不能建卡的普通预览记录")
	}
	var repeated *adminv1.AskBiQueryResponse
	repeated, err = c.biQueryCase.AskBiQuery(ctx, &adminv1.AskBiQueryRequest{Question: "统计用户数"})
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Result.QueryRecordId != result.QueryRecordId {
		t.Fatal("相同智能问数没有复用成功记录")
	}
	form := &adminv1.BiCardForm{Name: "用户数", Query: spec, ChartType: "metric", QueryRecordId: result.QueryRecordId}
	var saved *adminv1.BiCard
	saved, err = c.SaveBiCard(ctx, &adminv1.SaveBiCardRequest{Card: form})
	if err != nil {
		t.Fatal(err)
	}
	if saved.QueryRecordId != result.QueryRecordId || saved.ChartJson == "" {
		t.Fatal("卡片未关联结果或展示配置")
	}
	if _, err = c.SaveBiCard(biCardTestContext(1, 20, 42), &adminv1.SaveBiCardRequest{Card: form}); err == nil {
		t.Fatal("允许引用他人查询记录")
	}
	if _, err = c.GetBiCardData(biCardTestContext(1, 20, 42), &adminv1.GetBiCardDataRequest{Id: saved.Id}); err == nil {
		t.Fatal("私有卡片泄漏")
	}
	if _, err = c.GetBiCardData(biCardTestContext(2, 10, 42), &adminv1.GetBiCardDataRequest{Id: saved.Id}); err == nil {
		t.Fatal("跨租户卡片泄漏")
	}
	form.Query.Limit = 50
	if _, err = c.SaveBiCard(ctx, &adminv1.SaveBiCardRequest{Card: form}); err == nil || !strings.Contains(err.Error(), "重新问数") {
		t.Fatalf("允许伪造来源记录的查询: %v", err)
	}
}

// TestBiCardAllChartShapes 验证十三类图表和指标卡的字段边界。
func TestBiCardAllChartShapes(t *testing.T) {
	var err error
	spec := bi.QuerySpec{Dimensions: []string{"group", "target"}, Measures: []bi.MeasureSpec{{Code: "value"}, {Code: "other"}}}
	result := bi.QueryResult{Columns: []bi.ResultColumn{{Code: "group", Type: bi.FieldTypeString}, {Code: "target", Type: bi.FieldTypeString}, {Code: "value", Type: bi.FieldTypeNumber}, {Code: "other", Type: bi.FieldTypeNumber}}, Rows: [][]string{{"A", "B", "10", "20"}}}
	for _, chartType := range []string{"bar", "line", "area", "pie", "donut", "radar", "funnel", "treemap", "sunburst", "sankey", "heatmap", "scatter", "gauge", "metric"} {
		current := spec
		raw := ""
		if chartType == "scatter" {
			raw = `{"encoding":{"dimension":"value","measure":"other"},"style":{}}`
		}
		if chartType == "gauge" || chartType == "metric" {
			current.Dimensions = nil
		}
		_, err = validateCardChart(chartType, raw, current, result)
		if err != nil {
			t.Fatalf("图型 %s 不可保存: %v", chartType, err)
		}
	}
	for _, raw := range []string{`{"encoding":{"measure":"secret"}}`, `{"options":{"url":"https://example.com"}}`} {
		if _, err = validateCardChart("bar", raw, spec, result); err == nil {
			t.Fatalf("接受非法配置: %s", raw)
		}
	}
	if _, err = validateCardChart("scatter", `{"encoding":{"dimension":"group","measure":"value"}}`, spec, result); err == nil {
		t.Fatal("散点图接受非数值横轴")
	}
}

// TestBiCardMetricGridValidation 验证指标网格的当前列、比较列和单位边界。
func TestBiCardMetricGridValidation(t *testing.T) {
	spec := bi.QuerySpec{Measures: []bi.MeasureSpec{{Code: "revenue"}, {Code: "revenue_prev"}, {Code: "orders"}, {Code: "orders_prev"}}}
	result := bi.QueryResult{Columns: []bi.ResultColumn{
		{Code: "revenue", Type: bi.FieldTypeNumber, Unit: "元"},
		{Code: "revenue_prev", Type: bi.FieldTypeNumber, Unit: "元"},
		{Code: "orders", Type: bi.FieldTypeNumber, Unit: "单"},
		{Code: "orders_prev", Type: bi.FieldTypeNumber, Unit: "单"},
		{Code: "status", Type: bi.FieldTypeString},
	}}
	valid, err := validateCardChart("metric_grid", `{"metricGrid":{"items":[{"value":"revenue","compare":"revenue_prev"},{"value":"orders","compare":"orders_prev","compareLabel":"较昨日"}]}}`, spec, result)
	if err != nil || !strings.Contains(valid, `"metricGrid"`) {
		t.Fatalf("合法指标网格未通过: %s %v", valid, err)
	}

	tooMany := `{"metricGrid":{"items":[{"value":"revenue"},{"value":"revenue_prev"},{"value":"orders"},{"value":"orders_prev"},{"value":"revenue"}]}}`
	cases := []struct {
		name   string
		raw    string
		spec   bi.QuerySpec
		result bi.QueryResult
	}{
		{name: "当前字段不存在", raw: `{"metricGrid":{"items":[{"value":"missing"}]}}`, spec: spec, result: result},
		{name: "比较字段不存在", raw: `{"metricGrid":{"items":[{"value":"revenue","compare":"missing"}]}}`, spec: spec, result: result},
		{name: "比较字段不是数值", raw: `{"metricGrid":{"items":[{"value":"revenue","compare":"status"}]}}`, spec: spec, result: result},
		{name: "当前和比较字段相同", raw: `{"metricGrid":{"items":[{"value":"revenue","compare":"revenue"}]}}`, spec: spec, result: result},
		{name: "单位不一致", raw: `{"metricGrid":{"items":[{"value":"revenue","compare":"revenue_prev"}]}}`, spec: spec, result: bi.QueryResult{Columns: []bi.ResultColumn{
			{Code: "revenue", Type: bi.FieldTypeNumber, Unit: "元"},
			{Code: "revenue_prev", Type: bi.FieldTypeNumber, Unit: "美元"},
		}}},
		{name: "超过四个单元", raw: tooMany, spec: spec, result: result},
		{name: "包含分组维度", raw: `{"metricGrid":{"items":[{"value":"revenue"}]}}`, spec: bi.QuerySpec{Dimensions: []string{"day"}, Measures: []bi.MeasureSpec{{Code: "revenue"}}}, result: result},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if _, err = validateCardChart("metric_grid", item.raw, item.spec, item.result); err == nil {
				t.Fatalf("非法指标网格被接受: %s", item.raw)
			}
		})
	}
}

// newBiWorkflowTestCases 使用真实仓储验证卡片、仪表盘和工作台闭环。
func newBiWorkflowTestCases(t *testing.T, modelReplies ...string) (*BiCardCase, *BiDashboardCase) {
	t.Helper()
	modelReply := `{"query":{"source_code":"test","measures":[{"code":"count"}],"limit":100},"chart_type":"metric","title":"用户数"}`
	if len(modelReplies) > 0 {
		modelReply = modelReplies[0]
	}
	driver.Opens["bi-workflow-sqlite"] = sqlite.Open
	modelList := []any{&models.BiCard{}, &models.BiWorkbench{}, &models.BiQuery{}, &models.BiDashboard{}, &models.BiDashboardVersion{}, &models.BiSource{}, &models.BaseUser{}}
	client, cleanup, err := databaseGorm.NewGormClient(&configv1.Data_Database{Driver: "bi-workflow-sqlite", Source: filepath.Join(t.TempDir(), "workflow.db")}, databaseGorm.WithMigrateModels(modelList...))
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
	registry := bi.NewRegistry()
	if err = registry.Register(biQueryRecordTestSource{}); err != nil {
		t.Fatal(err)
	}
	base := &biz.BaseCase{GormClients: map[string]*databaseGorm.Client{databaseGorm.DefaultClientName: client}}
	source := NewBiSourceCase(base, store, data.NewBiSourceRepository(store), registry, nil, data.NewBiCardRepository(store), data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), nil)
	securityRuntimeConfig := securityconfig.Current()
	securityRuntimeConfig.AIAllowedCIDRs = []string{"127.0.0.1/32"}
	securityconfig.Set(securityRuntimeConfig)
	t.Cleanup(func() { securityconfig.Set(securityconfig.Default()) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		encodeErr := json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": modelReply}, "finish_reason": "stop"}}})
		if encodeErr != nil {
			t.Error(encodeErr)
		}
	}))
	t.Cleanup(server.Close)
	modelStore := model.NewRegistry()
	modelStore.Replace([]model.ProviderModel{{ProviderID: 1, Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOpenAICompatible, ModelName: "test", APIKey: "test", BaseURL: server.URL}}})
	query := NewBiQueryCase(base, source, modelStore, data.NewBiQueryRepository(store))
	dashboards := NewBiDashboardCase(base, store, data.NewBiDashboardRepository(store), data.NewBiDashboardVersionRepository(store), data.NewBiCardRepository(store), query)
	return NewBiCardCase(base, data.NewBiCardRepository(store), data.NewBiWorkbenchRepository(store), query, dashboards), dashboards
}

// biCardTestContext 构造指定租户、用户和单项目授权的受信上下文。
func biCardTestContext(tenantID, userID, projectID int64) context.Context {
	identity := &authData.UserTokenPayload{TenantId: tenantID, TenantCode: "TEST", UserId: userID, DataScope: databaseGorm.DataScopeAll}
	if projectID >= 0 {
		identity.TenantProjects = []authData.TenantProjectScope{{TenantId: tenantID, ProjectId: []int64{projectID}}}
	}
	return engine.ContextWithAuthClaims(context.Background(), identity.MakeAuthClaims())
}

// modelTestAuthorizer 仅替代外部权限决策，其余同步链路使用真实数据库和仓储。
type modelTestAuthorizer struct{ authzengine.Engine }

// IsAuthorized 授予测试账号公共模型管理权限。
func (modelTestAuthorizer) IsAuthorized(context.Context, authzengine.Subject, authzengine.Action, authzengine.Resource, authzengine.Project) (bool, error) {
	return true, nil
}

// modelTestOrder 提供可验证租户隔离、分组及退款公式的业务事实。
type modelTestOrder struct {
	ID       int64 `gorm:"primaryKey"`
	TenantID int64
	Shop     string
	Amount   int64
	Refund   int64
}

// TableName 固定事实表名称，避免测试连接的命名策略影响 SQL 断言。
func (*modelTestOrder) TableName() string { return "model_test_orders" }

// TestCardSQLPublicMetricWorkflow 验证多卡同步、来源保持、预览一次消费和当前及历史发布失效。
func TestCardSQLPublicMetricWorkflow(t *testing.T) {
	c, dashboards := newBiWorkflowTestCases(t)
	sourceCase := c.biQueryCase.biSourceCase
	sourceCase.authorizer = modelTestAuthorizer{}
	identity := &authData.UserTokenPayload{TenantId: 1, TenantCode: databaseGorm.DefaultTenantCode, UserId: 10, DataScope: databaseGorm.DataScopeAll, TenantProjects: []authData.TenantProjectScope{{TenantId: 1, ProjectId: []int64{0}}}}
	ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	db := c.GormClients[databaseGorm.DefaultClientName].DB
	err := db.AutoMigrate(&modelTestOrder{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&[]modelTestOrder{{ID: 1, TenantID: 1, Shop: "A", Amount: 100, Refund: 20}, {ID: 2, TenantID: 2, Shop: "B", Amount: 999, Refund: 0}}).Error; err != nil {
		t.Fatal(err)
	}
	model := dto.ConfiguredSourceSchema{BaseTable: "orders", ModelRevision: 1, Tables: []dto.ConfiguredSourceTable{{Key: "orders", Name: "model_test_orders", TenantColumn: "tenant_id", Fields: map[string]bi.FieldType{"amount": bi.FieldTypeNumber, "refund": bi.FieldTypeNumber, "shop": bi.FieldTypeString}}}, Dimensions: []dto.ConfiguredSourceDimension{{Code: "shop", Name: "门店", Type: bi.FieldTypeString, Table: "orders", Column: "shop", Filterable: true}}, Measures: []dto.ConfiguredSourceMeasure{{Code: "sales", Name: "销售额", Type: bi.FieldTypeNumber, Expression: "SUM(amount)", Unit: "元", Revision: 5}}}
	var payload []byte
	payload, err = json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	source := &models.BiSource{TenantID: 1, Code: "sales", Name: "销售", SourceName: databaseGorm.DefaultClientName, Status: 1, Version: 5, MaxRows: 100, SchemaJSON: string(payload)}
	if err = sourceCase.sourceRepo.Create(ctx, source); err != nil {
		t.Fatal(err)
	}
	scope := bi.Scope{TenantID: 1, UserID: 10, Terminal: "admin"}
	var cards []*adminv1.BiCard
	for _, dimensions := range [][]string{nil, {"shop"}} {
		spec := bi.QuerySpec{SourceCode: "sales", Dimensions: dimensions, Measures: []bi.MeasureSpec{{Code: "sales"}}, Limit: 100}
		var result bi.QueryResult
		result, err = c.biQueryCase.execute(ctx, scope, spec, &dto.BiQueryRecordContext{Question: "销售额"})
		if err != nil {
			t.Fatal(err)
		}
		chartType := "metric"
		if len(dimensions) > 0 {
			chartType = "bar"
		}
		var saved *adminv1.BiCard
		saved, err = c.SaveBiCard(ctx, &adminv1.SaveBiCardRequest{ExpectedSourceVersion: 5, Card: &adminv1.BiCardForm{Name: "销售", Query: toProtoQuerySpec(spec), QueryRecordId: result.QueryRecordID, ChartType: chartType}})
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, saved)
	}
	layout := `{"schemaVersion":4,"name":"销售","cards":[{"id":"a","card_id":1,"x":0,"y":0,"w":6,"h":4},{"id":"b","card_id":2,"x":6,"y":0,"w":6,"h":4}]}`
	var dashboard *adminv1.BiDashboard
	dashboard, err = dashboards.SaveBiDashboard(ctx, &adminv1.SaveBiDashboardRequest{Dashboard: &adminv1.BiDashboard{Code: "sales", Name: "销售", SchemaJson: layout}})
	if err != nil {
		t.Fatal(err)
	}
	dashboard, err = dashboards.PublishBiDashboard(ctx, &adminv1.PublishBiDashboardRequest{Id: dashboard.Id, Version: dashboard.DraftVersion})
	if err != nil {
		t.Fatal(err)
	}
	// 浏览器把空集合回填为 []，不应使相同查询被拒绝。
	cards[0].Query.Dimensions = []string{}
	cards[0].Query.Filters = []*adminv1.BiFilterSpec{}
	cards[0].Query.Orders = []*adminv1.BiOrderSpec{}
	changes := []*adminv1.BiMetricChange{{MetricCode: "sales", Name: "销售额", Expression: "SUM(amount-refund)", Unit: "元", ExpectedRevision: 5}}
	var preview *adminv1.PreviewBiCardSqlResponse
	preview, err = c.PreviewBiCardSql(ctx, &adminv1.PreviewBiCardSqlRequest{Id: cards[0].Id, ExpectedCardVersion: 1, ExpectedSourceVersion: 5, QueryRecordId: cards[0].QueryRecordId, Query: cards[0].Query, MeasureChanges: changes})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Result.Rows[0].Values[0] != "80" || preview.Impact.AffectedCards != 2 || preview.Impact.AffectedDashboards != 1 {
		t.Fatalf("预览结果或影响分析错误: %v", preview)
	}
	var before *models.BiSource
	before, err = sourceCase.sourceRepo.FindByID(ctx, source.ID)
	if err != nil || before.Version != 5 {
		t.Fatal("预览提前更新了公共定义", err)
	}
	request := &adminv1.SaveBiCardRequest{Id: cards[0].Id, ExpectedCardVersion: 1, ExpectedSourceVersion: 5, PreviewQueryRecordId: preview.PreviewQueryRecordId, MeasureChanges: changes, Card: &adminv1.BiCardForm{Name: "净额", Query: cards[0].Query, QueryRecordId: cards[0].QueryRecordId, ChartType: "metric"}}
	var saved *adminv1.BiCard
	saved, err = c.SaveBiCard(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if saved.QueryRecordId != cards[0].QueryRecordId || saved.ValidationQueryRecordId != preview.PreviewQueryRecordId || saved.Version != 2 {
		t.Fatal("人工验证破坏了来源或卡片版本")
	}
	if _, err = c.SaveBiCard(ctx, request); kratosErrors.Code(err) != 409 || !strings.Contains(err.Error(), "card_id") {
		t.Fatalf("重复预览未原子拒绝并定位已保存卡片: %v", err)
	}
	var other *models.BiCard
	other, err = c.cardRepo.FindByID(ctx, cards[1].Id)
	if err != nil || other.Version != 2 || other.QueryRecordID != cards[1].QueryRecordId || other.ValidationQueryRecordID != 0 || !strings.Contains(other.QueryJSON, "shop") || !strings.Contains(other.ExecutionJSON, "refund") {
		t.Fatal("关联卡片未同步或被改写业务配置", err)
	}
	for _, version := range []int64{0, dashboard.PublishedVersion} {
		if _, err = dashboards.GetBiDashboardData(ctx, &adminv1.GetBiDashboardDataRequest{Id: dashboard.Id, Version: version}); kratosErrors.Code(err) != 409 {
			t.Fatalf("旧发布口径仍可执行: %v", err)
		}
	}
	// 级联同步后的卡片仍可保存展示配置，无需借用其他卡片的人工预览。
	var details *adminv1.BiCard
	details, err = c.GetBiCard(ctx, &adminv1.GetBiCardRequest{Id: cards[1].Id})
	if err != nil {
		t.Fatal(err)
	}
	if details.ExecutionKind != "configured_sql" || len(details.Columns) != 2 {
		t.Fatal("卡片缺少安全执行元数据")
	}
	_, err = c.SaveBiCard(ctx, &adminv1.SaveBiCardRequest{Id: details.Id, ExpectedCardVersion: details.Version, ExpectedSourceVersion: 6, Card: &adminv1.BiCardForm{Name: "新样式", Query: details.Query, QueryRecordId: details.QueryRecordId, ChartType: "bar"}})
	if err != nil {
		t.Fatal("级联后展示保存失败", err)
	}
	dashboard, err = dashboards.SaveBiDashboard(ctx, &adminv1.SaveBiDashboardRequest{Dashboard: dashboard})
	if err != nil {
		t.Fatal(err)
	}
	dashboard, err = dashboards.PublishBiDashboard(ctx, &adminv1.PublishBiDashboardRequest{Id: dashboard.Id, Version: dashboard.DraftVersion})
	if err != nil {
		t.Fatal("同步卡片无法重新发布", err)
	}
	// 在源和关联卡片已写入后让当前卡片保存失败，验证整个元数据事务回滚。
	changes[0].Expression, changes[0].ExpectedRevision = "SUM(amount-refund-1)", 6
	preview, err = c.PreviewBiCardSql(ctx, &adminv1.PreviewBiCardSqlRequest{Id: saved.Id, ExpectedCardVersion: 2, ExpectedSourceVersion: 6, QueryRecordId: saved.QueryRecordId, Query: saved.Query, MeasureChanges: changes})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Callback().Update().Before("gorm:update").Register("bi_test_failure", func(tx *gorm.DB) {
		if value, ok := tx.Statement.Dest.(*models.BiCard); ok && value.ID == saved.Id {
			tx.AddError(errors.New("模拟卡片写入失败"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	request.ExpectedCardVersion, request.ExpectedSourceVersion, request.PreviewQueryRecordId = 2, 6, preview.PreviewQueryRecordId
	if _, err = c.SaveBiCard(ctx, request); err == nil {
		t.Fatal("模拟写入失败未生效")
	}
	if err = db.Callback().Update().Remove("bi_test_failure"); err != nil {
		t.Fatal(err)
	}
	before, err = sourceCase.sourceRepo.FindByID(ctx, source.ID)
	if err != nil || before.Version != 6 {
		t.Fatal("失败事务保留了公共定义写入", err)
	}
	other, err = c.cardRepo.FindByID(ctx, cards[1].Id)
	if err != nil || other.Version != 3 {
		t.Fatal("失败事务保留了关联卡片写入", err)
	}
}
