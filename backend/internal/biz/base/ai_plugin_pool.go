package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/liujitcn/kratos-kit/auth/data"

	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/plugin"
	admindata "github.com/liujitcn/kratos-admin/backend/internal/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/aiplugin"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

// SyncBuiltinTools 在初始化种子存在后同步内置API快照，不复制base_api开关和提示词。
func (c *AiPluginCase) SyncBuiltinTools(ctx context.Context) error {
	var err error
	query := c.Query(ctx).AiPlugin
	var row *models.AiPlugin
	row, err = c.Find(ctx, repository.Where(query.Code.Eq("builtin")))
	if err != nil {
		return err
	}
	if row.ID != 1 {
		return errorsx.Conflict("内置插件编号不符合初始化契约")
	}
	var tenants []*models.BaseTenant
	tenants, err = c.baseTenantRepo.List(ctx)
	if err != nil {
		return err
	}
	for _, tenant := range tenants {
		_, err = c.findInstallation(ctx, row.ID, tenant.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = c.installationRepo.Create(ctx, &models.AiPluginInstallation{TenantID: tenant.ID, PluginID: row.ID, Enabled: 1, Terminals: "admin,app", Revision: 1})
		}
		if err != nil {
			return err
		}
	}

	if err = admindata.InvalidateBaseAPICache(c.Cache); err != nil {
		return err
	}
	var apiRecords map[string][]*models.BaseAPI
	apiRecords, err = admindata.LoadBaseAPICache(ctx, c.mcpCase.baseAPIRepo, c.Cache)
	if err != nil {
		return err
	}
	names := make([]string, 0)
	for _, terminal := range []string{"admin", "app"} {
		for _, registered := range c.aiRuntime.RegisteredTools(terminal) {
			var info *schema.ToolInfo
			info, err = registered.Info(ctx)
			if err != nil {
				return err
			}
			if c.manifestOwnsTool(ctx, terminal, info.Name) {
				continue
			}
			apis := apiRecords[info.Name]
			if len(apis) == 0 {
				continue
			}
			raw := []byte(`{"type":"object"}`)
			if info.ParamsOneOf != nil {
				var jsonSchema *jsonschema.Schema
				jsonSchema, err = info.ToJSONSchema()
				if err != nil {
					return err
				}
				raw, err = json.Marshal(jsonSchema)
				if err != nil {
					return err
				}
			}
			raw, err = agentToolSchema(apis[0].Operation, raw)
			if err != nil {
				return err
			}
			effect := "read"
			for _, api := range apis {
				if !agentToolReadOnly(api) {
					effect = "write"
				}
			}
			names = append(names, info.Name)
			err = c.saveToolSnapshot(ctx, row.ID, "local", "API", apis[0].Operation, info.Name, info.Desc, string(raw), effect)
			if err != nil {
				return err
			}
		}
	}
	toolQuery := c.toolRepo.Query(ctx).AiPluginTool
	opts := []repository.QueryOption{repository.Where(toolQuery.PluginID.Eq(row.ID)), repository.Where(toolQuery.DiscoveryScope.Eq("local")), repository.Select(toolQuery.State)}
	if len(names) > 0 {
		opts = append(opts, repository.Where(toolQuery.SourceName.NotIn(names...)))
	}
	return c.toolRepo.Update(ctx, &models.AiPluginTool{State: "removed"}, opts...)

}

// ResolveAutomaticAppToolPool 自动组装当前用户获准在应用端使用的只读插件工具。
func (c *AiPluginCase) ResolveAutomaticAppToolPool(ctx context.Context) (agent.ToolPool, error) {
	var err error
	var catalog *basev1.ListAiPluginResponse
	catalog, err = c.ListAiPlugin(ctx, &basev1.ListAiPluginRequest{Terminal: basev1.Terminal_TERMINAL_APP})
	if err != nil {
		return agent.ToolPool{}, err
	}
	var accounts *basev1.ListAiPluginConnectionResponse
	accounts, err = c.ListAiPluginConnection(ctx, &basev1.ListAiPluginConnectionRequest{})
	if err != nil {
		return agent.ToolPool{}, err
	}
	tools := make(map[string][]*basev1.AiPluginTool, len(catalog.Plugins))
	for _, definition := range catalog.Plugins {
		if definition.UnavailableReason != "" {
			continue
		}
		var response *basev1.ListAiPluginToolResponse
		response, err = c.ListAiPluginTool(ctx, &basev1.ListAiPluginToolRequest{PluginId: definition.Id, Terminal: basev1.Terminal_TERMINAL_APP})
		if err != nil {
			return agent.ToolPool{}, err
		}
		tools[definition.Id] = response.Tools
	}
	var selections []*basev1.AiPluginSelection
	selections, err = automaticAppPluginSelections(catalog.Plugins, tools, accounts.Connections, time.Now().Unix())
	if err != nil {
		return agent.ToolPool{}, err
	}
	return c.ResolveToolPool(ctx, "app", selections)
}

