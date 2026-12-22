package admin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/log"
	"github.com/liujitcn/gorm-kit/repository"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/bi/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/message"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/structured"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	queryCompiler "github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/query"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	databaseGorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/datatypes"
	"gorm.io/gen"
	"gorm.io/gorm"
)

// biGroupingQuestionPattern 识别明确分组及部门统计表达，防止模型静默返回总数。
// shortcut: 不推断其他省略分组词的自然语言意图，需要通用语义校验时扩展查询契约。
var biGroupingQuestionPattern = regexp.MustCompile(`(?i)(?:按|按照|依照)(?:[^，。！？?\n]{1,40}?(?:分组|分布)|部门(?:统计|汇总))|\bgroup(?:ed)?\s+by\b|\bbreak(?:down|\s+down)\s+by\b`)

const (
	biDefaultLimit   int32 = 100
	biHardMaxLimit   int32 = 1000
	biQueryTimeout         = 15 * time.Second
	biMaxResultBytes       = 48 * 1024
	// biDuplicateQueryWindow 是判定重复问数的回看窗口：模型在审批恢复后常会重复发起同参查询。
	biDuplicateQueryWindow = time.Minute
	// biAskMaxAttempts 是问数生成的总尝试次数：首轮 + 一次基于校验错误的修正重试。
	biAskMaxAttempts = 2
)

// BiQueryCase 提供 BI 数据源目录、语义查询预览和自然语言问数。
type BiQueryCase struct {
	*biz.BaseCase
	biSourceCase       *BiSourceCase
	modelStore         *model.Registry
	biQueryRepo        *data.BiQueryRepository
	projectScopeLoader func(context.Context) (map[int64][]int64, error)
}

// NewBiQueryCase 创建 BI 语义查询业务实例。
func NewBiQueryCase(baseCase *biz.BaseCase, biSourceCase *BiSourceCase, modelStore *model.Registry, biQueryRepo *data.BiQueryRepository) *BiQueryCase {
	return &BiQueryCase{BaseCase: baseCase, biSourceCase: biSourceCase, modelStore: modelStore, biQueryRepo: biQueryRepo}
}

// currentAuth 获取查询和 BI 资产访问使用的实时项目范围。
func (c *BiQueryCase) currentAuth(ctx context.Context) (*authData.UserTokenPayload, error) {
	return currentProjectAuth(ctx, c.BaseCase, c.projectScopeLoader)
}

// ListBiSources 查询当前访问范围内可用的数据源目录。
func (c *BiQueryCase) ListBiSources(ctx context.Context, _ *adminv1.ListBiSourcesRequest) (*adminv1.ListBiSourcesResponse, error) {
	scope, err := c.scope(ctx)
	if err != nil {
		return nil, err
	}
	var descriptors []bi.SourceDescriptor
	descriptors, err = c.biSourceCase.List(ctx, scope)
	if err != nil {
		return nil, errorsx.WrapInternal(err, "查询 BI 数据源失败")
	}
	items := make([]*adminv1.BiSourceDescriptor, 0, len(descriptors))
	for _, descriptor := range descriptors {
		items = append(items, toSourceDescriptor(descriptor))
	}
	return &adminv1.ListBiSourcesResponse{Sources: items}, nil
}

// PreviewBiQuery 校验并执行语义查询。
func (c *BiQueryCase) PreviewBiQuery(ctx context.Context, req *adminv1.PreviewBiQueryRequest) (*adminv1.BiQueryResult, error) {
	scope, err := c.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetQuery() == nil {
		return nil, errorsx.InvalidArgument("BI 查询计划不能为空")
	}
	spec := fromProtoQuerySpec(req.GetQuery())
	spec, _, err = c.validate(ctx, scope, spec)
	if err != nil {
		return nil, err
	}
	var result bi.QueryResult
	result, err = c.execute(ctx, scope, spec, nil)
	if err != nil {
		return nil, err
	}
	return toProtoQueryResult(result), nil
}

// AskBiQuery 使用所选模型生成语义查询，并记录问数结果或失败原因。
func (c *BiQueryCase) AskBiQuery(ctx context.Context, req *adminv1.AskBiQueryRequest) (resp *adminv1.AskBiQueryResponse, err error) {
	return c.askBiQuery(ctx, req, 0)
}

// RetryBiQuery 重试当前用户失败的自然语言问数，并更新原记录。
func (c *BiQueryCase) RetryBiQuery(ctx context.Context, req *adminv1.RetryBiQueryRequest) (*adminv1.AskBiQueryResponse, error) {
	scope, err := c.scope(ctx)
	if err != nil {
		return nil, err
	}
	record, err := c.findRetryableAskRecord(ctx, scope, req.GetId())
	if err != nil {
		return nil, err
	}
	return c.askBiQuery(ctx, &adminv1.AskBiQueryRequest{
		Question:   record.Question,
		ProviderId: req.GetProviderId(),
		ModelName:  req.GetModelName(),
	}, record.ID)
}

