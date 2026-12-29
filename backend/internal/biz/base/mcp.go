package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/log"
	kratosHTTP "github.com/go-kratos/kratos/v3/transport/http"
	openapi_v3 "github.com/google/gnostic/openapiv3"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	agentmiddleware "github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	admindata "github.com/liujitcn/kratos-admin/backend/internal/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-core/biz"
	_const "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-core/resource/i18n"
	"github.com/liujitcn/kratos-core/server/middleware"
	"github.com/liujitcn/kratos-kit/auth"
	"github.com/liujitcn/kratos-kit/auth/authz/engine"
	mcpserver "github.com/liujitcn/kratos-kit/transport/mcp"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	mcpDefaultEndpointPath = "/mcp"
	mcpTerminalHeader      = "X-Admin-Mcp-Terminal"
)

type mcpTerminalContextKey struct{}

// McpCase 处理 MCP 公共业务。
type McpCase struct {
	*biz.BaseCase
	http.Handler

	baseAPIRepo *data.BaseAPIRepository
	authorizer  engine.Engine
	catalog     *i18n.I18n
	handlerPath string
}

// NewMcpCase 创建 MCP 业务实例。
func NewMcpCase(baseCase *biz.BaseCase, baseAPIRepo *data.BaseAPIRepository, authorizer engine.Engine, catalog *i18n.I18n) (*McpCase, error) {
	h := &McpCase{
		BaseCase:    baseCase,
		baseAPIRepo: baseAPIRepo,
		authorizer:  authorizer,
		catalog:     catalog,
	}
	cfg := baseCase.GetConfig()
	// 未启用 HTTP 服务时，不创建 MCP HTTP 处理器。
	if cfg == nil || cfg.Server == nil || cfg.Server.Http == nil {
		return h, nil
	}

	h.handlerPath = mcpDefaultEndpointPath
	if cfg.Server.Mcp != nil && cfg.Server.Mcp.GetPath() != "" {
		h.handlerPath = cfg.Server.Mcp.GetPath()
	}
	return h, nil
}

// RegisterMCP 将 MCP 过滤器和 HTTP 处理器绑定到宿主服务。
func (h *McpCase) RegisterMCP(mcpSrv *mcpserver.Server) {
	if h == nil || mcpSrv == nil {
		return
	}
	hooks := mcpSrv.MCPServer().GetHooks()
	if hooks == nil {
		hooks = &server.Hooks{}
		server.WithHooks(hooks)(mcpSrv.MCPServer())
	}
	hooks.AddAfterListTools(h.filterToolList)
	mcpSrv.MCPServer().Use(h.filterToolCall)
	handler, err := mcpSrv.HTTPHandler()
	if err != nil {
		panic(fmt.Sprintf("创建 MCP HTTP 处理器失败: %v", err))
	}
	h.Handler = handler
}

// HandleMcp 处理 MCP Streamable HTTP 请求。
func (h *McpCase) HandleMcp(ctx context.Context, req *basev1.HandleMcpRequest) (*emptypb.Empty, error) {
	if h == nil || h.Handler == nil {
		return nil, errorsx.Internal("MCP服务未初始化")
	}
	terminal := req.GetTerminal()
	w, ok := kratosHTTP.ResponseWriterFromServerContext(ctx)
	if !ok || w == nil {
		return nil, errorsx.InvalidArgument("MCP请求仅支持HTTP访问")
	}
	var r *http.Request
	r, ok = kratosHTTP.RequestFromServerContext(ctx)
	if !ok || r == nil {
		return nil, errorsx.InvalidArgument("MCP请求仅支持HTTP访问")
	}
	// 保留 Kratos 中间件已注入的认证、租户和语言信息。
	ctx = agent.ContextWithTerminal(ctx, terminal)
	clonedRequest := r.Clone(context.WithValue(ctx, mcpTerminalContextKey{}, terminal))
	clonedRequest.Header = r.Header.Clone()
	clonedRequest.Header.Set(mcpTerminalHeader, terminal)
	urlCopy := *r.URL
	urlCopy.Path = h.handlerPath
	urlCopy.RawPath = ""
	clonedRequest.URL = &urlCopy
	h.Handler.ServeHTTP(w, clonedRequest)
	return &emptypb.Empty{}, nil
}