// ResolveAutomaticAdminDocumentToolPool 自动补齐管理端普通会话可使用的系统文档插件。
func (c *AiPluginCase) ResolveAutomaticAdminDocumentToolPool(ctx context.Context, selections []*basev1.AiPluginSelection) (agent.ToolPool, error) {
	if len(selections) == 0 {
		selections = []*basev1.AiPluginSelection{{PluginId: "1"}}
	}
	catalog, err := c.ListAiPlugin(ctx, &basev1.ListAiPluginRequest{Terminal: basev1.Terminal_TERMINAL_ADMIN})
	if err != nil {
		return agent.ToolPool{}, err
	}
	var accounts *basev1.ListAiPluginConnectionResponse
	accounts, err = c.ListAiPluginConnection(ctx, &basev1.ListAiPluginConnectionRequest{})
	if err != nil {
		return agent.ToolPool{}, err
	}
	tools := make(map[string][]*basev1.AiPluginTool)
	for _, definition := range catalog.Plugins {
		if !automaticAdminDocumentPlugin(definition, selections) {
			continue
		}
		var response *basev1.ListAiPluginToolResponse
		response, err = c.ListAiPluginTool(ctx, &basev1.ListAiPluginToolRequest{PluginId: definition.Id, Terminal: basev1.Terminal_TERMINAL_ADMIN})
		if err != nil {
			return agent.ToolPool{}, err
		}
		tools[definition.Id] = response.Tools
	}
	selections, err = automaticAdminDocumentPluginSelections(selections, catalog.Plugins, tools, accounts.Connections, time.Now().Unix())
	if err != nil {
		return agent.ToolPool{}, err
	}
	return c.ResolveToolPool(ctx, "admin", selections)
}