// askBiQuery 执行自然语言问数，recordID 大于零时更新对应失败记录。
func (c *BiQueryCase) askBiQuery(ctx context.Context, req *adminv1.AskBiQueryRequest, recordID int64) (resp *adminv1.AskBiQueryResponse, err error) {
	question := strings.TrimSpace(req.GetQuestion())
	if question == "" {
		return nil, errorsx.InvalidArgument("BI 问题不能为空")
	}
	var scope bi.Scope
	scope, err = c.scope(ctx)
	if err != nil {
		return nil, err
	}
	recordContext := &dto.BiQueryRecordContext{RecordID: recordID, Question: question, StartedAt: time.Now()}
	executed := false
	defer func() {
		if !executed {
			c.recordQuery(ctx, scope, bi.QuerySpec{}, bi.QueryResult{}, err, recordContext)
		}
	}()
	var descriptors []bi.SourceDescriptor
	descriptors, err = c.biSourceCase.List(ctx, scope)
	if err != nil {
		return nil, errorsx.WrapInternal(err, "读取 BI 数据源目录失败")
	}
	// 对话工具沿用运行时已选模型，避免工具参数改写本轮模型选择。
	client := agent.AssistantClientFromContext(ctx)
	clarificationPrompt := ""
	if client == nil {
		client, err = c.modelStore.ResolveAssistantClient(req.GetProviderId(), req.GetModelName())
		if err != nil {
			return nil, errorsx.InvalidArgument("AI供应商或模型选择无效").WithCause(err)
		}
	} else {
		clarificationPrompt = `
只有问题未指定口径、同一数据源有 2 至 4 个均符合原问题的不同指标时，单独输出 {"clarification":{"source_code":"目录中的数据源编码","measure_codes":["指标编码1","指标编码2"]}}，等待用户选择。有明确指标名称或编码时直接按选定口径生成查询。缺少所需指标或维度时返回 error，不要列出无关指标。`
	}
	var dictionary []byte
	dictionary, err = json.Marshal(descriptors)
	if err != nil {
		return nil, errorsx.Internal("生成 BI 数据源目录失败").WithCause(err)
	}
	var output dto.AskOutput
	var validated bi.QuerySpec
	fallback := "bar"
	attemptCorrective := ""
	// 校验失败或输出无法解析时，把错误与原始输出回喂模型修正，最多两轮。
	for attempt := 0; ; attempt++ {
		messages := []*message.AgenticMessage{
			message.SystemText(`你是 BI 语义查询引擎。只能根据给定数据源目录输出单个 JSON 对象，不得输出 SQL、表名、Markdown 或解释。
目录缺少问题所需的指标或维度时，只输出 {"error":"明确说明缺少的指标或维度，并提示配置对应的数据源模型"}，不得输出空查询、猜测编码或用含义不同的指标替代。只能回答部分问题时也应说明限制，不得把部分结果当作完整答案。
JSON 格式为 {"query":{"source_code":"数据源编码","dimensions":[],"measures":[{"code":"指标编码"}],"filters":[],"time_range":null,"orders":[],"limit":100,"grouping_options":[]},"chart_type":"bar","title":"统计标题"}。
chart_type 只支持 bar、line、area、pie、donut、scatter、radar、gauge、funnel、treemap、sunburst、sankey、heatmap、metric、metric_grid。无分组的总数使用 metric；metric_grid 是不分组的多指标卡，每个单元可用一个当前数值列和一个比较数值列；桑基、热力和旭日需要两个分类维度；散点需要两个数值字段。
所有编码必须使用目录中的 code；limit 必须为整数。每次最多 2 个分组维度、5 个指标、10 个过滤条件、2 个排序条件。
过滤格式为 {"field":"维度编码","operator":"eq","values":["0"]}，操作符只支持 eq、in、between、contains；values 必须为字符串数组，数字条件也写成字符串。日期区间使用 time_range。
排序格式为 {"field":"已选字段编码","direction":"desc"}，direction 只支持 asc、desc。
按日、周、月、季度、年统计，必须将目录中支持该粒度的日期维度放入 dimensions，并在 grouping_options 中加 {"field":"同一维度编码","time_grain":"month"}（其他粒度选 day、week、quarter、year）。请求按一级或二级部门时选择支持 hierarchyLevels 的部门维度，加 {"field":"同一维度编码","hierarchy_level":2}，按用户所问选择 1 或 2。两类分组可以组合。不得用原始时间或直属部门冒充。时间趋势默认按日期升序；组合统计默认按最大允许结果数请求，避免提前截断。
有日期粒度的配置数据源按整日或自然周期筛选时，time_range 使用左闭右开区间，明确写 "end_exclusive":true；例如第一季度从 2026-01-01 到 2026-04-01。近30天这类滚动范围可使用 now-30d 至 now。使用当前时间和数据源报表时区解释相对日期。
要求今年截至当前这样的滚动统计时，使用 "start":"start_of_year","end":"now","end_exclusive":true，卡片刷新时会按报表时区重新计算。用户指定具体年份或固定日期时使用实际日期。
指标只能选择目录中的固定编码，不得输出 aggregation 或 SQL；统计总数时 dimensions 为空，选择目录中表示数量的固定指标。目录中名称为“人数”“用户数”或“用户数量”且单位为“人”的固定指标，已经由服务端定义为可执行的用户人数指标，按部门、岗位或角色分组时直接选择该指标，不要因为目录没有展示 COUNT(DISTINCT ...) 表达式而拒绝，也不要自行返回“缺少去重用户人数指标”。只有目录确实没有任何数量指标时，才提示配置指标。不要擅自给用户问题添加“当前项目”“去重”等额外限定；用户明确提出时才保留该限定，并按目录是否提供对应维度校验。无过滤或排序需求时使用空数组；无时间范围需求时 time_range 为 null，否则仅使用目录中 type 为 date 且 filterable 为 true 的维度，输出 {"field":"时间维度编码","start":"开始时间","end":"结束时间"}。缺少日期维度时提示配置时间维度。` + clarificationPrompt),
			message.UserText("可用数据源目录:" + string(dictionary) + "\n当前时间:" + time.Now().Format(time.RFC3339) + "\n用户问题:" + question),
		}
		if attemptCorrective != "" {
			messages = append(messages, message.UserText(attemptCorrective))
		}
		// 重试会复用同一输出结构，先清空避免上一轮字段残留在本轮计划里。
		output = dto.AskOutput{}
		var response *message.AgenticMessage
		response, err = client.Generate(ctx, messages)
		if err != nil {
			return nil, errorsx.Internal("BI 问数生成失败").WithCause(err)
		}
		lastOutput := message.Text(response)
		if err = structured.DecodeContent(lastOutput, &output); err != nil {
			if attempt+1 >= biAskMaxAttempts {
				return nil, errorsx.InvalidArgument("BI 问数结果不是有效查询计划").WithCause(err)
			}
			attemptCorrective = "上一次输出无法解析为查询计划 JSON：" + err.Error() + "\n请只输出单个 JSON 对象，不要包含 Markdown 围栏、解释文字或 SQL。原始输出：" + lastOutput
			output = dto.AskOutput{}
			continue
		}
		output.Normalize()
		// 模型判定问题无法回答时返回 error 字段，应直接透传拒绝原因而不是当作空查询计划校验。
		if output.Error != "" {
			return nil, errorsx.InvalidArgument(output.Error)
		}
		if output.Clarification != nil && clarificationPrompt != "" {
			return nil, c.clarifyAskMetric(ctx, scope, descriptors, output.Clarification)
		}
		if output.Query.SourceCode == "" || len(output.Query.Measures) == 0 {
			return nil, errorsx.InvalidArgument("BI 问数未生成完整查询计划，请检查数据源是否配置了所需指标和维度")
		}
		if len(output.Query.Dimensions) == 0 && biGroupingQuestionPattern.MatchString(question) {
			return nil, errorsx.InvalidArgument("问题要求分组统计，但查询计划未选择分组维度，请检查数据源模型是否包含所需维度")
		}
		fallback = "bar"
		if len(output.Query.Dimensions) == 0 {
			fallback = "metric"
		}
		if !slices.Contains(biCardChartTypes, output.ChartType) {
			output.ChartType = fallback
		}
		recordContext.ChartType = output.ChartType
		validated, _, err = c.validate(ctx, scope, fromProtoQuerySpec(&adminv1.BiQuerySpec{
			SourceCode:      output.Query.SourceCode,
			Dimensions:      output.Query.Dimensions,
			GroupingOptions: toProtoGroupingOptions(output.Query.GroupingOptions),
			Measures:        toProtoMeasures(output.Query.Measures),
			Filters:         toProtoFilters(output.Query.Filters),
			TimeRange:       toProtoAskTimeRange(output.Query.TimeRange),
			Orders:          toProtoOrders(output.Query.Orders),
			Limit:           output.Query.Limit,
		}))
		if err == nil {
			break
		}
		if attempt+1 >= biAskMaxAttempts || !retryableValidateError(err) {
			return nil, err
		}
		attemptCorrective = "上一次输出的查询计划校验失败：" + err.Error() + "\ndimensions、measures、filters、orders 只能使用数据源目录中的 code，不得为空字符串或编造编码；分组维度必须存在于所选数据源；time_range.field 必须为可过滤的日期维度，start 和 end 不得为空。请修正后重新输出完整 JSON 对象。原始输出：" + lastOutput
	}
	if err = requireRequestedGrouping(question, validated); err != nil {
		return nil, err
	}
	var reusable *models.BiQuery
	if recordContext.RecordID == 0 {
		reusable, err = c.findReusableQueryRecord(ctx, scope, validated)
		if err != nil {
			return nil, errorsx.WrapInternal(err, "检查重复问数失败")
		}
	}
	executed = true
	var result bi.QueryResult
	if reusable != nil {
		if err = c.biSourceCase.requireLiveScope(ctx, scope); err != nil {
			return nil, err
		}
		// 审批恢复后模型常会重复发起同参问数，直接复用窗口内的成功结果，避免重复执行。
		if err = json.Unmarshal([]byte(reusable.ResultSnapshot), &result); err != nil {
			return nil, errorsx.Internal("读取重复问数结果失败").WithCause(err)
		}
		result.QueryRecordID = reusable.ID
	} else {
		result, err = c.execute(ctx, scope, validated, recordContext)
		if err != nil {
			return nil, err
		}
	}
	// 保留符合真实结果结构的图型建议，无分组时仍允许仪表图。
	if len(validated.Dimensions) == 0 {
		fallback = "metric"
	}
	if _, err = validateCardChart(output.ChartType, "", validated, result); err != nil {
		output.ChartType = fallback
	}
	if reusable == nil && recordContext.ChartType != output.ChartType {
		if err = c.updateQueryChartType(ctx, scope, result.QueryRecordID, output.ChartType); err != nil {
			return nil, errorsx.WrapInternal(err, "保存 BI 问数图表类型失败")
		}
	}
	return &adminv1.AskBiQueryResponse{
		Query:     toProtoQuerySpec(validated),
		Result:    toProtoQueryResult(result),
		ChartType: output.ChartType,
		Title:     output.Title,
	}, nil
}