// ToolConfigs 查询当前终端允许暴露给 Agent 的工具配置。
func (h *McpCase) ToolConfigs(ctx context.Context, terminal string, names []string) (map[string]ai.ToolConfig, error) {
	result := make(map[string]ai.ToolConfig)
	if len(names) == 0 {
		return result, nil
	}
	filteredNames := make([]string, 0, len(names))
	for _, name := range names {
		if matchToolTerminal(terminal, name) {
			filteredNames = append(filteredNames, name)
		}
	}
	if len(filteredNames) == 0 {
		return result, nil
	}
	apis, err := admindata.LoadBaseAPICache(ctx, h.baseAPIRepo, h.Cache)
	if err != nil {
		return nil, err
	}
	return h.toolConfigs(ctx, terminal, filteredNames, apis)
}

// toolConfigs 基于同一元数据快照逐次校验当前主体权限，不跨用户缓存授权结果。
func (h *McpCase) toolConfigs(ctx context.Context, terminal string, filteredNames []string, apis map[string][]*models.BaseAPI) (map[string]ai.ToolConfig, error) {
	result := make(map[string]ai.ToolConfig, len(filteredNames))
	var list []*models.BaseAPI
	for _, name := range filteredNames {
		if matchToolTerminal(terminal, name) {
			list = append(list, apis[name]...)
		}
	}
	var err error
	totalByName := make(map[string]int, len(filteredNames))
	enabledByName := make(map[string]int, len(filteredNames))
	promptsByName := make(map[string][]string, len(filteredNames))
	for _, item := range list {
		totalByName[item.ToolName]++
		if !agentToolBlocked(item) && item.AgentStatus == _const.STATUS_STATUS_ENABLE && (terminal != "app" || agentToolReadOnly(item)) {
			err = h.authorizeToolCall(ctx, item)
			if err != nil {
				if errors.FromError(err).Code == http.StatusForbidden || errors.FromError(err).Code == http.StatusUnauthorized {
					continue
				}
				return nil, err
			}
			enabledByName[item.ToolName]++
		}
		if len(promptsByName[item.ToolName]) == 0 {
			promptsByName[item.ToolName] = parseToolPrompts(item.ToolPrompts)
		}
	}
	for _, name := range filteredNames {
		if totalByName[name] > 0 {
			result[name] = ai.ToolConfig{Enabled: totalByName[name] == enabledByName[name], Prompts: promptsByName[name]}
		}
	}
	return result, nil
}

// filterToolList 按当前服务关键字返回已注册工具。
func (h *McpCase) filterToolList(ctx context.Context, _ any, req *mcp.ListToolsRequest, result *mcp.ListToolsResult) {
	terminal := mcpTerminal(ctx, req.Header)
	result.Tools = h.filterMcpToolsByTerminal(terminal, result.Tools)
	err := h.applyMcpToolPrompts(ctx, result.Tools)
	if err != nil {
		log.Error(fmt.Sprintf("查询 MCP 工具提示词失败 err=%v", err))
	}
}

// filterMcpToolsByTerminal 按当前服务关键字筛选 MCP 工具。
func (h *McpCase) filterMcpToolsByTerminal(terminal string, values []mcp.Tool) []mcp.Tool {
	tools := make([]mcp.Tool, 0, len(values))
	for _, tool := range values {
		if !matchMcpToolPrefix(terminal, tool.Name) {
			continue
		}
		tools = append(tools, tool)
	}
	return tools
}

// applyMcpToolPrompts 使用 base_api.tool_prompts 覆盖 MCP 工具描述。
func (h *McpCase) applyMcpToolPrompts(ctx context.Context, tools []mcp.Tool) error {
	if h == nil || h.baseAPIRepo == nil || len(tools) == 0 {
		return nil
	}
	toolNames := make([]string, 0, len(tools))
	for _, tool := range tools {
		if tool.Name == "" {
			continue
		}
		toolNames = append(toolNames, tool.Name)
	}
	if len(toolNames) == 0 {
		return nil
	}
	apis, err := admindata.LoadBaseAPICache(ctx, h.baseAPIRepo, h.Cache)
	if err != nil {
		return err
	}
	var list []*models.BaseAPI
	for _, name := range toolNames {
		list = append(list, apis[name]...)
	}
	promptDescByName := make(map[string]string, len(list))
	for _, item := range list {
		if item.ToolName == "" || promptDescByName[item.ToolName] != "" {
			continue
		}
		promptDescByName[item.ToolName] = toolPromptsDescription(item.ToolPrompts)
	}
	for i := range tools {
		if promptDescByName[tools[i].Name] == "" {
			continue
		}
		tools[i].Description = promptDescByName[tools[i].Name]
	}
	return nil
}