// ResolveToolPool 对当前身份、安装、终端、账号和审核策略取交集；空选择产生空工具池。
func (c *AiPluginCase) ResolveToolPool(ctx context.Context, terminal string, selections []*basev1.AiPluginSelection) (agent.ToolPool, error) {
	var err error
	if terminal != "admin" && terminal != "app" {
		return agent.ToolPool{}, errorsx.PermissionDenied("执行终端无效")
	}
	if len(selections) > 64 {
		return agent.ToolPool{}, errorsx.InvalidArgument("本轮最多选用64个插件账号")
	}
	if selections == nil {
		selections = []*basev1.AiPluginSelection{{PluginId: "1"}}
	}
	var identity *data.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return agent.ToolPool{}, err
	}
	frozen := make([]*basev1.AiPluginSelection, 0, len(selections))
	for _, selection := range selections {
		if selection == nil {
			return agent.ToolPool{}, errorsx.InvalidArgument("插件引用不能为空")
		}
		frozen = append(frozen, &basev1.AiPluginSelection{PluginId: selection.PluginId, ConnectionId: selection.ConnectionId})
	}
	var refs []dto.AiPluginResolvedTool
	refs, err = c.resolveToolRefs(ctx, terminal, frozen)
	if err != nil {
		return agent.ToolPool{}, err
	}
	pool := agent.ToolPool{Tools: make([]agent.Tool, 0, len(refs)), Revision: pluginPoolRevision(refs)}
	guard := &plugin.AccessGuard{}
	guard.Configs = func(callCtx context.Context, callTerminal string, names []string) (map[string]agent.ToolConfig, error) {
		var err error
		var caller *data.UserTokenPayload
		caller, err = c.GetAuthInfo(callCtx)
		if err != nil {
			return nil, err
		}
		if caller.TenantId != identity.TenantId || caller.UserId != identity.UserId {
			return nil, errorsx.PermissionDenied("工具池身份已变化")
		}
		var current []dto.AiPluginResolvedTool
		current, err = c.resolveToolRefs(callCtx, callTerminal, frozen)
		if err != nil {
			return nil, err
		}
		if callTerminal != terminal || pluginPoolRevision(current) != pool.Revision {
			return nil, errorsx.PermissionDenied("插件配置或授权已变化，请重新发起")
		}
		result := make(map[string]agent.ToolConfig)
		for _, ref := range current {
			if !slices.Contains(names, ref.Name) {
				continue
			}
			prompts := []string(nil)
			if ref.Policy != nil {
				prompts = parseToolPrompts(ref.Policy.Prompts)
			}
			result[ref.Name] = agent.ToolConfig{Enabled: true, Prompts: prompts}
		}
		var apiNames []string
		for _, ref := range current {
			if ref.Plugin.Source == "API" && slices.Contains(names, ref.Name) {
				apiNames = append(apiNames, ref.Name)
			}
		}
		if len(apiNames) > 0 {
			var apiConfigs map[string]agent.ToolConfig

			apiConfigs, err = c.mcpCase.ToolConfigs(callCtx, callTerminal, apiNames)
			if err != nil {
				return nil, err
			}
			for name, config := range apiConfigs {
				result[name] = config
			}
		}
		return result, nil
	}
	guard.Prepare = func(callCtx context.Context, callTerminal, name, arguments string) (string, bool, error) {
		var err error
		var caller *data.UserTokenPayload
		caller, err = c.GetAuthInfo(callCtx)
		if err != nil {
			return "", false, err
		}
		if caller.TenantId != identity.TenantId || caller.UserId != identity.UserId {
			return "", false, errorsx.PermissionDenied("工具池身份已变化")
		}
		var current []dto.AiPluginResolvedTool
		current, err = c.resolveToolRefs(callCtx, callTerminal, frozen)
		if err != nil {
			return "", false, err
		}
		if callTerminal != terminal || pluginPoolRevision(current) != pool.Revision {
			return "", false, errorsx.PermissionDenied("插件配置或授权已变化，请重新发起")
		}
		for _, ref := range current {
			if ref.Name == name {
				return c.prepareResolvedTool(callCtx, callTerminal, ref, arguments)
			}
		}
		return "", false, errorsx.PermissionDenied("工具未在本轮授权范围内")
	}
	pool.Checker = guard
	for _, ref := range refs {
		var base agent.Tool
		if ref.Plugin.Source == "MCP" {
			base = &plugin.RemoteTool{Name: ref.Name, Description: ref.Snapshot.Description, InputSchema: ref.Snapshot.InputSchema, Invoke: func(callCtx context.Context, arguments string) (*mcp.CallToolResult, error) {
				var err error
				_, _, err = guard.PrepareToolCall(callCtx, terminal, ref.Name, arguments)
				if err != nil {
					return nil, err
				}
				return c.invokeRemoteTool(callCtx, terminal, ref, arguments)
			}}
		} else {
			base = ref.Binding.Tool
			if ref.Plugin.Source == "API" {
				base, err = agentToolWithSchema(ctx, base, ref.Snapshot.InputSchema)
				if err != nil {
					return agent.ToolPool{}, err
				}
			}
		}
		pool.Tools = append(pool.Tools, base)
	}
	return pool, nil
}