// clarifyAskMetric 校验候选指标及数据源访问权，不运行查询并要求用户选择口径。
func (c *BiQueryCase) clarifyAskMetric(ctx context.Context, scope bi.Scope, descriptors []bi.SourceDescriptor, candidate *dto.AskMetricClarification) error {
	if len(candidate.MeasureCodes) < 2 || len(candidate.MeasureCodes) > 4 {
		return errorsx.InvalidArgument("BI 问数的候选指标数量无效")
	}
	index := slices.IndexFunc(descriptors, func(source bi.SourceDescriptor) bool { return source.Code == candidate.SourceCode })
	if index < 0 {
		return errorsx.InvalidArgument("BI 问数的候选数据源不可用")
	}
	source := descriptors[index]
	clarification := dto.AiMetricClarification{SourceCode: source.Code, SourceName: source.Name}
	spec := bi.QuerySpec{SourceCode: source.Code, Limit: 1}
	seen := make(map[string]bool, len(candidate.MeasureCodes))
	for _, code := range candidate.MeasureCodes {
		if seen[code] {
			return errorsx.InvalidArgument("BI 问数的候选指标重复")
		}
		seen[code] = true
		index = slices.IndexFunc(source.Measures, func(metric bi.MeasureDescriptor) bool { return metric.Code == code })
		if index < 0 {
			return errorsx.InvalidArgument("BI 问数的候选指标不可用")
		}
		metric := source.Measures[index]
		clarification.Options = append(clarification.Options, dto.AiMetricOption{Code: metric.Code, Name: metric.Name, Unit: metric.Unit})
		spec.Measures = append(spec.Measures, bi.MeasureSpec{Code: code})
	}
	if _, err := c.biSourceCase.compile(ctx, scope, spec); err != nil {
		return err
	}
	return middleware.WithToolErrorDetails(
		errorsx.InvalidArgument("请选择要查询的指标口径"),
		"The question needs a metric choice. Ask the user to choose one of the listed options before running the query again.",
		map[string]any{"bi_metric_clarification": clarification},
	)
}

// findReusableQueryRecord 仅复用同一访问范围和查询计划的成功智能问数记录，排除普通预览与仪表盘执行。
func (c *BiQueryCase) findReusableQueryRecord(ctx context.Context, scope bi.Scope, spec bi.QuerySpec) (*models.BiQuery, error) {
	execution, err := c.biSourceCase.compile(ctx, scope, spec)
	if err != nil {
		return nil, err
	}
	hash := execution.Hash
	if hash == "" {
		return nil, nil
	}
	query := c.biQueryRepo.Query(ctx).BiQuery
	since := time.Now().Add(-biDuplicateQueryWindow)
	opts := []repository.QueryOption{
		repository.Where(query.TenantID.Eq(scope.TenantID), query.UserID.Eq(scope.UserID), query.ProjectID.Eq(scope.ProjectID),
			query.QueryHash.Eq(hash), query.Status.Eq(int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS)), query.Question.Neq(""), query.Kind.Eq(dto.QueryKindAsk), query.CreatedAt.Gt(since)),
		repository.Order(query.ID.Desc()),
	}
	if key := projectScopeKey(scope); key != "" {
		opts = append(opts, queryProjectScopeOption(key))
	}
	var record *models.BiQuery
	record, err = c.biQueryRepo.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return record, nil
}

// execute 执行语义查询，保留配置源的数据库排序，并将成功或失败统一写入查询记录。
func (c *BiQueryCase) execute(ctx context.Context, scope bi.Scope, spec bi.QuerySpec, recordContext *dto.BiQueryRecordContext) (result bi.QueryResult, err error) {
	startedAt := time.Now()
	if recordContext == nil {
		recordContext = &dto.BiQueryRecordContext{}
	}
	if recordContext.StartedAt.IsZero() {
		recordContext.StartedAt = startedAt
	}
	defer func() {
		result.QueryRecordID = c.recordQuery(ctx, scope, spec, result, err, recordContext)
		if err == nil && result.QueryRecordID == 0 {
			err = errorsx.Internal("保存查询结果记录失败，请重试")
		}
	}()
	queryCtx, cancel := context.WithTimeout(ctx, biQueryTimeout)
	defer cancel()
	if recordContext.Execution == nil {
		recordContext.Execution, err = c.biSourceCase.compile(ctx, scope, spec)
		if err != nil {
			return bi.QueryResult{}, err
		}
	}
	if recordContext.Preview == nil {
		if err = c.biSourceCase.checkExecution(ctx, scope, spec, recordContext.Execution); err != nil {
			return bi.QueryResult{}, err
		}
	}
	result, err = c.biSourceCase.executeDefinition(queryCtx, scope, spec, recordContext.Execution, recordContext.RangeDays, startedAt)
	if err != nil {
		return bi.QueryResult{}, errorsx.WrapInternal(err, "执行 BI 查询失败")
	}
	if recordContext.Preview == nil {
		if err = c.biSourceCase.checkExecution(ctx, scope, spec, recordContext.Execution); err != nil {
			return bi.QueryResult{}, err
		}
	}
	if len(result.Columns) != len(recordContext.Execution.Columns) {
		return bi.QueryResult{}, errorsx.InvalidArgument("查询结果字段与指标定义不一致")
	}
	for index, column := range recordContext.Execution.Columns {
		if result.Columns[index].Code != column.Code {
			return bi.QueryResult{}, errorsx.InvalidArgument("查询结果字段与指标定义不一致")
		}
	}
	result.Columns = recordContext.Execution.Columns
	result.QueriedAt = startedAt.Format(time.RFC3339Nano)
	if recordContext.Execution.Kind == "adapter" {
		result = applyResultOrders(result, spec.Orders, recordContext.Execution.Limit)
	}
	if queryResultBytes(result) > biMaxResultBytes {
		return bi.QueryResult{}, errorsx.InvalidArgument("BI 查询结果超过大小限制，请缩小查询范围")
	}
	result.ElapsedMS = time.Since(startedAt).Milliseconds()
	return result, nil
}