// filterToolCall 在 mcp-go 执行链路中校验工具状态、终端、登录权限和只读限制。
func (h *McpCase) filterToolCall(next server.ToolHandlerFunc) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		baseAPI, err := h.findEnabledBaseAPI(ctx, req, req.Params.Name)
		if err != nil {
			log.Error(fmt.Sprintf("查询 MCP 工具状态失败 err=%v", err))
			return mcp.NewToolResultError(h.localizeMcpError(ctx, err)), nil
		}
		if baseAPI == nil {
			message := h.localizeMcpMessage(ctx, "system.mcp.tool_not_registered", map[string]any{"Name": req.Params.Name}, "MCP tool {{.Name}} is not registered.")
			return mcp.NewToolResultError(message), nil
		}
		if err = h.authorizeToolCall(ctx, baseAPI); err != nil {
			return mcp.NewToolResultError(h.localizeMcpError(ctx, err)), nil
		}
		if agentToolBlocked(baseAPI) || !agentToolReadOnly(baseAPI) {
			message := h.localizeMcpMessage(ctx, "system.mcp.tool.write_confirmation_required", nil, "写入操作须通过 AI 助手人工确认，执行类工具暂不开放")
			return mcp.NewToolResultError(message), nil
		}
		return next(ctx, req)
	}
}