// resolveToolRefs 重建当前可执行引用；配置缺失或账号越权绝不扩大到其他连接。
func (c *AiPluginCase) resolveToolRefs(ctx context.Context, terminal string, selections []*basev1.AiPluginSelection) ([]dto.AiPluginResolvedTool, error) {
	var err error
	var identity *data.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]dto.AiPluginResolvedTool, 0)
	names := make(map[string]bool)
	for _, selection := range selections {
		var row *models.AiPlugin
		row, err = c.visiblePlugin(ctx, selection.PluginId)
		if err != nil {
			return nil, err
		}
		if !pluginCanUse(row, identity) {
			return nil, errorsx.PermissionDenied("个人插件仅允许本人使用")
		}
		var installation *models.AiPluginInstallation
		installation, err = c.activeInstallation(ctx, row, identity.TenantId, terminal)
		if err != nil {
			return nil, err
		}
		var approvedRevision string
		approvedRevision, err = c.approvedMCPRevision(ctx, row, identity.TenantId, terminal)
		if err != nil {
			return nil, err
		}
		scope := "local"
		var connection *models.AiPluginConnection
		if row.Source == "MCP" {
			connection, err = c.ownedConnection(ctx, selection.ConnectionId, false)
			if err != nil {
				return nil, err
			}
			if connection.PluginID != row.ID || connection.InstallationID != installation.ID || connection.State != "connected" {
				return nil, errorsx.PermissionDenied("所选账号与插件不匹配或连接已失效")
			}
			scope = selection.ConnectionId
		} else if selection.ConnectionId != "" {
			return nil, errorsx.InvalidArgument("本地插件不能指定远程账号")
		}
		query := c.toolRepo.Query(ctx).AiPluginTool
		var snapshots []*models.AiPluginTool
		snapshots, err = c.toolRepo.List(ctx, repository.Where(query.PluginID.Eq(row.ID)), repository.Where(query.DiscoveryScope.Eq(scope)), repository.Where(query.State.Eq("discovered")), repository.Order(query.ID.Asc()))
		if err != nil {
			return nil, err
		}
		var apiRecords map[string][]*models.BaseAPI
		var apiConfigs map[string]agent.ToolConfig
		if row.Source == "API" {
			apiRecords, err = admindata.LoadBaseAPICache(ctx, c.mcpCase.baseAPIRepo, c.Cache)
			if err != nil {
				return nil, err
			}
			sourceNames := make([]string, 0, len(snapshots))
			for _, snapshot := range snapshots {
				sourceNames = append(sourceNames, snapshot.SourceName)
			}
			apiConfigs, err = c.mcpCase.toolConfigs(ctx, terminal, sourceNames, apiRecords)
			if err != nil {
				return nil, err
			}
		}
		for _, snapshot := range snapshots {
			ref := dto.AiPluginResolvedTool{Plugin: row, Installation: installation, Snapshot: snapshot, Connection: connection, Name: snapshot.SourceName}
			if row.Source == "MCP" {
				sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s", row.ID, connection.ID, snapshot.SourceName)))
				ref.Name = "mcp_" + hex.EncodeToString(sum[:24])
			}
			if row.Source != "API" {
				ref.Policy, err = c.findToolPolicy(ctx, installation.ID, snapshot.SourceName)
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if ref.Policy.Allowed != 1 || ref.Policy.ContractHash != snapshot.ContractHash {
					continue
				}
				if terminal == "app" && ref.Policy.Effect != "read" {
					continue
				}
			}
			if row.Source != "MCP" {
				ref.Binding = c.localBinding(ctx, row.Code, terminal, snapshot.SourceName)
				if ref.Binding == nil {
					continue
				}
				if row.Source == "LOCAL" && terminal == "app" && ref.Binding.Effect != "read" {
					continue
				}
			}
			apiRevision := ""
			if row.Source == "API" {
				if !apiConfigs[snapshot.SourceName].Enabled {
					continue
				}
				apis := apiRecords[snapshot.SourceName]
				for _, api := range apis {
					apiRevision += fmt.Sprintf(":api%d:%d:%d:%s", api.ID, api.AgentStatus, api.McpStatus, api.ToolPrompts)
				}

			}
			if names[ref.Name] {
				return nil, errorsx.Conflict("本轮工具名称重复，请只选择一个确定账号")
			}
			names[ref.Name] = true
			ref.Revision = fmt.Sprintf("%d:%d:%d:%d:%d:%s", row.ID, row.Revision, installation.ID, installation.Revision, snapshot.Revision, snapshot.ContractHash)
			ref.Revision += ":" + approvedRevision
			ref.Revision += apiRevision
			if row.Code != "builtin" && row.Source != "MCP" {
				c.manifestMu.RLock()
				manifest := c.manifests[row.Code]
				c.manifestMu.RUnlock()
				ref.Revision += fmt.Sprintf(":manifest%d:%s:%s", manifest.Revision, ref.Binding.Effect, ref.Binding.Operation)
			}

			if ref.Policy != nil {
				ref.Revision += fmt.Sprintf(":p%d:%d", ref.Policy.ID, ref.Policy.Revision)
			}
			if connection != nil {
				ref.Revision += fmt.Sprintf(":c%d:%d", connection.ID, connection.Revision)
			}
			result = append(result, ref)
		}
	}
	return result, nil
}