// cardSourceRecord 校验原始问数记录及其查询范围，供卡片复用经过验证的执行定义。
func (c *BiQueryCase) cardSourceRecord(ctx context.Context, scope bi.Scope, id int64, spec bi.QuerySpec) (*models.BiQuery, bool, error) {
	record, err := c.findOwnedAskRecord(ctx, scope, id)
	if err != nil {
		return nil, false, err
	}
	if !biQuerySpecMatches(record.QueryJSON, spec) {
		return nil, false, errorsx.InvalidArgument("查询条件已变化，请重新问数后保存卡片")
	}
	var execution *dto.CardExecution
	execution, err = decodeExecution(record.ExecutionJSON)
	if err != nil {
		return nil, false, err
	}
	if execution.AllTenants {
		scope.AllTenants = true
		if err = c.biSourceCase.requireLiveScope(ctx, scope); err != nil {
			return nil, false, err
		}
	}
	return record, scope.AllTenants, nil
}

// findOwnedAskRecord 只读取本人当前租户和项目下成功的问数及其派生记录。
func (c *BiQueryCase) findOwnedAskRecord(ctx context.Context, scope bi.Scope, id int64) (*models.BiQuery, error) {
	query := c.biQueryRepo.Query(ctx).BiQuery
	opts := []repository.QueryOption{repository.Where(query.ID.Eq(id), query.TenantID.Eq(scope.TenantID), query.UserID.Eq(scope.UserID), query.ProjectID.Eq(scope.ProjectID), query.Status.Eq(int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS)), query.Question.Neq(""), query.Kind.Eq(dto.QueryKindAsk))}
	if key := projectScopeKey(scope); key != "" {
		opts = append(opts, queryProjectScopeOption(key))
	}
	record, err := c.biQueryRepo.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.InvalidArgument("请选择当前账号和项目下成功的智能问数记录")
	}
	if err != nil {
		return nil, err
	}
	var metadata dto.BiQueryRecordMetadata
	if record.ContextJSON != "" {
		err = json.Unmarshal([]byte(record.ContextJSON), &metadata)
	}
	if err != nil || metadata.ProjectScope != projectScopeKey(scope) {
		return nil, errorsx.PermissionDenied("BI 执行项目范围不匹配")
	}
	return record, nil
}

// findRetryableAskRecord 只读取本人当前租户和项目下失败的问数记录。
func (c *BiQueryCase) findRetryableAskRecord(ctx context.Context, scope bi.Scope, id int64) (*models.BiQuery, error) {
	query := c.biQueryRepo.Query(ctx).BiQuery
	opts := []repository.QueryOption{repository.Where(
		query.ID.Eq(id),
		query.TenantID.Eq(scope.TenantID),
		query.UserID.Eq(scope.UserID),
		query.ProjectID.Eq(scope.ProjectID),
		query.Status.Eq(int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_FAILED)),
		query.Question.Neq(""),
		query.Kind.Eq(dto.QueryKindAsk),
	)}
	if key := projectScopeKey(scope); key != "" {
		opts = append(opts, queryProjectScopeOption(key))
	}
	record, err := c.biQueryRepo.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("智能问数记录不存在")
	}
	if err != nil {
		return nil, err
	}
	var metadata dto.BiQueryRecordMetadata
	if record.ContextJSON != "" {
		err = json.Unmarshal([]byte(record.ContextJSON), &metadata)
	}
	if err != nil || metadata.ProjectScope != projectScopeKey(scope) {
		return nil, errorsx.PermissionDenied("BI 执行项目范围不匹配")
	}
	return record, nil
}

// recordQuery 保存完整类型化结果，成功记录返回可供卡片引用的编号。
func (c *BiQueryCase) recordQuery(ctx context.Context, scope bi.Scope, spec bi.QuerySpec, result bi.QueryResult, queryErr error, recordContext *dto.BiQueryRecordContext) int64 {
	record := &models.BiQuery{
		TenantID: scope.TenantID, UserID: scope.UserID, ProjectID: scope.ProjectID, ExecutionJSON: "{}", ContextJSON: "{}",
		DashboardID: recordContext.DashboardID, DashboardVersion: recordContext.DashboardVersion, WidgetID: recordContext.WidgetID,
		SourceCode: spec.SourceCode, Question: recordContext.Question, Kind: recordContext.Kind, CardID: recordContext.CardID,
		Status: int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS), RowCount: int32(len(result.Rows)),
		ElapsedMs: time.Since(recordContext.StartedAt).Milliseconds(),
	}
	if result.Truncated {
		record.Truncated = 1
	}
	if record.Kind == 0 {
		switch {
		case record.Question != "":
			record.Kind = dto.QueryKindAsk
		case record.DashboardID > 0:
			record.Kind = dto.QueryKindDashboard
		case record.CardID > 0:
			record.Kind = dto.QueryKindCard
		default:
			record.Kind = dto.QueryKindPreview
		}
	}
	var err error
	if spec.SourceCode != "" {
		record.QueryJSON = biQuerySpecJSON(spec)
		record.QueryHash = biQueryHash(spec)
		if recordContext.Execution != nil {
			var encoded []byte
			encoded, err = json.Marshal(recordContext.Execution)
			if err != nil {
				log.Error("保存执行定义失败", "error", err)
				return 0
			}
			record.ExecutionJSON = string(encoded)
			record.QueryHash = recordContext.Execution.Hash
		}
		if recordContext.Preview != nil {
			var encoded []byte
			encoded, err = json.Marshal(recordContext.Preview)
			if err != nil {
				log.Error("保存预览上下文失败", "error", err)
				return 0
			}
			record.ContextJSON = string(encoded)
		}
	}
	if recordContext.Preview == nil && (recordContext.ChartType != "" || recordContext.ParentRecordID != 0 || len(scope.ProjectIDs) > 0) {
		var encoded []byte
		encoded, err = json.Marshal(dto.BiQueryRecordMetadata{ChartType: recordContext.ChartType, ParentRecordID: recordContext.ParentRecordID, ProjectScope: projectScopeKey(scope)})
		if err != nil {
			log.Error("保存问数图表类型失败", "error", err)
			return 0
		}
		record.ContextJSON = string(encoded)
	}
	if queryErr != nil {
		record.Status = int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_FAILED)
		errorMessage := []rune(queryErr.Error())
		record.ErrorMsg = string(errorMessage[:min(len(errorMessage), 500)])
	} else {
		var snapshot []byte
		snapshot, err = json.Marshal(result)
		if err != nil {
			log.Error("序列化 BI 查询结果快照失败", "error", err)
			return 0
		}
		record.ResultSnapshot = string(snapshot)
	}
	// 请求取消后仍需保存失败原因，同时限制留痕写入的最长等待时间。
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), biQueryTimeout)
	defer cancel()
	if recordContext.RecordID > 0 {
		record.ID = recordContext.RecordID
		query := c.biQueryRepo.Query(recordCtx).BiQuery
		opts := []repository.QueryOption{
			repository.Where(
				query.ID.Eq(record.ID),
				query.TenantID.Eq(scope.TenantID),
				query.UserID.Eq(scope.UserID),
				query.ProjectID.Eq(scope.ProjectID),
				query.Kind.Eq(dto.QueryKindAsk),
				query.Status.Eq(int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_FAILED)),
			),
			repository.Select(
				query.DashboardID,
				query.DashboardVersion,
				query.WidgetID,
				query.Kind,
				query.CardID,
				query.SourceCode,
				query.Question,
				query.QueryJSON,
				query.ExecutionJSON,
				query.ContextJSON,
				query.AppliedCardID,
				query.AppliedCardVersion,
				query.QueryHash,
				query.Status,
				query.RowCount,
				query.Truncated,
				query.ElapsedMs,
				query.ErrorMsg,
				query.ResultSnapshot,
			),
		}
		if key := projectScopeKey(scope); key != "" {
			opts = append(opts, queryProjectScopeOption(key))
		}
		if err = c.biQueryRepo.Update(recordCtx, record, opts...); err != nil {
			log.Error("更新 BI 查询记录失败", "error", err)
			return 0
		}
		return record.ID
	}
	if err = c.biQueryRepo.Create(recordCtx, record); err != nil {
		log.Error("写入 BI 查询记录失败", "error", err)
		return 0
	}
	return record.ID
}