// findEnabledBaseAPI 查询当前工具是否允许调用。
func (h *McpCase) findEnabledBaseAPI(ctx context.Context, req mcp.CallToolRequest, toolName string) (*models.BaseAPI, error) {
	if h == nil || h.baseAPIRepo == nil {
		return nil, errorsx.Internal("MCP权限仓储未初始化")
	}
	terminal := mcpTerminal(ctx, req.Header)
	if !matchMcpToolPrefix(terminal, toolName) {
		return nil, nil
	}
	query := h.baseAPIRepo.Query(ctx).BaseAPI
	opts := make([]repository.QueryOption, 0, 3)
	opts = append(opts, repository.Where(query.McpStatus.Eq(_const.STATUS_STATUS_ENABLE)))
	opts = append(opts, repository.Where(query.ToolName.Eq(toolName)))
	opts = append(opts, repository.Limit(1))
	list, err := h.baseAPIRepo.List(ctx, opts...)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// authorizeToolCall 按登录主体和会话用途重新校验工具权限。
func (h *McpCase) authorizeToolCall(ctx context.Context, api *models.BaseAPI) error {
	if sessionregistry.IsWechatMini(ctx) && !sessionregistry.WechatMiniAllowsOperation(api.Operation) {
		return errorsx.PermissionDenied("无权调用 MCP 工具")
	}
	if h.authorizer == nil {
		return errorsx.Internal("MCP鉴权引擎未初始化")
	}
	authInfo, err := auth.FromContext(ctx)
	if err != nil || authInfo == nil || authInfo.RoleCode == "" || authInfo.TenantCode == "" {
		return errorsx.Unauthenticated("MCP用户认证失败")
	}
	tenant := engine.Tenant(authInfo.TenantCode)
	authzCtx := engine.ContextWithAuthClaims(ctx, &engine.AuthClaims{Tenant: &tenant})
	var allowed bool
	allowed, err = h.authorizer.IsAuthorized(authzCtx, engine.Subject(authInfo.RoleCode), engine.Action(strings.ToUpper(api.Method)), engine.Resource(api.Operation), "")
	if err != nil {
		return errorsx.Internal("MCP工具权限校验失败").WithCause(err)
	}
	if !allowed {
		return errorsx.PermissionDenied("无权调用 MCP 工具")
	}
	return nil
}

// localizeMcpError 将 MCP 工具鉴权和状态错误按当前请求语言本地化。
func (h *McpCase) localizeMcpError(ctx context.Context, err error) string {
	if h.catalog == nil || h.catalog.Empty() {
		return "MCP tool execution failed. Check the service logs."
	}
	localized := i18n.LocalizeError(h.catalog, biz.LocaleFromContext(ctx), "zh-CN", err)
	structured := errors.FromError(localized)
	if structured == nil || structured.Message == "" {
		return h.localizeMcpMessage(ctx, "system.mcp.tool_check_failed", nil, "Could not verify MCP tool access. Check the service logs.")
	}
	return structured.Message
}

// localizeMcpMessage 从统一国际化目录读取 MCP 工具提示。
func (h *McpCase) localizeMcpMessage(ctx context.Context, key string, args map[string]any, fallback string) string {
	if h.catalog == nil || h.catalog.Empty() {
		return fallback
	}
	return h.catalog.Localize(biz.LocaleFromContext(ctx), "zh-CN", key, args, fallback)
}

// PrepareToolCall 在工具实际执行前重新校验 API 权限、租户和 Proto 参数。
func (h *McpCase) PrepareToolCall(ctx context.Context, terminal string, name string, arguments string) (string, bool, error) {
	if !matchToolTerminal(terminal, name) {
		return "", false, errorsx.PermissionDenied("工具不属于当前终端")
	}
	query := h.baseAPIRepo.Query(ctx).BaseAPI
	list, err := h.baseAPIRepo.List(ctx, repository.Where(query.ToolName.Eq(name)))
	if err != nil {
		return "", false, err
	}
	if len(list) == 0 {
		return "", false, errorsx.PermissionDenied("Agent工具未启用")
	}
	requiresApproval := false
	for _, item := range list {
		if agentToolBlocked(item) || item.AgentStatus != _const.STATUS_STATUS_ENABLE {
			return "", false, errorsx.PermissionDenied("Agent工具未启用或执行能力被禁止")
		}
		err = h.authorizeToolCall(ctx, item)
		if err != nil {
			return "", false, err
		}
		requiresApproval = requiresApproval || !agentToolReadOnly(item)
	}
	if terminal == "app" && requiresApproval {
		return "", false, errorsx.PermissionDenied("请在管理端确认业务写入操作")
	}
	var value string
	value, err = prepareAgentToolArguments(ctx, list[0].Operation, arguments)
	return value, requiresApproval, err
}

// agentSchemaTool 保留内置工具执行器，仅覆盖本次调用使用的有效输入契约。
type agentSchemaTool struct {
	tool.InvokableTool
	info *schema.ToolInfo
}

// Info 返回从 Proto 收紧后的工具输入契约。
func (t *agentSchemaTool) Info(context.Context) (*schema.ToolInfo, error) {
	return t.info, nil
}

// toolPromptsDescription 将多条工具提示词合并为运行时工具描述。
func toolPromptsDescription(value string) string {
	return strings.Join(parseToolPrompts(value), "\n")
}

// parseToolPrompts 解析工具提示词 JSON 并过滤空值。
func parseToolPrompts(value string) []string {
	if value == "" {
		return nil
	}
	var prompts []string
	err := json.Unmarshal([]byte(value), &prompts)
	if err != nil {
		return nil
	}
	values := make([]string, 0, len(prompts))
	for _, item := range prompts {
		if item != "" {
			values = append(values, item)
		}
	}
	return values
}

// matchMcpToolPrefix 判断工具名是否匹配当前终端。
func matchMcpToolPrefix(terminal, toolName string) bool {
	return matchToolTerminal(terminal, toolName)
}

// matchToolTerminal 按终端筛选工具，并允许两端复用 BI 语义问数。
func matchToolTerminal(terminal, toolName string) bool {
	if toolName == "" {
		return false
	}
	if terminal == "" {
		return true
	}
	switch toolName {
	case "bi_admin_v1_bi_query_service_ask_bi_query", "bi_admin_v1_bi_query_service_list_bi_sources", "bi_admin_v1_bi_query_service_preview_bi_query":
		return true
	}
	// 不携带任何终端标记的工具（如 Gotenberg/Xberg 等第三方 MCP 工具）视为两端通用
	if !strings.Contains(toolName, "_admin_") && !strings.Contains(toolName, "_app_") &&
		!strings.HasPrefix(toolName, "admin_") && !strings.HasPrefix(toolName, "app_") {
		return true
	}
	return strings.HasPrefix(toolName, "base_") ||
		strings.HasPrefix(toolName, terminal+"_") ||
		strings.Contains(toolName, "_"+terminal+"_")
}

// mcpTerminal 获取当前 MCP 请求的服务筛选关键字。
func mcpTerminal(ctx context.Context, header http.Header) string {
	if terminal := header.Get(mcpTerminalHeader); terminal != "" {
		return terminal
	}
	terminal, _ := ctx.Value(mcpTerminalContextKey{}).(string)
	return terminal
}

// prepareAgentToolArguments 补齐工具缺省分页参数，复用 HTTP/gRPC 的租户限制和 Proto 校验。
func prepareAgentToolArguments(ctx context.Context, operation string, arguments string) (string, error) {
	descriptor, err := agentToolRequestDescriptor(operation)
	if err != nil {
		return "", err
	}
	var messageType protoreflect.MessageType
	messageType, err = protoregistry.GlobalTypes.FindMessageByName(descriptor.FullName())
	if err != nil {
		return "", errorsx.Internal("工具请求契约不存在").WithCause(err)
	}
	request := messageType.New().Interface()
	raw := []byte(arguments)
	if err = protojson.Unmarshal(raw, request); err != nil {
		return "", agentmiddleware.WithToolArgumentError(errorsx.InvalidArgument("工具参数无效").WithCause(err))
	}
	// Proto 标量无法区分缺省和显式 0，只有原始请求中两种字段名都不存在时才补默认值。
	var supplied map[string]json.RawMessage
	for _, name := range []protoreflect.Name{"page_num", "page_size"} {
		field := descriptor.Fields().ByName(name)
		if field == nil || request.ProtoReflect().Has(field) {
			continue
		}
		number, ok := agentPageDefault(field)
		if !ok {
			continue
		}
		if supplied == nil {
			if err = json.Unmarshal(raw, &supplied); err != nil {
				return "", errorsx.InvalidArgument("工具参数无效").WithCause(err)
			}
		}
		_, hasProtoKey := supplied[string(name)]
		_, hasJSONKey := supplied[field.JSONName()]
		if !hasProtoKey && !hasJSONKey {
			request.ProtoReflect().Set(field, protoreflect.ValueOfInt64(number))
		}
	}
	validateRequest := middleware.NewTenantScopeMiddleware()(middleware.NewValidateMiddleware()(func(_ context.Context, request any) (any, error) {
		return json.Marshal(request)
	}))
	var value any
	value, err = validateRequest(ctx, request)
	if err != nil {
		return "", agentmiddleware.WithToolArgumentError(err)
	}
	return string(value.([]byte)), nil
}

// agentPageDefault 让工具契约与执行共用分页默认值，允许零值或显式要求必填的字段不推断默认值。
func agentPageDefault(field protoreflect.FieldDescriptor) (int64, bool) {
	if field.Kind() != protoreflect.Int64Kind || field.IsList() || (field.Name() != "page_num" && field.Name() != "page_size") {
		return 0, false
	}
	rules, _ := proto.GetExtension(field.Options(), validate.E_Field).(*validate.FieldRules)
	if rules.GetRequired() {
		return 0, false
	}
	property, _ := proto.GetExtension(field.Options(), openapi_v3.E_Property).(*openapi_v3.Schema)
	if number, ok := property.GetDefault().GetOneof().(*openapi_v3.DefaultType_Number); ok {
		return int64(number.Number), true
	}
	// 部分分页接口只声明了从 1 开始的校验范围，沿用公共分页约定。
	bounds := rules.GetInt64()
	if field.HasPresence() || bounds.GetGte() != 1 {
		return 0, false
	}
	if field.Name() == "page_num" {
		return 1, true
	}
	if bounds.HasLte() {
		return min(10, bounds.GetLte()), true
	}
	return 10, true
}

// agentToolReadOnly 仅自动放行具有读取语义的 HTTP 接口，其他接口保守要求确认。
func agentToolReadOnly(api *models.BaseAPI) bool {
	return api.Method == "GET" || api.Method == "HEAD"
}

// agentToolBlocked 封闭源码执行、审批会话，以及模型能够修改自身工具权限和调度配置的入口。
func agentToolBlocked(api *models.BaseAPI) bool {
	return strings.HasPrefix(api.ToolName, "base_v1_ai_message_service_") ||
		strings.HasPrefix(api.ToolName, "base_v1_ai_session_service_") ||
		strings.Contains(api.Operation, ".AiShortcutService/") ||
		(!agentToolReadOnly(api) && (strings.Contains(api.Operation, ".BaseScriptService/") || strings.Contains(api.Operation, ".CodeGenService/") || strings.Contains(api.Operation, ".BaseJobService/") || strings.Contains(api.Operation, ".BaseApiService/") || strings.Contains(api.Operation, ".AiPluginService/") || strings.Contains(api.Operation, ".AiAutomationService/") || strings.Contains(api.Operation, ".Workflow")))
}

// agentToolWithSchema 复用内置执行器并发布冻结快照中的契约，不改写共享工具对象。
func agentToolWithSchema(ctx context.Context, value tool.BaseTool, raw string) (tool.BaseTool, error) {
	invokable, ok := value.(tool.InvokableTool)
	if !ok {
		return nil, errorsx.Internal("内置工具执行器类型无效")
	}
	info, err := value.Info(ctx)
	if err != nil {
		return nil, err
	}
	var input jsonschema.Schema
	if err = json.Unmarshal([]byte(raw), &input); err != nil {
		return nil, err
	}
	copied := *info
	copied.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(&input)
	return &agentSchemaTool{InvokableTool: invokable, info: &copied}, nil
}

// agentToolRequestDescriptor 从接口操作名取得唯一的 Proto 请求契约。
func agentToolRequestDescriptor(operation string) (protoreflect.MessageDescriptor, error) {
	operation = strings.ReplaceAll(strings.TrimPrefix(operation, "/"), "/", ".")
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(operation))
	if err != nil {
		return nil, errorsx.Internal("工具接口契约不存在").WithCause(err)
	}
	method, ok := descriptor.(protoreflect.MethodDescriptor)
	if !ok {
		return nil, errorsx.Internal("工具接口契约无效")
	}
	return method.Input(), nil
}