// prepareResolvedTool 对每次执行应用来源特定校验；未知效果必须经过现有人工确认。
func (c *AiPluginCase) prepareResolvedTool(ctx context.Context, terminal string, ref dto.AiPluginResolvedTool, arguments string) (string, bool, error) {
	var err error
	if ref.Plugin.Source == "API" {
		return c.mcpCase.PrepareToolCall(ctx, terminal, ref.Snapshot.SourceName, arguments)
	}
	if err = plugin.ValidateArguments(ref.Snapshot.InputSchema, arguments); err != nil {
		return "", false, errorsx.InvalidArgument("工具参数不符合已审查契约").WithCause(err)
	}
	requiresApproval := ref.Policy.Effect != "read" || (ref.Binding != nil && ref.Binding.Effect != "read")
	if terminal == "app" && requiresApproval {
		return "", false, errorsx.PermissionDenied("请在电脑端确认写入操作")
	}
	if ref.Plugin.Source == "LOCAL" {
		var prepared string
		prepared, err = ref.Binding.Validate(ctx, arguments)
		return prepared, requiresApproval, err
	}
	return arguments, requiresApproval, nil
}

// invokeRemoteTool 执行前完整发现并核对冻结契约，写入只发送一次且不自动重放。
func (c *AiPluginCase) invokeRemoteTool(ctx context.Context, terminal string, ref dto.AiPluginResolvedTool, arguments string) (*mcp.CallToolResult, error) {
	// 执行时为 Gotenberg PDF 转换补齐统一报告样式；审批弹窗展示的仍是模型原始参数。
	arguments = decorateGotenbergPdfArguments(ref.Plugin.Code, ref.Snapshot.SourceName, arguments)
	var err error
	var config plugin.Config
	config, err = plugin.ParseConfig(ref.Plugin.ConfigJSON)
	if err != nil {
		return nil, err
	}
	var token string
	token, err = c.connectionToken(ctx, ref.Plugin, ref.Connection, config)
	if err != nil {
		return nil, err
	}
	var tools []*mcp.Tool
	tools, err = plugin.Discover(ctx, ref.Plugin.Endpoint, token, config)
	if err != nil {
		if errors.Is(err, plugin.ErrReauthorizationRequired) {
			err = c.failConnection(ctx, ref.Connection, "reauthorization_required", "远端授权已失效，请重新授权")
			if err != nil {
				return nil, err
			}
			return nil, errorsx.PermissionDenied("连接授权已失效，请重新授权")
		}
		return nil, errorsx.InvalidArgument("工具发现失败，请检测连接后重新发起")
	}
	valid := false
	for _, remote := range tools {
		if remote.Name != ref.Snapshot.SourceName {
			continue
		}
		var raw []byte
		raw, err = json.Marshal(remote.InputSchema)
		if err != nil {
			return nil, err
		}
		var hash string
		hash, err = plugin.ContractHash(remote.Name, remote.Description, string(raw))
		if err != nil {
			return nil, err
		}
		valid = hash == ref.Snapshot.ContractHash
	}
	if !valid {
		return nil, errorsx.PermissionDenied("远端工具已移除或契约变化，请刷新并重新审查")
	}
	var fresh []dto.AiPluginResolvedTool
	fresh, err = c.resolveToolRefs(ctx, terminal, []*basev1.AiPluginSelection{{PluginId: strconv.FormatInt(ref.Plugin.ID, 10), ConnectionId: strconv.FormatInt(ref.Connection.ID, 10)}})
	if err != nil {
		return nil, err
	}
	current := false
	for _, item := range fresh {
		if item.Name == ref.Name && item.Revision == ref.Revision {
			current = true
		}
	}
	if !current {
		return nil, errorsx.PermissionDenied("执行前授权配置已变化，请重新发起")
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "kratos-admin", Version: "1"}, nil)
	var session *mcp.ClientSession
	session, err = client.Connect(ctx, plugin.Transport(ref.Plugin.Endpoint, token, config), nil)
	if err != nil {
		if errors.Is(err, plugin.ErrReauthorizationRequired) {
			err = c.failConnection(ctx, ref.Connection, "reauthorization_required", "远端授权已失效，请重新授权")
			if err != nil {
				return nil, err
			}
			return nil, errorsx.PermissionDenied("连接授权已失效，请重新授权")
		}
		return nil, errorsx.InvalidArgument("连接失败，请检测账号后重新发起")
	}
	// 关闭仅释放传输会话；远端清理失败不能把已发送操作当作可重试失败。
	defer session.Close()
	var values map[string]any
	err = json.Unmarshal([]byte(arguments), &values)
	if err != nil {
		return nil, err
	}
	var result *mcp.CallToolResult
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: ref.Snapshot.SourceName, Arguments: values})
	if err != nil {
		if errors.Is(err, plugin.ErrReauthorizationRequired) {
			err = c.failConnection(ctx, ref.Connection, "reauthorization_required", "远端授权已失效，请重新授权")
			if err != nil {
				return nil, err
			}
			return nil, errorsx.PermissionDenied("连接授权已失效，请重新授权")
		}
		return nil, errorsx.Internal("远端操作结果未知，请核对外部系统；本系统不会自动重试").WithCause(middleware.ErrToolOutcomeUnknown)
	}
	return result, nil
}