// updateQueryChartType 条件更新成功智能问数记录的最终图表类型。
func (c *BiQueryCase) updateQueryChartType(ctx context.Context, scope bi.Scope, id int64, chartType string) error {
	if id <= 0 || chartType == "" {
		return nil
	}
	payload, err := json.Marshal(dto.BiQueryRecordMetadata{ChartType: chartType, ProjectScope: projectScopeKey(scope)})
	if err != nil {
		return err
	}
	query := c.biQueryRepo.Query(ctx).BiQuery
	record := &models.BiQuery{ContextJSON: string(payload)}
	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), biQueryTimeout)
	defer cancel()
	opts := []repository.QueryOption{repository.Where(
		query.ID.Eq(id),
		query.TenantID.Eq(scope.TenantID),
		query.UserID.Eq(scope.UserID),
		query.ProjectID.Eq(scope.ProjectID),
		query.Kind.Eq(dto.QueryKindAsk),
		query.Status.Eq(int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS)),
	), repository.Select(query.ContextJSON)}
	if key := projectScopeKey(scope); key != "" {
		opts = append(opts, queryProjectScopeOption(key))
	}
	return c.biQueryRepo.Update(updateCtx, record, opts...)
}

// scope 从认证信息和调用上下文构建可信的查询访问范围。
func (c *BiQueryCase) scope(ctx context.Context) (bi.Scope, error) {
	authInfo, err := c.currentAuth(ctx)
	if err != nil {
		return bi.Scope{}, err
	}
	var scope bi.Scope
	scope, err = queryScopeForAuth(authInfo)
	if err != nil {
		return bi.Scope{}, err
	}
	scope.Terminal = agent.TerminalFromContext(ctx)
	if scope.Terminal == "" {
		scope.Terminal = "admin"
	}
	return scope, nil
}

// validate 按可访问数据源的语义定义校验查询维度、指标和过滤条件。
func (c *BiQueryCase) validate(ctx context.Context, scope bi.Scope, spec bi.QuerySpec) (bi.QuerySpec, bi.SourceDescriptor, error) {
	if len(spec.Dimensions) > 2 || len(spec.Measures) == 0 || len(spec.Measures) > 5 || len(spec.Filters) > 10 || len(spec.Orders) > 2 {
		return bi.QuerySpec{}, bi.SourceDescriptor{}, errorsx.InvalidArgument("BI 查询维度、指标或过滤条件超出限制")
	}
	descriptors, err := c.biSourceCase.List(ctx, scope)
	if err != nil {
		return bi.QuerySpec{}, bi.SourceDescriptor{}, errorsx.WrapInternal(err, "查询 BI 数据源目录失败")
	}
	var descriptor bi.SourceDescriptor
	for _, item := range descriptors {
		if item.Code == spec.SourceCode {
			descriptor = item
			break
		}
	}
	if descriptor.Code == "" {
		return bi.QuerySpec{}, bi.SourceDescriptor{}, errorsx.ResourceNotFound("BI 数据源不存在")
	}
	spec, err = queryCompiler.ValidateSpec(descriptor, spec)
	if err != nil {
		return bi.QuerySpec{}, bi.SourceDescriptor{}, err
	}
	return spec, descriptor, nil
}

var (
	biMonthlyGrouping = regexp.MustCompile(`(?i)按(?:照)?(?:月份|月度|月)\s*(?:统计|分组|汇总|拆分|分布|列出)|` +
		`每(?:个)?月\s*(?:分别|有多少|新增了?多少)|月度\s*(?:趋势|分布|分组|汇总)|` +
		`\bmonthly\s+(?:breakdown|trend|grouping)\b|\b(?:group(?:ed)?|break\s+down|aggregate(?:d)?)\s+by\s+month\b`)
	biFirstLevelGrouping  = regexp.MustCompile(`(?i)(?:各|每个|按(?:照)?)(?:第)?(?:一|1)级(?:部门|组织)|(?:一|1)级(?:部门|组织)(?:分组|分布|汇总)|\b(?:group(?:ed)? by|by)\s+(?:level\s*1|first[- ]level)\s+(?:department|org)`)
	biSecondLevelGrouping = regexp.MustCompile(`(?i)(?:各|每个|按(?:照)?)(?:第)?(?:二|2)级(?:部门|组织)|(?:二|2)级(?:部门|组织)(?:分组|分布|汇总)|\b(?:group(?:ed)? by|by)\s+(?:level\s*2|second[- ]level)\s+(?:department|org)`)
)

// RefineBiQuery 保存一次人工调整后的问数结果，可作为独立的建卡来源。
func (c *BiQueryCase) RefineBiQuery(ctx context.Context, req *adminv1.RefineBiQueryRequest) (*adminv1.AskBiQueryResponse, error) {
	scope, err := c.scope(ctx)
	if err != nil {
		return nil, err
	}
	var parent *models.BiQuery
	parent, err = c.findOwnedAskRecord(ctx, scope, req.GetQueryRecordId())
	if err != nil {
		return nil, err
	}
	var spec bi.QuerySpec
	if err = json.Unmarshal([]byte(parent.QueryJSON), &spec); err != nil {
		return nil, errorsx.Internal("读取来源查询失败").WithCause(err)
	}
	spec.Dimensions = req.GetDimensions()
	spec.GroupingOptions = fromProtoGroupingOptions(req.GetGroupingOptions())
	spec.TimeRange = nil
	if date := req.GetTimeRange(); date != nil {
		spec.TimeRange = &bi.TimeRangeSpec{Field: date.GetField(), Start: date.GetStart(), End: date.GetEnd(), EndExclusive: date.GetEndExclusive()}
	}
	spec.Orders = slices.DeleteFunc(spec.Orders, func(order bi.OrderSpec) bool {
		return !slices.Contains(spec.Dimensions, order.Field) && !slices.ContainsFunc(spec.Measures, func(metric bi.MeasureSpec) bool { return metric.Code == order.Field })
	})
	for _, dimension := range spec.Dimensions {
		if !slices.ContainsFunc(spec.Orders, func(order bi.OrderSpec) bool { return order.Field == dimension }) && len(spec.Orders) < 2 {
			spec.Orders = append(spec.Orders, bi.OrderSpec{Field: dimension, Direction: "asc"})
		}
	}
	spec, _, err = c.validate(ctx, scope, spec)
	if err != nil {
		return nil, err
	}
	chartType := "bar"
	if len(spec.Dimensions) == 0 {
		chartType = "metric"
	} else if slices.ContainsFunc(spec.GroupingOptions, func(item bi.GroupingOption) bool { return item.TimeGrain != "" }) {
		chartType = "line"
	}
	var result bi.QueryResult
	result, err = c.execute(ctx, scope, spec, &dto.BiQueryRecordContext{Kind: dto.QueryKindAsk, Question: parent.Question, ParentRecordID: parent.ID, ChartType: chartType})
	if err != nil {
		return nil, err
	}
	return &adminv1.AskBiQueryResponse{Query: toProtoQuerySpec(spec), Result: toProtoQueryResult(result), ChartType: chartType}, nil
}