// agentToolSchema 将 Proto 约束和请求分页默认值合并到模型可见的工具契约。
func agentToolSchema(operation string, raw []byte) ([]byte, error) {
	descriptor, err := agentToolRequestDescriptor(operation)
	if err != nil {
		return nil, err
	}
	var value jsonschema.Schema
	if err = json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	constrainAgentToolFields(&value, descriptor, true)
	return json.Marshal(&value)
}

// constrainAgentToolFields 递归发布必填项、整数范围和枚举，仅顶层请求应用分页默认值。
func constrainAgentToolFields(value *jsonschema.Schema, descriptor protoreflect.MessageDescriptor, root bool) {
	if value == nil || value.Properties == nil {
		return
	}
	fields := descriptor.Fields()
	for index := range fields.Len() {
		field := fields.Get(index)
		key := string(field.Name())
		property, ok := value.Properties.Get(key)
		if !ok {
			key = field.JSONName()
			property, ok = value.Properties.Get(key)
		}
		if !ok {
			continue
		}
		rules, _ := proto.GetExtension(field.Options(), validate.E_Field).(*validate.FieldRules)
		if rules.GetRequired() && !slices.Contains(value.Required, key) {
			value.Required = append(value.Required, key)
		}
		if root {
			if number, hasDefault := agentPageDefault(field); hasDefault {
				property.Default = number
			}
		}
		if bounds := rules.GetInt64(); bounds != nil {
			if bounds.HasGte() {
				property.Minimum = json.Number(strconv.FormatInt(bounds.GetGte(), 10))
			}
			if bounds.HasLte() {
				property.Maximum = json.Number(strconv.FormatInt(bounds.GetLte(), 10))
			}
		}
		if field.IsMap() {
			property = property.AdditionalProperties
			field = field.MapValue()
		} else if field.IsList() {
			property = property.Items
		}
		if property == nil {
			continue
		}
		if field.Kind() == protoreflect.EnumKind {
			values := field.Enum().Values()
			names := make([]any, 0, values.Len())
			numbers := make([]any, 0, values.Len())
			for enumIndex := range values.Len() {
				item := values.Get(enumIndex)
				names = append(names, string(item.Name()))
				numbers = append(numbers, int32(item.Number()))
			}
			property.Type = ""
			property.TypeEnhanced = nil
			property.OneOf = []*jsonschema.Schema{{Type: "string", Enum: names}, {Type: "integer", Enum: numbers}}
		} else if field.Kind() == protoreflect.MessageKind {
			constrainAgentToolFields(property, field.Message(), false)
		}
	}
}