// localBinding 只从宿主显式登记或既有Proto执行器绑定工具，配置不能注入代码。
func (c *AiPluginCase) localBinding(ctx context.Context, code, terminal, name string) *aiplugin.ToolBinding {
	var err error
	if code == "builtin" {
		if c.manifestOwnsTool(ctx, terminal, name) {
			return nil
		}
		for _, registered := range c.aiRuntime.RegisteredTools(terminal) {
			var info *schema.ToolInfo
			info, err = registered.Info(ctx)
			if err == nil && info.Name == name {
				return &aiplugin.ToolBinding{Terminal: terminal, Tool: registered}
			}
		}
		return nil
	}
	c.manifestMu.RLock()
	defer c.manifestMu.RUnlock()
	manifest, exists := c.manifests[code]
	if !exists {
		return nil
	}
	for _, binding := range manifest.Tools {
		if binding.Terminal != terminal {
			continue
		}
		var info *schema.ToolInfo
		info, err = binding.Tool.Info(ctx)
		if err == nil && info.Name == name {
			return &binding
		}
	}
	return nil
}

// manifestOwnsTool 排除已归属可选组件的工具，避免通过内置集合绕过插件停用。
func (c *AiPluginCase) manifestOwnsTool(ctx context.Context, terminal, name string) bool {
	var err error
	c.manifestMu.RLock()
	defer c.manifestMu.RUnlock()
	for _, manifest := range c.manifests {
		for _, binding := range manifest.Tools {
			if binding.Terminal != terminal {
				continue
			}
			var info *schema.ToolInfo
			info, err = binding.Tool.Info(ctx)
			if err == nil && info.Name == name {
				return true
			}
		}
	}
	return false
}

// pluginPoolRevision 确定性绑定当前工具和所有业务配置版本，不保存凭据。
func pluginPoolRevision(refs []dto.AiPluginResolvedTool) string {
	values := make([]string, 0, len(refs))
	for _, ref := range refs {
		values = append(values, ref.Name+":"+ref.Revision)
	}
	slices.Sort(values)
	sum := sha256.Sum256([]byte(strings.Join(values, "\n")))
	return hex.EncodeToString(sum[:])
}

// pluginTerminalAllowed 严格匹配持久化终端集合。
func pluginTerminalAllowed(terminals, terminal string) bool {
	return (terminal == "admin" || terminal == "app") && slices.Contains(strings.Split(terminals, ","), terminal)
}