const (
	biAskToolName     = "bi_admin_v1_bi_query_service_ask_bi_query"
	biRefineToolName  = "bi_admin_v1_bi_query_service_refine_bi_query"
	biChatPreviewRows = 6
)

// init 按问数及调整查询的真实执行结果注册 BI 展示规则。
func init() {
	for _, name := range []string{biAskToolName, biRefineToolName} {
		ai.RegisterResponseBlockRule(ai.ResponseBlockRule{
			ToolName:      name,
			IncludeErrors: true,
			Build:         buildBiCardGuideBlocks,
		})
	}
}

// retryableValidateError 判断校验错误是否属于模型可自行修正的编码类错误。
func retryableValidateError(err error) bool {
	var structuredErr *kratosErrors.Error
	if !kratosErrors.As(err, &structuredErr) {
		return false
	}
	switch structuredErr.Metadata[errorsx.METADATA_KEY_MESSAGE_KEY] {
	case "bi.query.error.dimension_missing", "bi.query.error.measure_unavailable",
		"bi.query.error.filter_field_unavailable", "bi.query.error.time_range_invalid", "legacy.error.19e303eaf75621aa":
		return true
	}
	return false
}

// ConfigureProjectAccess 在模块装配时接入平台统一的实时项目授权计算。
func ConfigureProjectAccess(query *BiQueryCase, records *BiQueryRecordCase, sources *BiSourceCase, loader func(context.Context) (map[int64][]int64, error)) {
	query.projectScopeLoader = loader
	records.projectScopeLoader = loader
	sources.projectScopeLoader = loader
}

// toSourceDescriptor 将领域层数据源字段描述（维度、度量、行数上限）转换为接口响应结构。
func toSourceDescriptor(value bi.SourceDescriptor) *adminv1.BiSourceDescriptor {
	dimensions := make([]*adminv1.BiFieldDescriptor, 0, len(value.Dimensions))
	for _, item := range value.Dimensions {
		dimensions = append(dimensions, &adminv1.BiFieldDescriptor{Code: item.Code, Name: item.Name, Type: string(item.Type), Filterable: item.Filterable, TimeGrains: item.TimeGrains, HierarchyLevels: item.HierarchyLevels})
	}
	measures := make([]*adminv1.BiMeasureDescriptor, 0, len(value.Measures))
	for _, item := range value.Measures {
		measures = append(measures, &adminv1.BiMeasureDescriptor{Code: item.Code, Name: item.Name, Type: string(item.Type), Unit: item.Unit, Revision: item.Revision})
	}
	return &adminv1.BiSourceDescriptor{Code: value.Code, Name: value.Name, Description: value.Description, Version: value.Version, Dimensions: dimensions, Measures: measures, MaxRows: value.MaxRows, ReportTimezone: value.ReportTimezone}
}

// fromProtoQuerySpec 将接口请求中的查询规格转换为领域查询对象，供执行器校验和下推执行。
func fromProtoQuerySpec(value *adminv1.BiQuerySpec) bi.QuerySpec {
	measures := make([]bi.MeasureSpec, 0, len(value.GetMeasures()))
	for _, item := range value.GetMeasures() {
		measures = append(measures, bi.MeasureSpec{Code: item.GetCode()})
	}
	filters := make([]bi.FilterSpec, 0, len(value.GetFilters()))
	for _, item := range value.GetFilters() {
		filters = append(filters, bi.FilterSpec{Field: item.GetField(), Operator: item.GetOperator(), Values: item.GetValues()})
	}
	orders := make([]bi.OrderSpec, 0, len(value.GetOrders()))
	for _, item := range value.GetOrders() {
		orders = append(orders, bi.OrderSpec{Field: item.GetField(), Direction: item.GetDirection()})
	}
	var timeRange *bi.TimeRangeSpec
	if item := value.GetTimeRange(); item != nil {
		timeRange = &bi.TimeRangeSpec{Field: item.GetField(), Start: item.GetStart(), End: item.GetEnd(), EndExclusive: item.GetEndExclusive()}
	}
	return bi.QuerySpec{SourceCode: value.GetSourceCode(), Dimensions: value.GetDimensions(), Measures: measures, Filters: filters, TimeRange: timeRange, Orders: orders, Limit: value.GetLimit(), GroupingOptions: fromProtoGroupingOptions(value.GetGroupingOptions())}
}

// toProtoQuerySpec 将领域查询对象转换回接口结构，用于查询记录详情回显原始查询条件。
func toProtoQuerySpec(value bi.QuerySpec) *adminv1.BiQuerySpec {
	return &adminv1.BiQuerySpec{SourceCode: value.SourceCode, Dimensions: value.Dimensions, Measures: toProtoMeasuresFromSpec(value.Measures), Filters: toProtoFiltersFromSpec(value.Filters), TimeRange: toProtoTimeRange(value.TimeRange), Orders: toProtoOrdersFromSpec(value.Orders), Limit: value.Limit, GroupingOptions: toProtoGroupingOptions(value.GroupingOptions)}
}

// toProtoMeasures 将 AI 问数解析出的度量列表转换为接口查询规格。
func toProtoMeasures(value []dto.AskMeasure) []*adminv1.BiMeasureSpec {
	items := make([]*adminv1.BiMeasureSpec, 0, len(value))
	for _, item := range value {
		items = append(items, &adminv1.BiMeasureSpec{Code: item.Code})
	}
	return items
}

// toProtoFilters 将 AI 问数解析出的筛选条件转换为接口查询规格。
func toProtoFilters(value []dto.AskFilter) []*adminv1.BiFilterSpec {
	items := make([]*adminv1.BiFilterSpec, 0, len(value))
	for _, item := range value {
		items = append(items, &adminv1.BiFilterSpec{Field: item.Field, Operator: item.Operator, Values: item.Values})
	}
	return items
}

// toProtoAskTimeRange 将 AI 问数解析出的时间范围转换为接口查询规格，未解析到时间条件时返回空。
func toProtoAskTimeRange(value *dto.AskTimeRange) *adminv1.BiTimeRangeSpec {
	if value == nil {
		return nil
	}
	return &adminv1.BiTimeRangeSpec{Field: value.Field, Start: value.Start, End: value.End, EndExclusive: value.EndExclusive}
}

// toProtoOrders 将 AI 问数解析出的排序要求转换为接口查询规格。
func toProtoOrders(value []dto.AskOrder) []*adminv1.BiOrderSpec {
	items := make([]*adminv1.BiOrderSpec, 0, len(value))
	for _, item := range value {
		items = append(items, &adminv1.BiOrderSpec{Field: item.Field, Direction: item.Direction})
	}
	return items
}

// toProtoMeasuresFromSpec 将领域度量规格转换为接口结构，用于查询记录回显。
func toProtoMeasuresFromSpec(value []bi.MeasureSpec) []*adminv1.BiMeasureSpec {
	items := make([]*adminv1.BiMeasureSpec, 0, len(value))
	for _, item := range value {
		items = append(items, &adminv1.BiMeasureSpec{Code: item.Code})
	}
	return items
}

// toProtoFiltersFromSpec 将领域筛选规格转换为接口结构，用于查询记录回显。
func toProtoFiltersFromSpec(value []bi.FilterSpec) []*adminv1.BiFilterSpec {
	items := make([]*adminv1.BiFilterSpec, 0, len(value))
	for _, item := range value {
		items = append(items, &adminv1.BiFilterSpec{Field: item.Field, Operator: item.Operator, Values: item.Values})
	}
	return items
}

// toProtoTimeRange 将领域时间范围规格转换为接口结构，无时间条件时返回空。
func toProtoTimeRange(value *bi.TimeRangeSpec) *adminv1.BiTimeRangeSpec {
	if value == nil {
		return nil
	}
	return &adminv1.BiTimeRangeSpec{Field: value.Field, Start: value.Start, End: value.End, EndExclusive: value.EndExclusive}
}

// toProtoOrdersFromSpec 将领域排序规格转换为接口结构，用于查询记录回显。
func toProtoOrdersFromSpec(value []bi.OrderSpec) []*adminv1.BiOrderSpec {
	items := make([]*adminv1.BiOrderSpec, 0, len(value))
	for _, item := range value {
		items = append(items, &adminv1.BiOrderSpec{Field: item.Field, Direction: item.Direction})
	}
	return items
}

// toProtoQueryResult 将类型化结果和来源记录编号转换为接口响应。
func toProtoQueryResult(value bi.QueryResult) *adminv1.BiQueryResult {
	columns := make([]*adminv1.BiResultColumn, 0, len(value.Columns))
	for _, item := range value.Columns {
		columns = append(columns, &adminv1.BiResultColumn{Code: item.Code, Name: item.Name, Type: string(item.Type), Role: item.Role, Unit: item.Unit, Revision: item.Revision})
	}
	rows := make([]*adminv1.BiResultRow, 0, len(value.Rows))
	for _, item := range value.Rows {
		rows = append(rows, &adminv1.BiResultRow{Values: item})
	}
	return &adminv1.BiQueryResult{Columns: columns, Rows: rows, Truncated: value.Truncated, ElapsedMs: value.ElapsedMS, QueryRecordId: value.QueryRecordID, QueriedAt: value.QueriedAt}
}

// currentProjectAuth 使用实时授权替换认证快照中的项目集合，不修改共享认证对象。
func currentProjectAuth(ctx context.Context, baseCase *biz.BaseCase, loader func(context.Context) (map[int64][]int64, error)) (*authData.UserTokenPayload, error) {
	authInfo, err := baseCase.GetAuthInfo(ctx)
	if err != nil || loader == nil {
		return authInfo, err
	}
	var tenants map[int64][]int64
	tenants, err = loader(ctx)
	if err != nil {
		return nil, err
	}
	current := *authInfo
	current.TenantProjects = []authData.TenantProjectScope{{TenantId: current.TenantId, ProjectId: tenants[current.TenantId]}}
	return &current, nil
}

// queryScopeForAuth 将登录租户及其完整项目授权转换为查询范围。
func queryScopeForAuth(authInfo *authData.UserTokenPayload) (bi.Scope, error) {
	scope := bi.Scope{TenantID: authInfo.TenantId, UserID: authInfo.UserId}
	if hasAllProjectsScope(authInfo) {
		scope.AllTenants = authInfo.TenantCode == databaseGorm.DefaultTenantCode
		return scope, nil
	}
	projects := allowedProjectIDs(authInfo)
	switch len(projects) {
	case 0:
		return bi.Scope{}, errorsx.PermissionDenied("当前用户没有可用项目范围")
	case 1:
		scope.ProjectID = projects[0]
	default:
		slices.Sort(projects)
		scope.ProjectIDs = projects
	}
	return scope, nil
}

// projectIDForAuth 保留卡片和仪表盘明确的单项目或整租户归属。
func projectIDForAuth(authInfo *authData.UserTokenPayload) (int64, error) {
	scope, err := queryScopeForAuth(authInfo)
	if err != nil {
		return 0, err
	}
	if len(scope.ProjectIDs) > 0 {
		return 0, errorsx.PermissionDenied("当前用户拥有多个项目范围，请选择单个项目后查询 BI")
	}
	return scope.ProjectID, nil
}

// projectScopeKey 将排序后的有限多项目集合保存为稳定标识。
func projectScopeKey(scope bi.Scope) string {
	if len(scope.ProjectIDs) == 0 {
		return ""
	}
	return fmt.Sprint(scope.ProjectIDs)
}

// queryProjectScopeOption 对历史快照的受信范围做数据库等值过滤，分页和总数采用同一条件。
func queryProjectScopeOption(key string) repository.QueryOption {
	return repository.Where(gen.Cond(datatypes.JSONQuery("context_json").Equals(key, "project_scope"))...)
}

// queryResultBytes 计算结果体积，避免 Adapter 返回过大的内存结果。
func queryResultBytes(result bi.QueryResult) int {
	size := 0
	for _, column := range result.Columns {
		size += len(column.Code) + len(column.Name) + len(column.Type)
	}
	for _, row := range result.Rows {
		for _, value := range row {
			size += len(value)
		}
	}
	return size
}

// applyResultOrders 对结果排序并统一裁剪，即使未指定排序也保持查询行数上限。
// shortcut: 外部 Adapter 可能先限制再排序，需在 Adapter 内下推排序才能保证严格 Top-N。
func applyResultOrders(result bi.QueryResult, orders []bi.OrderSpec, limit int32) bi.QueryResult {
	if len(result.Rows) == 0 {
		return result
	}
	columnIndexes := make(map[string]int, len(result.Columns))
	for index, column := range result.Columns {
		columnIndexes[column.Code] = index
	}
	orderable := true
	for _, order := range orders {
		if _, ok := columnIndexes[order.Field]; !ok {
			orderable = false
			break
		}
	}
	if orderable && len(orders) > 0 {
		sort.SliceStable(result.Rows, func(left, right int) bool {
			for _, order := range orders {
				index := columnIndexes[order.Field]
				comparison := compareResultValues(result.Rows[left][index], result.Rows[right][index])
				if comparison == 0 {
					continue
				}
				if order.Direction == "desc" {
					return comparison > 0
				}
				return comparison < 0
			}
			return false
		})
	}
	if limit > 0 && int32(len(result.Rows)) > limit {
		result.Rows = result.Rows[:limit]
		result.Truncated = true
	}
	return result
}