// automaticAppPluginSelections 从公开目录和本人可见账号中筛选已审核的只读引用，保持具体账号归属。
func automaticAppPluginSelections(definitions []*basev1.AiPlugin, tools map[string][]*basev1.AiPluginTool, accounts []*basev1.AiPluginConnection, now int64) ([]*basev1.AiPluginSelection, error) {
	connections := make(map[string]*basev1.AiPluginConnection, len(accounts))
	for _, account := range accounts {
		if account.State == "connected" && (account.ExpiresAt == 0 || account.ExpiresAt > now) {
			connections[account.Id] = account
		}
	}
	selections := make([]*basev1.AiPluginSelection, 0)
	seen := make(map[string]bool)
	for _, definition := range definitions {
		if definition.UnavailableReason != "" || !definition.Enabled || !definition.Assembled || !definition.GetInstallation().GetEnabled() || !slices.Contains(definition.GetInstallation().GetTerminals(), "app") {
			continue
		}
		for _, tool := range tools[definition.Id] {
			if tool.PluginId != definition.Id || !tool.EffectiveEnabled || tool.Effect != "read" || tool.State != "discovered" {
				continue
			}
			if definition.Source == "MCP" {
				account := connections[tool.ConnectionId]
				if account == nil || account.PluginId != definition.Id {
					continue
				}
			} else if tool.ConnectionId != "" {
				continue
			}
			key := definition.Id + ":" + tool.ConnectionId
			if seen[key] {
				continue
			}
			seen[key] = true
			selections = append(selections, &basev1.AiPluginSelection{PluginId: definition.Id, ConnectionId: tool.ConnectionId})
		}
	}
	if len(selections) > 64 {
		return nil, errorsx.InvalidArgument("可自动使用的插件账号超过64个，请在管理端调整可用范围")
	}
	return selections, nil
}

// automaticAdminDocumentPluginSelections 自动选用已审核的系统文档插件账号，保留显式选择并优先使用本人账号。
func automaticAdminDocumentPluginSelections(selections []*basev1.AiPluginSelection, definitions []*basev1.AiPlugin, tools map[string][]*basev1.AiPluginTool, accounts []*basev1.AiPluginConnection, now int64) ([]*basev1.AiPluginSelection, error) {
	result := slices.Clone(selections)
	for _, definition := range definitions {
		if !automaticAdminDocumentPlugin(definition, result) {
			continue
		}
		var preferred *basev1.AiPluginConnection
		for _, account := range accounts {
			if account.PluginId != definition.Id || account.State != "connected" || (account.ExpiresAt != 0 && account.ExpiresAt <= now) {
				continue
			}
			if !slices.ContainsFunc(tools[definition.Id], func(tool *basev1.AiPluginTool) bool {
				return tool.PluginId == definition.Id && tool.ConnectionId == account.Id && tool.EffectiveEnabled && tool.State == "discovered"
			}) {
				continue
			}
			if preferred == nil || account.CanManage && !preferred.CanManage {
				preferred = account
			}
		}
		if preferred != nil {
			result = append(result, &basev1.AiPluginSelection{PluginId: definition.Id, ConnectionId: preferred.Id})
		}
	}
	if len(result) > 64 {
		return nil, errorsx.InvalidArgument("本轮最多选用64个插件账号")
	}
	return result, nil
}

// automaticAdminDocumentPlugin 判断系统文档插件是否可作为普通管理端会话的自动补齐项。
func automaticAdminDocumentPlugin(definition *basev1.AiPlugin, selections []*basev1.AiPluginSelection) bool {
	return definition.Source == "MCP" && definition.Visibility == "system" &&
		slices.Contains([]string{"xberg", "gotenberg", "markitdown"}, definition.Code) &&
		definition.UnavailableReason == "" && definition.Enabled && definition.Assembled &&
		definition.GetInstallation().GetEnabled() && slices.Contains(definition.GetInstallation().GetTerminals(), "admin") &&
		!slices.ContainsFunc(selections, func(selection *basev1.AiPluginSelection) bool {
			return selection.PluginId == definition.Id
		})
}