// compareResultValues 比较结果单元格值：两侧都能解析为数字时按数值比较，否则退回字符串比较，
// 保证数值列排序符合数值语义而非字典序。
func compareResultValues(left, right string) int {
	leftNumber, leftErr := strconv.ParseFloat(left, 64)
	rightNumber, rightErr := strconv.ParseFloat(right, 64)
	if leftErr == nil && rightErr == nil {
		switch {
		case leftNumber < rightNumber:
			return -1
		case leftNumber > rightNumber:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(left, right)
}

// biQuerySpecJSON 序列化查询计划，作为记录留痕与哈希计算的统一输入。
func biQuerySpecJSON(spec bi.QuerySpec) string {
	payload, err := json.Marshal(spec)
	if err != nil {
		log.Error("序列化 BI 查询计划失败", "error", err)
		return ""
	}
	return string(payload)
}

// biQueryHash 计算查询计划的稳定哈希，用于识别重复问数。
func biQueryHash(spec bi.QuerySpec) string {
	payload := biQuerySpecJSON(spec)
	if payload == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(payload))
	return fmt.Sprintf("%x", digest[:])
}

// resolveRelativeTime 解析年初和 now 相对表达式，保留时刻对应的时区偏移。
func resolveRelativeTime(value string, now time.Time) (time.Time, bool, error) {
	text := strings.TrimSpace(value)
	if strings.EqualFold(text, "start_of_year") {
		return time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, now.Location()), true, nil
	}
	if !strings.HasPrefix(strings.ToLower(text), "now") {
		return time.Time{}, false, nil
	}
	offset := strings.ToLower(strings.TrimSpace(text[3:]))
	if offset == "" {
		return now, true, nil
	}
	if len(offset) < 3 || offset[0] != '-' {
		return time.Time{}, false, errorsx.WithMessageKey(errorsx.InvalidArgument("BI 时间范围表达式无效: "+value), "bi.query.error.time_range_invalid", map[string]string{"Value": value})
	}
	amount, err := strconv.Atoi(offset[1 : len(offset)-1])
	if err != nil {
		return time.Time{}, false, errorsx.WithMessageKey(errorsx.InvalidArgument("BI 时间范围表达式无效: "+value), "bi.query.error.time_range_invalid", map[string]string{"Value": value})
	}
	switch offset[len(offset)-1] {
	case 'd':
		return now.AddDate(0, 0, -amount), true, nil
	case 'w':
		return now.AddDate(0, 0, -7*amount), true, nil
	case 'm':
		return now.AddDate(0, -amount, 0), true, nil
	case 'h':
		return now.Add(-time.Duration(amount) * time.Hour), true, nil
	default:
		return time.Time{}, false, errorsx.WithMessageKey(errorsx.InvalidArgument("BI 时间范围表达式无效: "+value), "bi.query.error.time_range_invalid", map[string]string{"Value": value})
	}
}

// biQuerySpecMatches 比较规范化语义，避免 nil 与空集合造成查询来源误判。
func biQuerySpecMatches(raw string, spec bi.QuerySpec) bool {
	var stored bi.QuerySpec
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return false
	}
	return queryCompiler.SpecHash(stored) == queryCompiler.SpecHash(spec)
}

// requireRequestedGrouping 拒绝明确要求月度或部门层级时返回原始字段的查询计划。
func requireRequestedGrouping(question string, spec bi.QuerySpec) error {
	if biMonthlyGrouping.MatchString(question) && !slices.ContainsFunc(spec.GroupingOptions, func(item bi.GroupingOption) bool { return item.TimeGrain == "month" }) {
		return errorsx.InvalidArgument("问题要求按月汇总，请选择支持月度分组的日期维度")
	}
	for _, requested := range []struct {
		pattern *regexp.Regexp
		level   int32
	}{{biFirstLevelGrouping, 1}, {biSecondLevelGrouping, 2}} {
		if requested.pattern.MatchString(strings.ReplaceAll(question, " ", "")) || requested.pattern.MatchString(question) {
			if !slices.ContainsFunc(spec.GroupingOptions, func(item bi.GroupingOption) bool { return item.HierarchyLevel == requested.level }) {
				return errorsx.InvalidArgument("问题要求按指定部门层级汇总，请检查数据源的部门层级配置")
			}
		}
	}
	return nil
}

// fromProtoGroupingOptions 从接口请求读取日期粒度及层级。
func fromProtoGroupingOptions(items []*adminv1.BiGroupingOption) []bi.GroupingOption {
	options := make([]bi.GroupingOption, 0, len(items))
	for _, item := range items {
		options = append(options, bi.GroupingOption{Field: item.GetField(), TimeGrain: item.GetTimeGrain(), HierarchyLevel: item.GetHierarchyLevel()})
	}
	return options
}

// toProtoGroupingOptions 转换用于接口回显的分组参数。
func toProtoGroupingOptions(items []bi.GroupingOption) []*adminv1.BiGroupingOption {
	options := make([]*adminv1.BiGroupingOption, 0, len(items))
	for _, item := range items {
		options = append(options, &adminv1.BiGroupingOption{Field: item.Field, TimeGrain: item.TimeGrain, HierarchyLevel: item.HierarchyLevel})
	}
	return options
}

// buildBiCardGuideBlocks 将真实问数记录、经校验的澄清或权限结果转成对话展示块。
func buildBiCardGuideBlocks(tool agent.ToolUsage) []map[string]any {
	if tool.Status == "error" {
		return buildBiAskFailureBlocks(tool)
	}
	var output adminv1.AskBiQueryResponse
	if err := json.Unmarshal([]byte(tool.Output), &output); err != nil || output.GetQuery() == nil || output.GetResult().GetQueryRecordId() <= 0 {
		return nil
	}
	result := output.GetResult()
	if len(result.GetRows()) == 0 {
		return []map[string]any{{
			"type":     "bi_query_empty",
			"question": biAskQuestion(tool.Input),
			"query":    output.GetQuery(),
			"columns":  result.GetColumns(),
		}}
	}
	return []map[string]any{{
		"type":            "bi_query_result",
		"query_record_id": result.GetQueryRecordId(),
		"query":           output.GetQuery(),
		"default_name":    output.GetTitle(),
		"chart_type":      output.GetChartType(),
		"columns":         result.GetColumns(),
		"rows":            result.GetRows()[:min(len(result.GetRows()), biChatPreviewRows)],
		"row_count":       len(result.GetRows()),
		"truncated":       result.GetTruncated(),
	}}
}

// buildBiAskFailureBlocks 只接受服务端产生的权限原因和可信澄清选项。
func buildBiAskFailureBlocks(tool agent.ToolUsage) []map[string]any {
	var failure struct {
		Reason  string `json:"reason"`
		Details struct {
			Clarification *dto.AiMetricClarification `json:"bi_metric_clarification"`
		} `json:"details"`
	}
	if err := json.Unmarshal([]byte(tool.Output), &failure); err != nil {
		return nil
	}
	if failure.Reason == errorsx.ReasonPermissionDenied {
		return []map[string]any{{"type": "bi_permission_denied", "code": failure.Reason}}
	}
	if clarification := failure.Details.Clarification; clarification != nil {
		return []map[string]any{{
			"type":        "bi_query_clarification",
			"question":    biAskQuestion(tool.Input),
			"source_code": clarification.SourceCode,
			"source_name": clarification.SourceName,
			"options":     clarification.Options,
		}}
	}
	return nil
}

// biAskQuestion 从已校验的工具参数提取原问题供用户编辑。
func biAskQuestion(input string) string {
	var request adminv1.AskBiQueryRequest
	if err := json.Unmarshal([]byte(input), &request); err != nil {
		return ""
	}
	return request.GetQuestion()
}