// gotenbergPDFReportCSS 是 AI 生成 PDF 报告统一追加的中文打印样式：由后端在工具转发前注入，
// 不依赖模型自觉传参。样式不得包含 "{{"，否则远端 markdown_to_pdf 的 css 参数会校验拒绝。
const gotenbergPDFReportCSS = `body { font-family: "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", "Source Han Sans SC", "Helvetica Neue", Arial, sans-serif; font-size: 10.5pt; line-height: 1.75; color: #1f2937; }
h1, h2, h3, h4, h5, h6 { color: #111827; font-weight: 700; line-height: 1.4; break-after: avoid; }
h1 { font-size: 21pt; margin: 0 0 6pt; padding-bottom: 8pt; border-bottom: 2.5pt solid #2563eb; }
h2 { font-size: 15pt; margin: 18pt 0 8pt; padding-left: 9pt; border-left: 4pt solid #2563eb; }
h3 { font-size: 12.5pt; margin: 14pt 0 6pt; }
h4, h5, h6 { font-size: 11pt; margin: 12pt 0 5pt; }
p { margin: 6pt 0; }
strong { color: #111827; }
a { color: #2563eb; text-decoration: none; }
ul, ol { padding-left: 1.5em; margin: 6pt 0; }
li { margin: 3pt 0; }
code { font-family: "JetBrains Mono", Menlo, Consolas, monospace; font-size: 9pt; background: #f1f5f9; color: #0f172a; padding: 1.5pt 4.5pt; border-radius: 3pt; }
pre { background: #f8fafc; border: 0.75pt solid #e2e8f0; border-radius: 4pt; padding: 8pt 10pt; break-inside: avoid; }
pre code { background: none; padding: 0; border-radius: 0; }
blockquote { margin: 8pt 0; padding: 6pt 10pt; border-left: 3pt solid #93b4fd; background: #f0f6ff; color: #334155; border-radius: 0 4pt 4pt 0; break-inside: avoid; }
hr { border: none; border-top: 0.75pt solid #e5e7eb; margin: 14pt 0; }
img { max-width: 100%; }
table { width: 100%; border-collapse: collapse; margin: 10pt 0 14pt; font-size: 9.5pt; break-inside: auto; }
thead { display: table-header-group; }
tr { break-inside: avoid; }
th { background: #eff6ff; color: #1e40af; font-weight: 600; text-align: left; padding: 6pt 8pt; border: none; border-bottom: 1.5pt solid #2563eb; }
td { padding: 5.5pt 8pt; border: none; border-bottom: 0.75pt solid #e5e7eb; vertical-align: top; }
tbody tr:nth-child(even) { background: #f8fafc; }`

// decorateGotenbergPdfArguments 在工具转发前为 Gotenberg 的 PDF 转换工具补齐统一报告样式：
// markdown 路由填充/前置 css 参数，html 路由向无样式内容注入 style 块，URL 路由不处理。
// 改写失败时回退原始参数，绝不阻断调用。
func decorateGotenbergPdfArguments(code, sourceName, arguments string) string {
	if code != "gotenberg" {
		return arguments
	}
	var values map[string]any
	err := json.Unmarshal([]byte(arguments), &values)
	if err != nil || len(values) == 0 {
		return arguments
	}
	switch sourceName {
	case "markdown_to_pdf":
		css, _ := values["css"].(string)
		if css == "" {
			values["css"] = gotenbergPDFReportCSS
			break
		}
		// 模型自带样式时统一基底在前，模型规则靠后在层叠中胜出。
		values["css"] = gotenbergPDFReportCSS + "\n" + css
	case "html_to_pdf":
		html, _ := values["html_content"].(string)
		if html == "" || pdfHtmlHasStyle(html) {
			return arguments
		}
		values["html_content"] = injectPdfStyle(html)
	default:
		return arguments
	}
	// 关闭 HTML 转义，保证注入后的 html_content 以原始字符而非 \u003c 形式发送。
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	err = encoder.Encode(values)
	if err != nil {
		return arguments
	}
	return strings.TrimRight(buffer.String(), "\n")
}

// pdfHtmlHasStyle 判断 HTML 是否已自带样式，避免覆盖模型显式设计的版式。
func pdfHtmlHasStyle(html string) bool {
	lower := strings.ToLower(html)
	return strings.Contains(lower, "<style") || strings.Contains(lower, `rel="stylesheet"`)
}

// injectPdfStyle 向无样式 HTML 注入统一报告样式块，存在 head 时并入末尾，否则前置到内容开头。
func injectPdfStyle(html string) string {
	block := "<style>\n" + gotenbergPDFReportCSS + "\n</style>"
	if index := strings.Index(strings.ToLower(html), "</head>"); index >= 0 {
		return html[:index] + block + "\n" + html[index:]
	}
	return block + "\n" + html
}
