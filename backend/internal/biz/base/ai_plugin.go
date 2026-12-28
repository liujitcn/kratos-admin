package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/log"
	"github.com/google/uuid"
	"github.com/liujitcn/go-utils/mapper"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/middleware"
	agenttool "github.com/liujitcn/kratos-admin/backend/internal/biz/agent/tool"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/plugin"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/report"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	admindata "github.com/liujitcn/kratos-admin/backend/internal/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/aiplugin"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/sdk"
	"github.com/liujitcn/kratos-kit/secretcrypto"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"
	"google.golang.org/protobuf/types/known/emptypb"
	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AiPluginCase 管理插件、租户策略、账号连接及请求工具池。
type AiPluginCase struct {
	*biz.BaseCase
	*data.AiPluginRepository
	tx               data.Transaction
	installationRepo *data.AiPluginInstallationRepository
	toolRepo         *data.AiPluginToolRepository
	policyRepo       *data.AiPluginToolPolicyRepository
	connectionRepo   *data.AiPluginConnectionRepository
	baseTenantRepo   *data.BaseTenantRepository
	aiRuntime        *ai.Runtime
	mcpCase          *McpCase
	manifestMu       sync.RWMutex
	manifests        map[string]aiplugin.Manifest
	reportBuilder    report.Builder
}

// NewAiPluginCase 创建插件业务并注入生成仓储与原有 API 权限边界。
func NewAiPluginCase(baseCase *biz.BaseCase, tx data.Transaction, pluginRepo *data.AiPluginRepository, installationRepo *data.AiPluginInstallationRepository, toolRepo *data.AiPluginToolRepository, policyRepo *data.AiPluginToolPolicyRepository, connectionRepo *data.AiPluginConnectionRepository, baseTenantRepo *data.BaseTenantRepository, aiRuntime *ai.Runtime, mcpCase *McpCase) *AiPluginCase {
	return &AiPluginCase{BaseCase: baseCase, AiPluginRepository: pluginRepo, tx: tx, installationRepo: installationRepo, toolRepo: toolRepo, policyRepo: policyRepo, connectionRepo: connectionRepo, baseTenantRepo: baseTenantRepo, aiRuntime: aiRuntime, mcpCase: mcpCase, manifests: make(map[string]aiplugin.Manifest)}
}

// RegisterReportBuilder 注册唯一的宿主只读构建器，不改变内置 API 或外部插件目录。
func (c *AiPluginCase) RegisterReportBuilder(builder report.Builder) error {
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(builder.Name) || builder.Name == "tool_search" || builder.Description == "" || builder.Build == nil || builder.Recheck == nil {
		return errorsx.InvalidArgument("报告构建器配置不合法")
	}
	c.manifestMu.Lock()
	defer c.manifestMu.Unlock()
	if c.reportBuilder.Name != "" {
		return errorsx.Conflict("报告构建器已注册")
	}
	c.reportBuilder = builder
	return nil
}

// RegisterManifest 启动时登记唯一工具归属，并同步本地装配的持久化目录与契约快照。
func (c *AiPluginCase) RegisterManifest(manifest aiplugin.Manifest) error {
	var err error
	if manifest.Code == "" || manifest.Code == "builtin" || manifest.Name == "" || (manifest.Source != "API" && manifest.Source != "LOCAL") || manifest.Revision <= 0 {
		return fmt.Errorf("本地插件清单不合法")
	}
	c.manifestMu.Lock()
	defer c.manifestMu.Unlock()
	if _, exists := c.manifests[manifest.Code]; exists {
		return fmt.Errorf("插件编码重复: %s", manifest.Code)
	}
	names := make(map[string]bool)
	ctx := context.Background()
	for _, binding := range manifest.Tools {
		if binding.Tool == nil || (binding.Terminal != "admin" && binding.Terminal != "app") || (binding.Effect != "read" && binding.Effect != "write" && binding.Effect != "unknown") || (manifest.Source == "LOCAL" && binding.Validate == nil) {
			return fmt.Errorf("插件工具绑定不合法")
		}
		var info *schema.ToolInfo
		info, err = binding.Tool.Info(ctx)
		if err != nil {
			return err
		}
		for _, registered := range c.aiRuntime.RegisteredTools(binding.Terminal) {
			var registeredInfo *schema.ToolInfo
			registeredInfo, err = registered.Info(ctx)
			if err != nil {
				return err
			}
			if registeredInfo.Name == info.Name {
				return fmt.Errorf("工具执行名与已装配工具重复: %s", info.Name)
			}
		}
		key := binding.Terminal + ":" + info.Name
		if info.Name == "tool_search" || names[key] {
			return fmt.Errorf("插件占用保留名或重复工具: %s", info.Name)
		}
		names[key] = true
		for _, registered := range c.manifests {
			for _, other := range registered.Tools {
				if other.Terminal != binding.Terminal {
					continue
				}
				var otherInfo *schema.ToolInfo
				otherInfo, err = other.Tool.Info(ctx)
				if err != nil {
					return err
				}
				if otherInfo.Name == info.Name {
					return fmt.Errorf("工具归属冲突: %s", info.Name)
				}
			}
		}
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		query := c.Query(txCtx).AiPlugin
		var row *models.AiPlugin
		row, err = c.Find(txCtx, repository.Where(query.Code.Eq(manifest.Code)))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row = &models.AiPlugin{Code: manifest.Code, Name: manifest.Name, Description: manifest.Description, Source: manifest.Source, Visibility: "system", Enabled: 1, ConfigJSON: "{}", Revision: manifest.Revision}
			err = c.Create(txCtx, row)
		}
		if err != nil {
			return err
		}
		if row.Source != manifest.Source {
			return errorsx.Conflict("插件编码已被其他来源占用")
		}
		for _, binding := range manifest.Tools {
			var info *schema.ToolInfo
			info, err = binding.Tool.Info(txCtx)
			if err != nil {
				return err
			}
			var inputSchema *schema.ParamsOneOf
			inputSchema = info.ParamsOneOf
			raw := []byte(`{"type":"object"}`)
			if inputSchema != nil {
				var jsonSchema *jsonschema.Schema
				jsonSchema, err = inputSchema.ToJSONSchema()
				if err != nil {
					return err
				}
				raw, err = json.Marshal(jsonSchema)
				if err != nil {
					return err
				}
			}
			err = c.saveToolSnapshot(txCtx, row.ID, "local", manifest.Source, binding.Operation, info.Name, info.Desc, string(raw), binding.Effect)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	manifest.Tools = append([]aiplugin.ToolBinding(nil), manifest.Tools...)
	c.manifests[manifest.Code] = manifest
	return nil
}

// ListAiPlugin 按当前身份查询目录，并按会话工具能力标记可用状态。
func (c *AiPluginCase) ListAiPlugin(ctx context.Context, req *basev1.ListAiPluginRequest) (*basev1.ListAiPluginResponse, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.Query(ctx).AiPlugin
	opts := []repository.QueryOption{repository.Order(query.ID.Asc())}
	var rows []*models.AiPlugin
	rows, err = c.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	result := &basev1.ListAiPluginResponse{}
	miniSession := sessionregistry.IsWechatMini(ctx)
	terminal := ai.NormalizeTerminal(req.Terminal)
	if miniSession {
		terminal = ai.TerminalApp
	}
	result.CanManageTools = !miniSession && (pluginPlatform(identity) || identity.RoleCode == "tenant")
	result.CanManageCatalog = result.CanManageTools
	for _, row := range rows {
		if !pluginVisible(row, identity) || (miniSession && !pluginCanUse(row, identity)) {
			continue
		}
		if req.Keyword != "" && !strings.Contains(row.Name, req.Keyword) && !strings.Contains(row.Code, req.Keyword) {
			continue
		}
		var item *basev1.AiPlugin
		item, err = c.pluginDTO(ctx, row, identity.TenantId, ai.NormalizeTerminalString(terminal))
		if err != nil {
			return nil, err
		}
		if !miniSession && row.Source == "MCP" && row.Visibility == "system" && row.Enabled == 1 && item.Installation != nil && item.Installation.Enabled && pluginTerminalAllowed(strings.Join(item.Installation.Terminals, ","), "admin") {
			result.CanCreatePrivate = true
		}
		result.Plugins = append(result.Plugins, item)
	}
	return result, nil
}

// CountAiPlugin 统计当前身份可见的插件、MCP 工具与已连接账号数量。
func (c *AiPluginCase) CountAiPlugin(ctx context.Context, req *basev1.CountAiPluginRequest) (*basev1.CountAiPluginResponse, error) {
	identity, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.Query(ctx).AiPlugin
	// 与 pluginVisible 保持一致：租户管理员与平台身份可见本租户全部定义，其余身份仅可见本人私有定义。
	var visible repository.QueryOption
	if !sessionregistry.IsWechatMini(ctx) && (identity.RoleCode == "tenant" || pluginPlatform(identity)) {
		visible = repository.Where(field.Or(query.Visibility.Eq("system"), field.And(query.TenantID.Eq(identity.TenantId), query.Visibility.In("tenant", "private"))))
	} else {
		visible = repository.Where(field.Or(
			query.Visibility.Eq("system"),
			field.And(query.TenantID.Eq(identity.TenantId), field.Or(
				query.Visibility.Eq("tenant"),
				field.And(query.Visibility.Eq("private"), query.OwnerUserID.Eq(identity.UserId)),
			)),
		))
	}
	rows, err := c.List(ctx, visible)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	toolQuery := c.toolRepo.Query(ctx).AiPluginTool
	var toolTotal int64
	if len(ids) > 0 {
		toolTotal, err = toolQuery.WithContext(ctx).Where(toolQuery.PluginID.In(ids...)).Count()
		if err != nil {
			return nil, err
		}
	}
	connQuery := c.Query(ctx).AiPluginConnection
	connected, err := connQuery.WithContext(ctx).Count()
	if err != nil {
		return nil, err
	}
	return &basev1.CountAiPluginResponse{Total: int32(len(rows)), ToolTotal: int32(toolTotal), ConnectedTotal: int32(connected)}, nil
}

// GetAiPlugin 查询已校验可见范围的插件详情。
func (c *AiPluginCase) GetAiPlugin(ctx context.Context, req *basev1.GetAiPluginRequest) (*basev1.AiPlugin, error) {
	var err error
	var row *models.AiPlugin
	row, err = c.visiblePlugin(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var result *basev1.AiPlugin
	result, err = c.pluginDTO(ctx, row, identity.TenantId, "admin")
	if err != nil {
		return nil, err
	}
	var toolResult *basev1.ListAiPluginToolResponse
	toolResult, err = c.ListAiPluginTool(ctx, &basev1.ListAiPluginToolRequest{PluginId: req.Id, Terminal: basev1.Terminal_TERMINAL_ADMIN})
	if err != nil {
		return nil, err
	}
	result.Tools = toolResult.Tools
	return result, nil
}

// CreateAiPlugin 创建平台定义或复用平台批准端点的个人定义。
func (c *AiPluginCase) CreateAiPlugin(ctx context.Context, req *basev1.CreateAiPluginRequest) (*basev1.AiPlugin, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	form := req.Form
	config := form.ConfigJson
	if !pluginPlatform(identity) {
		if form.Source != "MCP" || (form.Visibility != "private" && !(identity.RoleCode == "tenant" && form.Visibility == "tenant")) || form.ConfigJson != "" {
			return nil, errorsx.PermissionDenied("只能创建平台批准端点的个人连接定义")
		}
		query := c.Query(ctx).AiPlugin
		var approved []*models.AiPlugin
		approved, err = c.List(ctx, repository.Where(query.Source.Eq("MCP")), repository.Where(query.Visibility.Eq("system")), repository.Where(query.Endpoint.Eq(form.Endpoint)), repository.Where(query.Enabled.Eq(1)))
		if err != nil {
			return nil, err
		}
		if len(approved) == 0 {
			return nil, errorsx.PermissionDenied("端点尚未经平台批准")
		}
		_, err = c.activeInstallation(ctx, approved[0], identity.TenantId, "admin")
		if err != nil {
			return nil, errorsx.PermissionDenied("本租户未允许该自定义接入端点")
		}
		config = approved[0].ConfigJSON
	}
	if form.Source == "MCP" {
		var cfg plugin.Config
		cfg, err = plugin.ParseConfig(config)
		if err != nil {
			return nil, errorsx.InvalidArgument(err.Error())
		}
		_, err = cfg.ValidateURL(form.Endpoint)
		if err != nil {
			return nil, errorsx.InvalidArgument(err.Error())
		}
	}
	row := &models.AiPlugin{Code: form.Code, Name: form.Name, Description: form.Description, Source: form.Source, Visibility: form.Visibility, TenantID: identity.TenantId, OwnerUserID: identity.UserId, Enabled: pluginBool(form.Enabled), Endpoint: form.Endpoint, ConfigJSON: config, Revision: 1}
	if form.Visibility == "system" {
		row.TenantID = 0
		row.OwnerUserID = 0
	}
	err = c.Create(ctx, row)
	if err != nil {
		return nil, errorsx.Conflict("插件编码已存在或创建失败").WithCause(err)
	}
	return c.pluginDTO(ctx, row, identity.TenantId, "admin")
}

// UpdateAiPlugin 使用锁和修订号更新定义，个人不能更换平台批准的端点策略。
func (c *AiPluginCase) UpdateAiPlugin(ctx context.Context, req *basev1.UpdateAiPluginRequest) (*basev1.AiPlugin, error) {
	var err error
	var result *basev1.AiPlugin
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		var row *models.AiPlugin
		row, err = c.visiblePlugin(txCtx, req.Id, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		var identity *authdata.UserTokenPayload
		identity, err = c.GetAuthInfo(txCtx)
		if err != nil {
			return err
		}
		if !pluginCanManageDefinition(row, identity) {
			return errorsx.PermissionDenied("无权修改插件目录")
		}
		if row.Revision != req.Revision {
			return errorsx.Conflict("插件配置已变化，请刷新后重试")
		}
		form := req.Form
		if form.Source != row.Source || form.Code != row.Code || form.Visibility != row.Visibility {
			return errorsx.InvalidArgument("插件来源、范围和稳定编码不可修改")
		}
		if !pluginPlatform(identity) && (form.Endpoint != row.Endpoint || form.Visibility != row.Visibility || form.ConfigJson != "") {
			return errorsx.PermissionDenied("个人不能修改接入安全范围")
		}
		row.Name = form.Name
		row.Description = form.Description
		row.Enabled = pluginBool(form.Enabled)
		if pluginPlatform(identity) {
			row.Visibility = form.Visibility
			row.Endpoint = form.Endpoint
			row.ConfigJSON = form.ConfigJson
			if row.Source == "MCP" {
				var cfg plugin.Config
				cfg, err = plugin.ParseConfig(row.ConfigJSON)
				if err != nil {
					return errorsx.InvalidArgument(err.Error())
				}
				_, err = cfg.ValidateURL(row.Endpoint)
				if err != nil {
					return errorsx.InvalidArgument(err.Error())
				}
			}
		}
		row.Revision++
		query := c.Query(txCtx).AiPlugin
		err = c.Update(txCtx, row, repository.Where(query.ID.Eq(row.ID)), repository.Select(query.Name, query.Description, query.Enabled, query.Visibility, query.Endpoint, query.ConfigJSON, query.Revision))
		if err != nil {
			return err
		}
		result, err = c.pluginDTO(txCtx, row, identity.TenantId, "admin")
		return err
	})
	return result, err
}

// DeleteAiPlugin 拒绝删除仍有启用安装或未断开账号的定义。
func (c *AiPluginCase) DeleteAiPlugin(ctx context.Context, req *basev1.DeleteAiPluginRequest) (*emptypb.Empty, error) {
	var err error
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		var row *models.AiPlugin
		row, err = c.visiblePlugin(txCtx, req.Id, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		var identity *authdata.UserTokenPayload
		identity, err = c.GetAuthInfo(txCtx)
		if err != nil {
			return err
		}
		if !pluginCanManageDefinition(row, identity) {
			return errorsx.PermissionDenied("无权删除插件")
		}
		if row.Revision != req.Revision {
			return errorsx.Conflict("插件配置已变化")
		}
		installationQuery := c.installationRepo.Query(txCtx).AiPluginInstallation
		var installations []*models.AiPluginInstallation
		installations, err = c.installationRepo.List(txCtx, repository.Where(installationQuery.PluginID.Eq(row.ID)), repository.Where(installationQuery.Enabled.Eq(1)))
		if err != nil {
			return err
		}
		if len(installations) > 0 {
			return errorsx.Conflict("请先停用所有租户安装")
		}
		query := c.connectionRepo.Query(txCtx).AiPluginConnection
		var connections []*models.AiPluginConnection
		connections, err = c.connectionRepo.List(txCtx, repository.Where(query.PluginID.Eq(row.ID)), repository.Where(query.State.Neq("disconnected")))
		if err != nil {
			return err
		}
		if len(connections) > 0 {
			return errorsx.Conflict("请先断开全部连接")
		}
		return c.DeleteByID(txCtx, row.ID)
	})
	return &emptypb.Empty{}, err
}

// SetAiPluginInstallation 设置本租户安装，不能启用平台停用的插件。
func (c *AiPluginCase) SetAiPluginInstallation(ctx context.Context, req *basev1.SetAiPluginInstallationRequest) (*basev1.AiPluginInstallation, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.pluginAdministrator(ctx)
	if err != nil {
		return nil, err
	}
	var result *basev1.AiPluginInstallation
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		var row *models.AiPlugin
		row, err = c.visiblePlugin(txCtx, req.PluginId, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if row.Enabled != 1 && req.Enabled {
			return errorsx.PermissionDenied("插件目录已停用")
		}
		var installation *models.AiPluginInstallation
		installation, err = c.findInstallation(txCtx, row.ID, identity.TenantId)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if installation == nil {
			if req.Revision != 0 {
				return errorsx.Conflict("安装策略已变化")
			}
			installation = &models.AiPluginInstallation{PluginID: row.ID, TenantID: identity.TenantId, Revision: 1, Enabled: pluginBool(req.Enabled), Terminals: strings.Join(req.Terminals, ",")}
			err = c.installationRepo.Create(txCtx, installation)
		} else {
			if installation.Revision != req.Revision {
				return errorsx.Conflict("安装策略已变化")
			}
			installation.Enabled = pluginBool(req.Enabled)
			installation.Terminals = strings.Join(req.Terminals, ",")
			installation.Revision++
			query := c.installationRepo.Query(txCtx).AiPluginInstallation
			err = c.installationRepo.Update(txCtx, installation, repository.Where(query.ID.Eq(installation.ID)), repository.Select(query.Enabled, query.Terminals, query.Revision))
		}
		if err != nil {
			return err
		}
		result = pluginInstallationDTO(installation)
		return nil
	})
	return result, err
}

// visiblePlugin 将插件可见性与资源查询绑定，避免知道ID即可跨租户访问。
func (c *AiPluginCase) visiblePlugin(ctx context.Context, rawID string, extra ...repository.QueryOption) (*models.AiPlugin, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	id, err = strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return nil, errorsx.InvalidArgument("插件编号不合法")
	}
	query := c.Query(ctx).AiPlugin
	opts := append([]repository.QueryOption{repository.Where(query.ID.Eq(id))}, extra...)
	var row *models.AiPlugin
	row, err = c.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("插件不存在")
	}
	if err != nil {
		return nil, err
	}
	if !pluginVisible(row, identity) {
		return nil, errorsx.PermissionDenied("无权访问插件")
	}
	return row, nil
}

// pluginAdministrator 校验当前登录用户的平台或租户管理身份。
func (c *AiPluginCase) pluginAdministrator(ctx context.Context) (*authdata.UserTokenPayload, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	if !pluginPlatform(identity) && identity.RoleCode != "tenant" {
		return nil, errorsx.PermissionDenied("需要租户管理权限")
	}
	return identity, nil
}

// findInstallation 按租户与插件查找唯一安装策略。
func (c *AiPluginCase) findInstallation(ctx context.Context, pluginID, tenantID int64) (*models.AiPluginInstallation, error) {
	query := c.installationRepo.Query(ctx).AiPluginInstallation
	opts := []repository.QueryOption{repository.Where(query.PluginID.Eq(pluginID)), repository.Where(query.TenantID.Eq(tenantID))}
	return c.installationRepo.Find(ctx, opts...)
}

// pluginDTO 组合租户安装和指定工具能力的可用状态，管理权限仍按身份判断。
func (c *AiPluginCase) pluginDTO(ctx context.Context, row *models.AiPlugin, tenantID int64, terminal string) (*basev1.AiPlugin, error) {
	var err error
	result := mapper.NewCopierMapper[basev1.AiPlugin, models.AiPlugin]().ToDTO(row)
	result.Id = strconv.FormatInt(row.ID, 10)
	result.Enabled = row.Enabled == 1
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	result.CanManage = !sessionregistry.IsWechatMini(ctx) && pluginCanManageDefinition(row, identity)
	if pluginPlatform(identity) && result.CanManage {
		result.ConfigJson = row.ConfigJSON
	}
	c.manifestMu.RLock()
	_, result.Assembled = c.manifests[row.Code]
	c.manifestMu.RUnlock()
	if row.Source == "MCP" || row.Code == "builtin" {
		result.Assembled = true
	}
	var installation *models.AiPluginInstallation
	installation, err = c.findInstallation(ctx, row.ID, tenantID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if installation != nil {
		result.Installation = pluginInstallationDTO(installation)
	}
	if !pluginCanUse(row, identity) {
		result.UnavailableReason = "个人插件仅本人可使用；管理员可维护安装和工具审查"
	} else if !result.Assembled {
		result.UnavailableReason = "组件尚未装配"
	} else if row.Enabled != 1 {
		result.UnavailableReason = "插件已停用"
	} else if installation == nil || installation.Enabled != 1 {
		result.UnavailableReason = "租户尚未启用"
	} else if !pluginTerminalAllowed(installation.Terminals, terminal) {
		result.UnavailableReason = "当前终端不允许使用此插件"
	} else {
		_, err = c.approvedMCPRevision(ctx, row, tenantID, terminal)
		if err != nil {
			if kratosErrors.FromError(err).Reason != errorsx.ReasonPermissionDenied {
				return nil, err
			}
			result.UnavailableReason = "平台或租户接入策略已撤销或变化，请重建自定义定义"
		}
	}
	return result, nil
}

// ListAiPluginConnection 只返回本人或本租户显式共享的账号，始终排除凭据。
func (c *AiPluginCase) ListAiPluginConnection(ctx context.Context, req *basev1.ListAiPluginConnectionRequest) (*basev1.ListAiPluginConnectionResponse, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.connectionRepo.Query(ctx).AiPluginConnection
	opts := []repository.QueryOption{repository.Order(query.ID.Desc())}
	if req.PluginId != "" {
		var pluginID int64
		pluginID, err = strconv.ParseInt(req.PluginId, 10, 64)
		if err != nil || pluginID <= 0 {
			return nil, errorsx.InvalidArgument("插件编号不合法")
		}
		opts = append(opts, repository.Where(query.PluginID.Eq(pluginID)))
	}
	var rows []*models.AiPluginConnection
	rows, err = c.connectionRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	result := &basev1.ListAiPluginConnectionResponse{}
	if len(rows) == 0 {
		return result, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PluginID)
	}
	pluginQuery := c.Query(ctx).AiPlugin
	var definitions []*models.AiPlugin
	definitions, err = c.List(ctx, repository.Where(pluginQuery.ID.In(ids...)))
	if err != nil {
		return nil, err
	}
	plugins := make(map[int64]*models.AiPlugin, len(definitions))
	for _, definition := range definitions {
		plugins[definition.ID] = definition
	}
	selected := make(map[string]int)
	visibleRows := make([]*models.AiPluginConnection, 0, len(rows))
	for _, row := range rows {
		definition := plugins[row.PluginID]
		if definition == nil || !pluginCanUse(definition, identity) {
			continue
		}
		if row.OwnerUserID == identity.UserId || row.Sharing == "tenant" {
			key := pluginConnectionOwnerKey(row.PluginID, row.OwnerUserID)
			index, exists := selected[key]
			if !exists {
				selected[key] = len(visibleRows)
				visibleRows = append(visibleRows, row)
				continue
			}
			visibleRows[index] = preferredPluginConnection([]*models.AiPluginConnection{visibleRows[index], row})
		}
	}
	for _, row := range visibleRows {
		result.Connections = append(result.Connections, pluginConnectionDTO(row, identity))
	}
	return result, nil
}

// CreateAiPluginConnection 从当前身份创建真实连接；令牌只存入绑定账号的加密信封。
func (c *AiPluginCase) CreateAiPluginConnection(ctx context.Context, req *basev1.CreateAiPluginConnectionRequest) (*basev1.AiPluginConnection, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var row *models.AiPlugin
	row, err = c.visiblePlugin(ctx, req.PluginId)
	if err != nil {
		return nil, err
	}
	if !pluginCanUse(row, identity) {
		return nil, errorsx.PermissionDenied("个人插件仅允许本人连接账号")
	}
	var installation *models.AiPluginInstallation
	installation, err = c.activeInstallation(ctx, row, identity.TenantId, "admin")
	if err != nil {
		return nil, err
	}
	if row.Source != "MCP" {
		return nil, errorsx.InvalidArgument("本地组件不需要账号连接")
	}
	var config plugin.Config
	config, err = plugin.ParseConfig(row.ConfigJSON)
	if err != nil {
		return nil, errorsx.InvalidArgument(err.Error())
	}
	if req.AuthType == "oauth" && config.OAuth == nil {
		return nil, errorsx.InvalidArgument("平台尚未配置此插件的OAuth客户端")
	}
	credential := dto.AiPluginCredential{}
	if req.AuthType == "token" {
		if req.Token.GetText() == "" {
			return nil, errorsx.InvalidArgument("请输入API令牌")
		}
		credential.Token = req.Token.GetText()
	}
	var connection *models.AiPluginConnection
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		pluginQuery := c.Query(txCtx).AiPlugin
		_, err = c.Find(txCtx, repository.Where(pluginQuery.ID.Eq(row.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		query := c.connectionRepo.Query(txCtx).AiPluginConnection
		var candidates []*models.AiPluginConnection
		candidates, err = c.connectionRepo.List(txCtx, repository.Where(query.PluginID.Eq(row.ID)), repository.Where(query.OwnerUserID.Eq(identity.UserId)), repository.Order(query.ID.Desc()), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		connection = preferredPluginConnection(candidates)
		if connection != nil && pluginConnectionBusy(connection.State) {
			return errorsx.Conflict("该插件已有连接，请勿重复连接")
		}
		if connection == nil {
			connection = &models.AiPluginConnection{InstallationID: installation.ID, PluginID: row.ID, TenantID: identity.TenantId, OwnerUserID: identity.UserId, Sharing: "private", Label: req.Label, AuthType: req.AuthType, State: "disconnected", Revision: 1, Scopes: "", Credential: ""}
			err = c.connectionRepo.Create(txCtx, connection)
			if err != nil {
				return err
			}
		} else {
			connection.InstallationID = installation.ID
			connection.Label = req.Label
			connection.AuthType = req.AuthType
			connection.State = "disconnected"
			connection.LastError = ""
			connection.Scopes = ""
			connection.ExpiresAt = 0
			connection.Revision++
		}
		connection.Credential, err = sealPluginCredential(txCtx, connection, credential)
		if err != nil {
			return err
		}
		return c.saveConnection(txCtx, connection)
	})
	if err != nil {
		return nil, err
	}
	if req.AuthType != "oauth" {
		err = c.refreshConnection(ctx, row, installation, connection)
		if err != nil {
			return nil, err
		}
	}
	return pluginConnectionDTO(connection, identity), nil
}

// RefreshAiPluginConnection 检测并完整刷新本人连接，失败保留最后成功快照但停止执行。
func (c *AiPluginCase) RefreshAiPluginConnection(ctx context.Context, req *basev1.RefreshAiPluginConnectionRequest) (*basev1.AiPluginConnection, error) {
	var err error
	var connection *models.AiPluginConnection
	connection, err = c.ownedConnection(ctx, req.Id, true)
	if err != nil {
		return nil, err
	}
	if connection.Revision != req.Revision {
		return nil, errorsx.Conflict("连接配置已变化")
	}
	var row *models.AiPlugin
	row, err = c.visiblePlugin(ctx, strconv.FormatInt(connection.PluginID, 10))
	if err != nil {
		return nil, err
	}
	var installation *models.AiPluginInstallation
	installation, err = c.activeInstallation(ctx, row, connection.TenantID, "admin")
	if err != nil {
		return nil, err
	}
	err = c.refreshConnection(ctx, row, installation, connection)
	if err != nil {
		return nil, err
	}
	return pluginConnectionDTO(connection, nil), nil
}

// DisconnectAiPluginConnection 先持久化撤销和清空密文，再尽力撤销供应商令牌且保留公开结果。
func (c *AiPluginCase) DisconnectAiPluginConnection(ctx context.Context, req *basev1.DisconnectAiPluginConnectionRequest) (*basev1.AiPluginConnection, error) {
	var err error
	var connection *models.AiPluginConnection
	var credential dto.AiPluginCredential
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		connection, err = c.ownedConnection(txCtx, req.Id, true, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if connection.Revision != req.Revision {
			return errorsx.Conflict("连接配置已变化")
		}
		connection.LastError = ""
		if connection.AuthType == "oauth" && connection.Credential != "" {
			credential, err = openPluginCredential(txCtx, connection)
			if err != nil {
				// 解密失败仍须先关闭本地授权，不能阻止用户断开损坏的连接。
				connection.LastError = "本地已断开；凭据无法读取，请到供应商处撤销授权"
			}
		} else if connection.AuthType == "token" {
			connection.LastError = "本地已断开；请到供应商处撤销API令牌"
		}
		connection.State = "disconnected"
		connection.Credential = ""
		connection.Scopes = ""
		connection.ExpiresAt = 0
		connection.Revision++
		return c.saveConnection(txCtx, connection)
	})
	if err != nil {
		return nil, err
	}
	if credential.OAuth != nil {
		query := c.Query(ctx).AiPlugin
		var row *models.AiPlugin
		row, err = c.Find(ctx, repository.Where(query.ID.Eq(connection.PluginID)))
		if err == nil {
			var config plugin.Config
			config, err = plugin.ParseConfig(row.ConfigJSON)
			if err == nil {
				err = plugin.RevokeOAuth(ctx, credential.OAuth, config)
			}
		}
		if err != nil {
			err = c.failConnection(ctx, connection, "disconnected", "本地已断开；供应商未确认令牌撤销，请到供应商处核对授权")
			if err != nil {
				return nil, err
			}
		}
	}
	return pluginConnectionDTO(connection, nil), nil
}

// StartAiPluginOAuth 绑定当前账号、策略版本与一次性PKCE，返回真实供应商授权页。
func (c *AiPluginCase) StartAiPluginOAuth(ctx context.Context, req *basev1.StartAiPluginOAuthRequest) (*basev1.StartAiPluginOAuthResponse, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var connection *models.AiPluginConnection
	connection, err = c.ownedConnection(ctx, req.Id, true)
	if err != nil {
		return nil, err
	}
	if connection.AuthType != "oauth" || connection.Revision != req.Revision {
		return nil, errorsx.Conflict("连接类型或配置已变化")
	}
	var row *models.AiPlugin
	row, err = c.visiblePlugin(ctx, strconv.FormatInt(connection.PluginID, 10))
	if err != nil {
		return nil, err
	}
	var installation *models.AiPluginInstallation
	installation, err = c.activeInstallation(ctx, row, identity.TenantId, "admin")
	if err != nil {
		return nil, err
	}
	var config plugin.Config
	config, err = plugin.ParseConfig(row.ConfigJSON)
	if err != nil || config.OAuth == nil {
		return nil, errorsx.InvalidArgument("平台尚未配置OAuth客户端")
	}
	var approvedRevision string
	approvedRevision, err = c.approvedMCPRevision(ctx, row, identity.TenantId, "admin")
	if err != nil {
		return nil, err
	}
	if c.Cache == nil {
		return nil, errorsx.Internal("授权状态缓存不可用")
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		var current *models.AiPluginConnection
		current, err = c.ownedConnection(txCtx, req.Id, true, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if current.Revision != req.Revision {
			return errorsx.Conflict("连接配置已变化")
		}
		current.State = "authorizing"
		current.LastError = ""
		current.Revision++
		err = c.saveConnection(txCtx, current)
		if err != nil {
			return err
		}
		connection = current
		return nil
	})
	if err != nil {
		return nil, err
	}
	state := uuid.NewString()
	verifier := oauth2.GenerateVerifier()
	binding := dto.AiPluginOAuthState{Identity: *identity, ConnectionID: connection.ID, ConnectionRevision: connection.Revision, PluginRevision: row.Revision, InstallationRevision: installation.Revision, ApprovedRevision: approvedRevision, Verifier: verifier}
	var raw []byte
	raw, err = json.Marshal(binding)
	if err != nil {
		return nil, err
	}
	err = c.Cache.Set("ai:plugin:oauth:"+state, string(raw), 10*time.Minute)
	if err != nil {
		return nil, err
	}
	oauthConfig := pluginOAuthConfig(config.OAuth)
	return &basev1.StartAiPluginOAuthResponse{AuthorizationUrl: oauthConfig.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("resource", row.Endpoint))}, nil
}

// CompleteAiPluginOAuth 不要求第三方携带登录令牌，仅信任原子消费的服务端授权绑定。
func (c *AiPluginCase) CompleteAiPluginOAuth(ctx context.Context, req *basev1.CompleteAiPluginOAuthRequest) (*basev1.AiPluginConnection, error) {
	var err error
	if c.Cache == nil {
		return nil, errorsx.Internal("授权状态缓存不可用")
	}
	var raw string
	raw, err = c.Cache.GetDel("ai:plugin:oauth:" + req.State)
	if err != nil || raw == "" {
		return nil, errorsx.PermissionDenied("授权状态已过期或已使用")
	}
	var binding dto.AiPluginOAuthState
	err = json.Unmarshal([]byte(raw), &binding)
	if err != nil {
		return nil, errorsx.PermissionDenied("授权状态无效")
	}
	query := c.connectionRepo.Query(ctx).AiPluginConnection
	var connection *models.AiPluginConnection
	connection, err = c.connectionRepo.Find(ctx, repository.Where(query.ID.Eq(binding.ConnectionID)), repository.Where(query.TenantID.Eq(binding.Identity.TenantId)), repository.Where(query.OwnerUserID.Eq(binding.Identity.UserId)))
	if err != nil {
		return nil, errorsx.PermissionDenied("授权连接已失效")
	}
	pluginQuery := c.Query(ctx).AiPlugin
	var row *models.AiPlugin
	row, err = c.Find(ctx, repository.Where(pluginQuery.ID.Eq(connection.PluginID)))
	if err != nil {
		return nil, err
	}
	var installation *models.AiPluginInstallation
	installation, err = c.activeInstallation(ctx, row, connection.TenantID, "admin")
	if err != nil {
		return nil, err
	}
	var approvedRevision string
	approvedRevision, err = c.approvedMCPRevision(ctx, row, connection.TenantID, "admin")
	if err != nil {
		return nil, err
	}
	if approvedRevision != binding.ApprovedRevision || connection.Revision != binding.ConnectionRevision || row.Revision != binding.PluginRevision || installation.Revision != binding.InstallationRevision {
		return nil, errorsx.Conflict("授权期间配置已变化，请重新授权")
	}
	var config plugin.Config
	config, err = plugin.ParseConfig(row.ConfigJSON)
	if err != nil || config.OAuth == nil {
		return nil, errorsx.InvalidArgument("OAuth配置不可用")
	}
	if req.Error != "" || req.Code == "" {
		err = c.failConnection(ctx, connection, "reauthorization_required", "用户拒绝或供应商未返回授权码")
		if err != nil {
			return nil, err
		}
		return pluginConnectionDTO(connection, nil), nil
	}
	if req.Iss != config.OAuth.Issuer {
		err = c.failConnection(ctx, connection, "reauthorization_required", "OAuth发行方与配置不匹配，请重新授权")
		if err != nil {
			return nil, err
		}
		return pluginConnectionDTO(connection, nil), nil
	}
	oauthConfig := pluginOAuthConfig(config.OAuth)
	var token *oauth2.Token
	token, err = oauthConfig.Exchange(context.WithValue(ctx, oauth2.HTTPClient, config.Client("")), req.Code, oauth2.VerifierOption(binding.Verifier), oauth2.SetAuthURLParam("resource", row.Endpoint))
	if err != nil {
		err = c.failConnection(ctx, connection, "reauthorization_required", "OAuth令牌交换失败，请重新授权")
		if err != nil {
			return nil, err
		}
		return pluginConnectionDTO(connection, nil), nil
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		var currentPlugin *models.AiPlugin
		currentPlugin, err = c.Find(txCtx, repository.Where(pluginQuery.ID.Eq(row.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		var currentInstallation *models.AiPluginInstallation
		currentInstallation, err = c.activeInstallation(txCtx, currentPlugin, connection.TenantID, "admin")
		if err != nil {
			return err
		}
		var currentApprovedRevision string
		currentApprovedRevision, err = c.approvedMCPRevision(txCtx, currentPlugin, connection.TenantID, "admin")
		if err != nil {
			return err
		}
		if currentApprovedRevision != binding.ApprovedRevision || currentPlugin.Revision != binding.PluginRevision || currentInstallation.Revision != binding.InstallationRevision {
			return errorsx.Conflict("授权期间插件或安装策略已变化")
		}

		var locked *models.AiPluginConnection
		locked, err = c.connectionRepo.Find(txCtx, repository.Where(query.ID.Eq(connection.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if locked.Revision != binding.ConnectionRevision {
			return errorsx.Conflict("连接已变化，请重新授权")
		}
		connection = locked
		connection.Credential, err = sealPluginCredential(txCtx, connection, dto.AiPluginCredential{OAuth: token})
		if err != nil {
			return err
		}
		if scope, ok := token.Extra("scope").(string); ok {
			connection.Scopes = scope
		} else {
			connection.Scopes = ""
		}
		connection.ExpiresAt = 0
		if !token.Expiry.IsZero() {
			connection.ExpiresAt = token.Expiry.Unix()
		}
		connection.State = "checking"
		connection.Revision++
		return c.saveConnection(txCtx, connection)
	})
	if err != nil {
		return nil, err
	}
	err = c.refreshConnection(ctx, row, installation, connection)
	if err != nil {
		return nil, err
	}
	return pluginConnectionDTO(connection, nil), nil
}

// ReauthorizeAiPluginConnection 在原账号内替换加密令牌并使所有旧许可失效。
func (c *AiPluginCase) ReauthorizeAiPluginConnection(ctx context.Context, req *basev1.ReauthorizeAiPluginConnectionRequest) (*basev1.AiPluginConnection, error) {
	var err error
	if req.Token.GetText() == "" {
		return nil, errorsx.InvalidArgument("请输入API令牌")
	}
	var connection *models.AiPluginConnection
	var row *models.AiPlugin
	var installation *models.AiPluginInstallation
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		connection, err = c.ownedConnection(txCtx, req.Id, true, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if connection.Revision != req.Revision || connection.AuthType != "token" {
			return errorsx.Conflict("连接类型或配置已变化")
		}
		row, err = c.visiblePlugin(txCtx, strconv.FormatInt(connection.PluginID, 10))
		if err != nil {
			return err
		}
		installation, err = c.activeInstallation(txCtx, row, connection.TenantID, "admin")
		if err != nil {
			return err
		}
		connection.Credential, err = sealPluginCredential(txCtx, connection, dto.AiPluginCredential{Token: req.Token.GetText()})
		if err != nil {
			return err
		}
		connection.State = "checking"
		connection.LastError = ""
		connection.Revision++
		return c.saveConnection(txCtx, connection)
	})
	if err != nil {
		return nil, err
	}
	err = c.refreshConnection(ctx, row, installation, connection)
	if err != nil {
		return nil, err
	}
	return pluginConnectionDTO(connection, nil), nil
}

// SetAiPluginConnectionSharing 仅管理员能显式共享本人账号，变更即撤销旧许可。
func (c *AiPluginCase) SetAiPluginConnectionSharing(ctx context.Context, req *basev1.SetAiPluginConnectionSharingRequest) (*basev1.AiPluginConnection, error) {
	var err error
	_, err = c.pluginAdministrator(ctx)
	if err != nil {
		return nil, err
	}
	var connection *models.AiPluginConnection
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		connection, err = c.ownedConnection(txCtx, req.Id, true, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if connection.Revision != req.Revision {
			return errorsx.Conflict("连接配置已变化")
		}
		if req.Sharing != "private" && req.Sharing != "tenant" {
			return errorsx.InvalidArgument("共享范围不合法")
		}
		if req.Sharing == "tenant" {
			var definition *models.AiPlugin
			definition, err = c.visiblePlugin(txCtx, strconv.FormatInt(connection.PluginID, 10))
			if err != nil {
				return err
			}
			if definition.Visibility == "private" {
				return errorsx.PermissionDenied("个人插件账号不能共享给租户")
			}
		}
		connection.Sharing = req.Sharing
		connection.Revision++
		query := c.connectionRepo.Query(txCtx).AiPluginConnection
		return c.connectionRepo.Update(txCtx, connection, repository.Where(query.ID.Eq(connection.ID)), repository.Select(query.Sharing, query.Revision))
	})
	if err != nil {
		return nil, err
	}
	return pluginConnectionDTO(connection, nil), nil
}

// ownedConnection 同时校验租户与账号归属，写操作不允许共享访客管理。
func (c *AiPluginCase) ownedConnection(ctx context.Context, rawID string, ownerOnly bool, extra ...repository.QueryOption) (*models.AiPluginConnection, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	id, err = strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return nil, errorsx.InvalidArgument("连接编号不合法")
	}
	query := c.connectionRepo.Query(ctx).AiPluginConnection
	opts := append([]repository.QueryOption{repository.Where(query.ID.Eq(id)), repository.Where(query.TenantID.Eq(identity.TenantId))}, extra...)
	var row *models.AiPluginConnection
	row, err = c.connectionRepo.Find(ctx, opts...)
	if err != nil {
		return nil, errorsx.ResourceNotFound("连接不存在")
	}
	if row.OwnerUserID != identity.UserId {
		if ownerOnly || row.Sharing != "tenant" {
			return nil, errorsx.PermissionDenied("无权访问此账号连接")
		}
		var definition *models.AiPlugin
		definition, err = c.visiblePlugin(ctx, strconv.FormatInt(row.PluginID, 10))
		if err != nil {
			return nil, err
		}
		if !pluginCanUse(definition, identity) {
			return nil, errorsx.PermissionDenied("个人插件账号仅允许本人使用")
		}
	}
	return row, nil
}

// activeInstallation 获取目录、租户和受信执行终端的共同允许范围。
func (c *AiPluginCase) activeInstallation(ctx context.Context, row *models.AiPlugin, tenantID int64, terminal string) (*models.AiPluginInstallation, error) {
	var err error
	if row.Enabled != 1 {
		return nil, errorsx.PermissionDenied("插件目录已停用")
	}
	var installation *models.AiPluginInstallation
	installation, err = c.findInstallation(ctx, row.ID, tenantID)
	if err != nil || installation.Enabled != 1 {
		return nil, errorsx.PermissionDenied("租户未启用此插件")
	}
	if !strings.Contains(","+installation.Terminals+",", ","+terminal+",") {
		return nil, errorsx.PermissionDenied("当前终端不允许使用此插件")
	}
	_, err = c.approvedMCPRevision(ctx, row, tenantID, terminal)
	if err != nil {
		return nil, err
	}
	return installation, nil
}

// approvedMCPRevision 子定义必须持续处于平台批准的端点及租户安装范围，复制配置不能绕过撤销。
func (c *AiPluginCase) approvedMCPRevision(ctx context.Context, row *models.AiPlugin, tenantID int64, terminal string) (string, error) {
	if row.Source != "MCP" || row.Visibility == "system" {
		return "", nil
	}
	query := c.Query(ctx).AiPlugin
	opts := []repository.QueryOption{repository.Where(query.Source.Eq("MCP")), repository.Where(query.Visibility.Eq("system")), repository.Where(query.Endpoint.Eq(row.Endpoint)), repository.Where(query.Enabled.Eq(1)), repository.Order(query.ID.Asc())}
	approved, err := c.List(ctx, opts...)
	if err != nil {
		return "", err
	}
	for _, definition := range approved {
		if definition.ConfigJSON != row.ConfigJSON {
			continue
		}
		var installation *models.AiPluginInstallation
		installation, err = c.findInstallation(ctx, definition.ID, tenantID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return "", err
		}
		if installation.Enabled == 1 && pluginTerminalAllowed(installation.Terminals, terminal) {
			return fmt.Sprintf("approved:%d:%d:%d:%d", definition.ID, definition.Revision, installation.ID, installation.Revision), nil
		}
	}
	return "", errorsx.PermissionDenied("平台或租户已撤销接入端点，或接入安全配置已变化，请重建自定义定义")
}

// saveConnection 显式选择连接字段，避免ORM忽略状态归零和重连配置更新。
func (c *AiPluginCase) saveConnection(ctx context.Context, row *models.AiPluginConnection) error {
	query := c.connectionRepo.Query(ctx).AiPluginConnection
	return c.connectionRepo.Update(ctx, row, repository.Where(query.ID.Eq(row.ID)), repository.Select(query.InstallationID, query.Sharing, query.Label, query.AuthType, query.Credential, query.Scopes, query.ExpiresAt, query.State, query.LastError, query.Revision))
}

// ExtractDocumentWithXberg 使用当前身份已连接并审核为只读的 Xberg 账号抽取文档文本。
func (c *AiPluginCase) ExtractDocumentWithXberg(ctx context.Context, connectionID int64, fileName string, content []byte) (string, error) {
	if connectionID <= 0 {
		return "", errorsx.InvalidArgument("Xberg连接编号不合法")
	}
	if fileName == "" || len(content) == 0 {
		return "", errorsx.InvalidArgument("文档文件名和内容不能为空")
	}
	query := c.Query(ctx).AiPlugin
	pluginRow, err := c.Find(ctx,
		repository.Where(query.Code.Eq("xberg")),
		repository.Where(query.Source.Eq("MCP")),
		repository.Where(query.Visibility.Eq("system")),
		repository.Where(query.Enabled.Eq(1)),
	)
	if isRecordNotFound(err) {
		return "", errorsx.ResourceNotFound("Xberg MCP插件未初始化")
	}
	if err != nil {
		return "", err
	}
	var refs []dto.AiPluginResolvedTool
	refs, err = c.resolveToolRefs(ctx, "admin", []*basev1.AiPluginSelection{{
		PluginId:     strconv.FormatInt(pluginRow.ID, 10),
		ConnectionId: strconv.FormatInt(connectionID, 10),
	}})
	if err != nil {
		return "", err
	}
	var ref *dto.AiPluginResolvedTool
	for index := range refs {
		candidate := &refs[index]
		if candidate.Snapshot.SourceName != "extract" {
			continue
		}
		if candidate.Policy == nil || candidate.Policy.Effect != "read" {
			return "", errorsx.PermissionDenied("Xberg extract 工具必须审核为只读")
		}
		if ref != nil {
			return "", errorsx.Conflict("Xberg extract 工具存在重复快照")
		}
		ref = candidate
	}
	if ref == nil {
		return "", errorsx.PermissionDenied("当前Xberg连接未审核 extract 工具")
	}
	var arguments string
	arguments, err = marshalXbergExtractArguments(fileName, content)
	if err != nil {
		return "", err
	}
	arguments, _, err = c.prepareResolvedTool(ctx, "admin", *ref, arguments)
	if err != nil {
		return "", err
	}
	var result *mcp.CallToolResult
	result, err = c.invokeRemoteTool(ctx, "admin", *ref, arguments)
	if err != nil {
		return "", err
	}
	var text string
	text, err = parseXbergExtractResult(result)
	if err != nil {
		log.Warn("Xberg文档抽取结果无效", "connection_id", connectionID, "file_name", fileName, "error", err)
		return "", errorsx.InvalidArgument("Xberg文档抽取结果无效").WithCause(err)
	}
	return text, nil
}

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
	if terminal != "admin" && terminal != "app" {
		return agent.ToolPool{}, errorsx.PermissionDenied("执行终端无效")
	}
	if len(selections) > 64 {
		return agent.ToolPool{}, errorsx.InvalidArgument("本轮最多选用64个插件账号")
	}
	if selections == nil {
		selections = []*basev1.AiPluginSelection{{PluginId: "1"}}
	}
	frozen := make([]*basev1.AiPluginSelection, 0, len(selections))
	for _, selection := range selections {
		if selection == nil {
			return agent.ToolPool{}, errorsx.InvalidArgument("插件引用不能为空")
		}
		frozen = append(frozen, &basev1.AiPluginSelection{PluginId: selection.PluginId, ConnectionId: selection.ConnectionId})
	}
	return c.assembleToolPool(ctx, terminal, func(callCtx context.Context) ([]dto.AiPluginResolvedTool, error) {
		return c.resolveToolRefs(callCtx, terminal, frozen)
	}, c.invokeRemoteTool)
}

// assembleToolPool 将已授权引用、复核入口和远端执行器绑定到同一身份的本轮工具池。
func (c *AiPluginCase) assembleToolPool(ctx context.Context, terminal string, resolve func(context.Context) ([]dto.AiPluginResolvedTool, error), invoke func(context.Context, string, dto.AiPluginResolvedTool, string) (*mcp.CallToolResult, error)) (agent.ToolPool, error) {
	identity, err := c.GetAuthInfo(ctx)
	if err != nil {
		return agent.ToolPool{}, err
	}
	tenantID, userID := identity.TenantId, identity.UserId
	var refs []dto.AiPluginResolvedTool
	refs, err = resolve(ctx)
	if err != nil {
		return agent.ToolPool{}, err
	}
	pool := agent.ToolPool{Tools: make([]agent.Tool, 0, len(refs)), Revision: pluginPoolRevision(refs)}
	c.manifestMu.RLock()
	builder := c.reportBuilder
	c.manifestMu.RUnlock()
	var reports *report.Scope
	referenceNames := make(map[string]string)
	if terminal == "admin" && builder.Name != "" {
		var names []string
		for _, ref := range refs {
			if !ref.ReportPDF {
				continue
			}
			// 结构化工具名固定为 mcp_ 加 48 位摘要，后缀保留账号绑定且不超过模型长度限制。
			name := ref.Name + "_ref"
			if name == builder.Name || slices.ContainsFunc(refs, func(item dto.AiPluginResolvedTool) bool { return item.Name == name }) {
				return agent.ToolPool{}, errorsx.Conflict("报告引用工具与本轮工具重名")
			}
			referenceNames[ref.Name] = name
			names = append(names, name)
		}
		if len(names) != 0 {
			if slices.ContainsFunc(refs, func(ref dto.AiPluginResolvedTool) bool { return ref.Name == builder.Name }) {
				return agent.ToolPool{}, errorsx.Conflict("报告构建器与本轮工具重名")
			}
			reports = &report.Scope{Builder: builder, Tools: names, Authorize: c.authorizeReportTool}
		}
	}
	currentRefs := func(callCtx context.Context, callTerminal string) ([]dto.AiPluginResolvedTool, error) {
		caller, err := c.GetAuthInfo(callCtx)
		if err != nil {
			return nil, err
		}
		if callTerminal != terminal || caller.TenantId != tenantID || caller.UserId != userID {
			return nil, errorsx.PermissionDenied("工具池身份或终端已变化")
		}
		var current []dto.AiPluginResolvedTool
		current, err = resolve(callCtx)
		if err != nil {
			return nil, err
		}
		if pluginPoolRevision(current) != pool.Revision {
			return nil, errorsx.PermissionDenied("插件配置或授权已变化，请重新发起")
		}
		return current, nil
	}
	guard := &plugin.AccessGuard{}
	guard.Configs = func(callCtx context.Context, callTerminal string, names []string) (map[string]agent.ToolConfig, error) {
		current, err := currentRefs(callCtx, callTerminal)
		if err != nil {
			return nil, err
		}
		result := make(map[string]agent.ToolConfig)
		if reports != nil && slices.Contains(names, builder.Name) {
			result[builder.Name] = agent.ToolConfig{Enabled: true}
		}
		for _, ref := range current {
			if name, ok := referenceNames[ref.Name]; ok && slices.Contains(names, name) {
				result[name] = agent.ToolConfig{Enabled: true}
			}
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
		current, err := currentRefs(callCtx, callTerminal)
		if err != nil {
			return "", false, err
		}
		if reports != nil && name == builder.Name {
			if err = plugin.ValidateArguments(report.BuilderSchema, arguments); err != nil {
				return "", false, errorsx.InvalidArgument("报告请求不符合契约").WithCause(err)
			}
			return arguments, false, nil
		}
		for _, ref := range current {
			if alias, ok := referenceNames[ref.Name]; ok && alias == name {
				arguments, err = reports.Prepare(callCtx, arguments)
				if err != nil {
					return "", false, err
				}
				// 导出始终需要审批，即使底层转换工具被标为只读。
				arguments, _, err = c.prepareResolvedTool(callCtx, callTerminal, ref, arguments)
				return arguments, true, err
			}
			if ref.Name != name {
				continue
			}
			if call := agenttool.CallSnapshot(callCtx); call != nil && call.Metadata != "" {
				return "", false, errorsx.PermissionDenied("报告构建器已失效")
			}
			return c.prepareResolvedTool(callCtx, callTerminal, ref, arguments)
		}
		return "", false, errorsx.PermissionDenied("工具未在本轮授权范围内")
	}
	pool.Checker = guard
	if reports != nil {
		pool.Tools = append(pool.Tools, &plugin.RemoteTool{Name: builder.Name, Description: builder.Description + "。返回 summary、report_ref 和 report_tools。用 tool_search 的 select: 加载其中一个报告工具，提交 report_ref 即可生成 PDF，不要重写原始数据。", InputSchema: report.BuilderSchema, Invoke: func(callCtx context.Context, arguments string) (*mcp.CallToolResult, error) {
			prepared, _, err := guard.PrepareToolCall(callCtx, terminal, builder.Name, arguments)
			if err != nil {
				return nil, err
			}
			var output string
			output, err = reports.Collect(callCtx, prepared)
			if err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: output}}}, nil
		}})
	}
	for _, ref := range refs {
		var base agent.Tool
		if ref.Plugin.Source == "MCP" {
			// 审批绑定模型实际调用的名称，远端复核和转换仍使用同一份已授权账号快照。
			remote := func(name, description, inputSchema string) *plugin.RemoteTool {
				return &plugin.RemoteTool{Name: name, Description: description, InputSchema: inputSchema, Invoke: func(callCtx context.Context, arguments string) (*mcp.CallToolResult, error) {
					if ref.ReportPDF && reports != nil {
						call := agenttool.CallSnapshot(callCtx)
						if call == nil || call.Name != name || call.Arguments != arguments {
							return nil, errorsx.PermissionDenied("报告必须通过本轮工具执行门禁")
						}
					}
					prepared, _, err := guard.PrepareToolCall(callCtx, terminal, name, arguments)
					if err != nil {
						return nil, err
					}
					return invoke(callCtx, terminal, ref, prepared)
				}}
			}
			if ref.ReportPDF {
				if alias, ok := referenceNames[ref.Name]; ok {
					pool.Tools = append(pool.Tools, remote(alias, report.ReferenceDescription, report.ReferenceSchema))
				}
				base = remote(ref.Name, report.Description, report.Schema)
			} else {
				base = remote(ref.Name, ref.Snapshot.Description, ref.Snapshot.InputSchema)
			}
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

// authorizeReportTool 复用管理端业务工具的实时授权、租户补全与参数校验，禁止代为执行写入。
func (c *AiPluginCase) authorizeReportTool(ctx context.Context, name, arguments string) (string, error) {
	prepared, requiresApproval, err := c.mcpCase.PrepareToolCall(ctx, "admin", name, arguments)
	if err != nil {
		return "", err
	}
	if requiresApproval {
		return "", errorsx.PermissionDenied("报告仅可读取无需审批的业务工具")
	}
	return prepared, nil
}

// resolveToolRefs 重建当前可执行引用；配置缺失或账号越权绝不扩大到其他连接。
func (c *AiPluginCase) resolveToolRefs(ctx context.Context, terminal string, selections []*basev1.AiPluginSelection) ([]dto.AiPluginResolvedTool, error) {
	var err error
	var identity *authdata.UserTokenPayload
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
			if derived, ok := deriveGotenbergReportTool(ref); ok {
				if names[derived.Name] {
					return nil, errorsx.Conflict("本轮工具名称重复，请只选择一个确定账号")
				}
				names[derived.Name] = true
				result = append(result, derived)
			}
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
	if ref.ReportPDF {
		err = report.Validate(arguments)
	} else {
		err = plugin.ValidateArguments(ref.Snapshot.InputSchema, arguments)
	}
	if err != nil {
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
	var result *mcp.CallToolResult
	result, err = callResolvedMCPTool(ctx, session, ref, arguments)
	if errors.Is(err, plugin.ErrReauthorizationRequired) {
		err = c.failConnection(ctx, ref.Connection, "reauthorization_required", "远端授权已失效，请重新授权")
		if err != nil {
			return nil, err
		}
		return nil, errorsx.PermissionDenied("连接授权已失效，请重新授权")
	}
	return result, err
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

// ListAiPluginTool 按关键字和页码查询可见账号快照，沿用原 API 权限和审核策略。
func (c *AiPluginCase) ListAiPluginTool(ctx context.Context, req *basev1.ListAiPluginToolRequest) (*basev1.ListAiPluginToolResponse, error) {
	var err error
	var row *models.AiPlugin
	row, err = c.visiblePlugin(ctx, req.PluginId)
	if err != nil {
		return nil, err
	}
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var installation *models.AiPluginInstallation
	installation, err = c.findInstallation(ctx, row.ID, identity.TenantId)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	query := c.toolRepo.Query(ctx).AiPluginTool
	opts := []repository.QueryOption{repository.Where(query.PluginID.Eq(row.ID)), repository.Order(query.ID.Asc())}
	if keyword := req.GetKeyword(); keyword != "" {
		pattern := "%" + keyword + "%"
		opts = append(opts, repository.Where(field.Or(query.SourceName.Like(pattern), query.Description.Like(pattern))))
	}
	var rows []*models.AiPluginTool
	rows, err = c.toolRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	terminal := ai.NormalizeTerminalString(ai.NormalizeTerminal(req.Terminal))
	miniSession := sessionregistry.IsWechatMini(ctx)
	if miniSession {
		if !pluginCanUse(row, identity) {
			return nil, errorsx.PermissionDenied("无权访问插件")
		}
		terminal = "app"
	}
	approvalUnavailable := ""
	_, err = c.approvedMCPRevision(ctx, row, identity.TenantId, terminal)
	if err != nil {
		if kratosErrors.FromError(err).Reason != errorsx.ReasonPermissionDenied {
			return nil, err
		}
		approvalUnavailable = "平台或租户接入策略已撤销或变化，请重建自定义定义"
	}
	visibleSnapshots := make([]*models.AiPluginTool, 0, len(rows))
	for _, snapshot := range rows {
		if snapshot.DiscoveryScope != "local" {
			_, err = c.ownedConnection(ctx, snapshot.DiscoveryScope, false)
			if err != nil {
				if miniSession || (!pluginPlatform(identity) && identity.RoleCode != "tenant") {
					continue
				}
				var connectionID int64
				connectionID, err = strconv.ParseInt(snapshot.DiscoveryScope, 10, 64)
				if err != nil {
					continue
				}
				connectionQuery := c.connectionRepo.Query(ctx).AiPluginConnection
				_, err = c.connectionRepo.Find(ctx, repository.Where(connectionQuery.ID.Eq(connectionID)), repository.Where(connectionQuery.TenantID.Eq(identity.TenantId)))
				if err != nil {
					continue
				}
			}
		}
		visibleSnapshots = append(visibleSnapshots, snapshot)
	}
	total := int64(len(visibleSnapshots))
	visibleSnapshots = paginateAiPluginTools(visibleSnapshots, req.GetPageNum(), req.GetPageSize())
	var apiRecords map[string][]*models.BaseAPI
	var apiConfigs map[string]agent.ToolConfig
	if row.Source == "API" {
		apiRecords, err = admindata.LoadBaseAPICache(ctx, c.mcpCase.baseAPIRepo, c.Cache)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(visibleSnapshots))
		for _, snapshot := range visibleSnapshots {
			names = append(names, snapshot.SourceName)
		}
		apiConfigs, err = c.mcpCase.toolConfigs(ctx, terminal, names, apiRecords)
		if err != nil {
			return nil, err
		}
	}
	result := &basev1.ListAiPluginToolResponse{Total: total}
	for _, snapshot := range visibleSnapshots {
		item := &basev1.AiPluginTool{Id: strconv.FormatInt(snapshot.ID, 10), PluginId: req.PluginId, SourceName: snapshot.SourceName, Description: snapshot.Description, InputSchema: snapshot.InputSchema, ContractHash: snapshot.ContractHash, State: snapshot.State, Effect: snapshot.Effect}
		if snapshot.DiscoveryScope != "local" {
			item.ConnectionId = snapshot.DiscoveryScope
		}
		if row.Source == "API" {
			apis := apiRecords[snapshot.SourceName]
			item.Allowed = len(apis) > 0
			for _, api := range apis {
				item.Allowed = item.Allowed && api.AgentStatus == 1 && !agentToolBlocked(api)
				item.Prompts = append(item.Prompts, parseToolPrompts(api.ToolPrompts)...)
			}
			item.Revision = snapshot.Revision
		} else if installation != nil {
			var policy *models.AiPluginToolPolicy
			policy, err = c.findToolPolicy(ctx, installation.ID, snapshot.SourceName)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
			if policy != nil {
				item.Revision = policy.Revision
				item.Effect = policy.Effect
				item.Prompts = parseToolPrompts(policy.Prompts)
				item.Allowed = policy.Allowed == 1 && policy.ContractHash == snapshot.ContractHash
			}
		}
		item.EffectiveEnabled = item.Allowed && row.Enabled == 1 && installation != nil && installation.Enabled == 1 && snapshot.State == "discovered" && pluginCanUse(row, identity) && approvalUnavailable == ""
		if installation != nil && !pluginTerminalAllowed(installation.Terminals, terminal) {
			item.EffectiveEnabled = false
		}
		if terminal == "app" && item.Effect != "read" {
			item.EffectiveEnabled = false
		}
		if item.EffectiveEnabled && row.Source == "API" {
			item.EffectiveEnabled = apiConfigs[snapshot.SourceName].Enabled
		}
		if item.EffectiveEnabled && snapshot.DiscoveryScope != "local" {
			var connection *models.AiPluginConnection
			connection, err = c.ownedConnection(ctx, snapshot.DiscoveryScope, false)
			item.EffectiveEnabled = err == nil && connection.State == "connected"
		}
		if item.EffectiveEnabled && row.Source != "MCP" {
			binding := c.localBinding(ctx, row.Code, terminal, snapshot.SourceName)
			if binding == nil || row.Source == "LOCAL" && terminal == "app" && binding.Effect != "read" {
				item.EffectiveEnabled = false
			}
		}
		if !item.EffectiveEnabled {
			item.UnavailableReason = "插件、终端、连接或工具契约尚未获准"
			if approvalUnavailable != "" {
				item.UnavailableReason = approvalUnavailable
			}
		}
		result.Tools = append(result.Tools, item)
	}
	return result, nil
}

// SetAiPluginToolPolicy 以当前契约哈希和修订号审查，API仍修改原平台开关与提示词。
func (c *AiPluginCase) SetAiPluginToolPolicy(ctx context.Context, req *basev1.SetAiPluginToolPolicyRequest) (*basev1.AiPluginTool, error) {
	var err error
	var identity *authdata.UserTokenPayload
	identity, err = c.pluginAdministrator(ctx)
	if err != nil {
		return nil, err
	}
	var result *basev1.AiPluginTool
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		var row *models.AiPlugin
		row, err = c.visiblePlugin(txCtx, req.PluginId, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		var installation *models.AiPluginInstallation
		installation, err = c.findInstallation(txCtx, row.ID, identity.TenantId)
		if err != nil {
			return errorsx.PermissionDenied("租户尚未安装插件")
		}
		var toolID int64
		toolID, err = strconv.ParseInt(req.ToolId, 10, 64)
		if err != nil || toolID <= 0 {
			return errorsx.InvalidArgument("工具编号不合法")
		}
		query := c.toolRepo.Query(txCtx).AiPluginTool
		var snapshot *models.AiPluginTool
		snapshot, err = c.toolRepo.Find(txCtx, repository.Where(query.ID.Eq(toolID)), repository.Where(query.PluginID.Eq(row.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return errorsx.ResourceNotFound("工具快照不存在")
		}
		if snapshot.DiscoveryScope != "local" {
			var connectionID int64
			connectionID, err = strconv.ParseInt(snapshot.DiscoveryScope, 10, 64)
			if err != nil {
				return errorsx.InvalidArgument("发现范围不合法")
			}
			connectionQuery := c.connectionRepo.Query(txCtx).AiPluginConnection
			_, err = c.connectionRepo.Find(txCtx, repository.Where(connectionQuery.ID.Eq(connectionID)), repository.Where(connectionQuery.TenantID.Eq(identity.TenantId)))
			if err != nil {
				return errorsx.PermissionDenied("工具快照不属于当前租户")
			}
		}
		if snapshot.ContractHash != req.ContractHash || snapshot.State != "discovered" {
			return errorsx.Conflict("工具契约已变化，请重新审查")
		}
		var prompts []byte
		prompts, err = json.Marshal(req.Prompts)
		if err != nil {
			return err
		}
		revision := int64(1)
		if row.Source == "API" {
			if !pluginPlatform(identity) {
				return errorsx.PermissionDenied("API工具开关由平台管理员维护")
			}
			if snapshot.Revision != req.Revision {
				return errorsx.Conflict("工具配置已变化")
			}
			apiQuery := c.mcpCase.baseAPIRepo.Query(txCtx).BaseAPI
			api := &models.BaseAPI{AgentStatus: pluginBool(req.Allowed), ToolPrompts: string(prompts)}
			err = c.mcpCase.baseAPIRepo.Update(txCtx, api, repository.Where(apiQuery.ToolName.Eq(snapshot.SourceName)), repository.Select(apiQuery.AgentStatus, apiQuery.ToolPrompts))
			if err != nil {
				return err
			}
			snapshot.Revision++
			revision = snapshot.Revision
			err = c.toolRepo.Update(txCtx, snapshot, repository.Where(query.ID.Eq(snapshot.ID)), repository.Select(query.Revision))
		} else {
			var policy *models.AiPluginToolPolicy
			policy, err = c.findToolPolicy(txCtx, installation.ID, snapshot.SourceName)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if policy == nil {
				if req.Revision != 0 {
					return errorsx.Conflict("工具策略已变化")
				}
				policy = &models.AiPluginToolPolicy{InstallationID: installation.ID, ToolKey: snapshot.SourceName, Allowed: pluginBool(req.Allowed), ContractHash: snapshot.ContractHash, Effect: req.Effect, Prompts: string(prompts), Revision: 1}
				err = c.policyRepo.Create(txCtx, policy)
			} else {
				if policy.Revision != req.Revision {
					return errorsx.Conflict("工具策略已变化")
				}
				policy.Allowed = pluginBool(req.Allowed)
				policy.ContractHash = snapshot.ContractHash
				policy.Effect = req.Effect
				policy.Prompts = string(prompts)
				policy.Revision++
				policyQuery := c.policyRepo.Query(txCtx).AiPluginToolPolicy
				err = c.policyRepo.Update(txCtx, policy, repository.Where(policyQuery.ID.Eq(policy.ID)), repository.Select(policyQuery.Allowed, policyQuery.ContractHash, policyQuery.Effect, policyQuery.Prompts, policyQuery.Revision))
			}
			revision = policy.Revision
		}
		if err != nil {
			return err
		}
		installation.Revision++
		installationQuery := c.installationRepo.Query(txCtx).AiPluginInstallation
		err = c.installationRepo.Update(txCtx, installation, repository.Where(installationQuery.ID.Eq(installation.ID)), repository.Select(installationQuery.Revision))
		if err != nil {
			return err
		}
		result = &basev1.AiPluginTool{Id: req.ToolId, PluginId: req.PluginId, SourceName: snapshot.SourceName, Description: snapshot.Description, InputSchema: snapshot.InputSchema, ContractHash: snapshot.ContractHash, State: snapshot.State, Allowed: req.Allowed, Effect: req.Effect, Revision: revision, Prompts: req.Prompts}
		return nil
	})
	return result, err
}

// refreshConnection 刷新只在完整发现成功后提交快照；失败使连接不可执行而不删除旧工具。
func (c *AiPluginCase) refreshConnection(ctx context.Context, row *models.AiPlugin, installation *models.AiPluginInstallation, connection *models.AiPluginConnection) error {
	var err error
	var config plugin.Config
	config, err = plugin.ParseConfig(row.ConfigJSON)
	if err != nil {
		return err
	}
	var token string
	token, err = c.connectionToken(ctx, row, connection, config)
	if err != nil {
		err = c.failConnection(ctx, connection, "reauthorization_required", "授权已失效，请重新连接")
		if err != nil {
			return err
		}
		return errorsx.PermissionDenied("授权已失效，请重新连接")
	}
	var tools []*mcp.Tool
	tools, err = plugin.Discover(ctx, row.Endpoint, token, config)
	if err != nil {
		state := "error"
		message := "握手或完整工具发现失败，请检查端点和授权"
		if errors.Is(err, plugin.ErrReauthorizationRequired) {
			state = "reauthorization_required"
		} else if plugin.IsAuthenticationRejected(err) {
			switch connection.AuthType {
			case "none":
				message = "远端要求Bearer Token，请选择token认证并录入API令牌"
			case "token":
				message = "远端拒绝当前令牌，请重新录入API令牌"
			case "oauth":
				message = "远端拒绝当前授权，请重新授权"
			}
		}
		err = c.failConnection(ctx, connection, state, message)
		if err != nil {
			return err
		}
		return errorsx.InvalidArgument(message)
	}
	var refreshed *models.AiPluginConnection
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		query := c.connectionRepo.Query(txCtx).AiPluginConnection
		var locked *models.AiPluginConnection
		locked, err = c.connectionRepo.Find(txCtx, repository.Where(query.ID.Eq(connection.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if locked.Revision != connection.Revision {
			return errorsx.Conflict("发现期间连接已变化")
		}
		scope := strconv.FormatInt(connection.ID, 10)
		names := make([]string, 0, len(tools))
		for _, remote := range tools {
			var raw []byte
			raw, err = json.Marshal(remote.InputSchema)
			if err != nil {
				return err
			}
			_, err = plugin.CompileSchema(string(raw))
			if err != nil {
				return errorsx.InvalidArgument("远端工具Schema不支持，完整快照未更新").WithCause(err)
			}
			effect := inferMCPToolEffect(remote.Name, remote.Description)
			err = c.saveToolSnapshot(txCtx, row.ID, scope, "MCP", "", remote.Name, remote.Description, string(raw), effect)
			if err != nil {
				return err
			}
			var contractHash string
			contractHash, err = plugin.ContractHash(remote.Name, remote.Description, string(raw))
			if err != nil {
				return err
			}
			err = c.ensureMCPToolPolicy(txCtx, installation.ID, remote.Name, contractHash, effect)
			if err != nil {
				return err
			}
			names = append(names, remote.Name)
		}
		toolQuery := c.toolRepo.Query(txCtx).AiPluginTool
		opts := []repository.QueryOption{repository.Where(toolQuery.PluginID.Eq(row.ID)), repository.Where(toolQuery.DiscoveryScope.Eq(scope))}
		if len(names) > 0 {
			opts = append(opts, repository.Where(toolQuery.SourceName.NotIn(names...)))
		}
		err = c.toolRepo.Update(txCtx, &models.AiPluginTool{State: "removed"}, append(opts, repository.Select(toolQuery.State))...)
		if err != nil {
			return err
		}
		locked.State = "connected"
		locked.LastError = ""
		locked.Revision++
		err = c.saveConnection(txCtx, locked)
		if err != nil {
			return err
		}
		refreshed = locked
		return nil
	})
	if err != nil {
		snapshotErr := err
		err = c.failConnection(ctx, connection, "error", "完整工具发现或Schema校验失败，旧快照已停止使用")
		return errors.Join(snapshotErr, err)
	}
	*connection = *refreshed
	return nil
}

// ensureMCPToolPolicy 为首次发现的 MCP 工具创建默认允许策略，不覆盖已有人工审核结果。
func (c *AiPluginCase) ensureMCPToolPolicy(ctx context.Context, installationID int64, toolKey, contractHash, effect string) error {
	var err error
	_, err = c.findToolPolicy(ctx, installationID, toolKey)
	if err == nil {
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return c.policyRepo.Create(ctx, &models.AiPluginToolPolicy{
		InstallationID: installationID,
		ToolKey:        toolKey,
		Allowed:        1,
		ContractHash:   contractHash,
		Prompts:        "[]",
		Effect:         effect,
		Revision:       1,
	})
}

// connectionToken 在连接行锁内刷新OAuth，跨实例不会并发覆盖刷新令牌；不重放工具调用。
func (c *AiPluginCase) connectionToken(ctx context.Context, row *models.AiPlugin, connection *models.AiPluginConnection, config plugin.Config) (string, error) {
	var err error
	if connection.AuthType == "none" {
		return "", nil
	}
	var credential dto.AiPluginCredential
	credential, err = openPluginCredential(ctx, connection)
	if err != nil {
		return "", err
	}
	if connection.AuthType == "token" {
		if credential.Token == "" {
			return "", errorsx.PermissionDenied("连接令牌已撤销")
		}
		return credential.Token, nil
	}
	if credential.OAuth == nil || config.OAuth == nil {
		return "", errorsx.PermissionDenied("需要重新授权")
	}
	if credential.OAuth.Valid() {
		return credential.OAuth.AccessToken, nil
	}
	token := ""
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		query := c.connectionRepo.Query(txCtx).AiPluginConnection
		var locked *models.AiPluginConnection
		locked, err = c.connectionRepo.Find(txCtx, repository.Where(query.ID.Eq(connection.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if locked.Revision != connection.Revision || locked.State == "disconnected" {
			return errorsx.PermissionDenied("连接已被撤销或修改")
		}
		var current dto.AiPluginCredential
		current, err = openPluginCredential(txCtx, locked)
		if err != nil {
			return err
		}
		if current.OAuth == nil {
			return errorsx.PermissionDenied("需要重新授权")
		}
		oauthConfig := pluginOAuthConfig(config.OAuth)
		var refreshed *oauth2.Token
		refreshed, err = oauthConfig.TokenSource(context.WithValue(txCtx, oauth2.HTTPClient, config.Client("")), current.OAuth).Token()
		if err != nil {
			return errorsx.PermissionDenied("OAuth续期失败，请重新授权")
		}
		current.OAuth = refreshed
		locked.Credential, err = sealPluginCredential(txCtx, locked, current)
		if err != nil {
			return err
		}
		locked.ExpiresAt = 0
		if !refreshed.Expiry.IsZero() {
			locked.ExpiresAt = refreshed.Expiry.Unix()
		}
		if scopes, ok := refreshed.Extra("scope").(string); ok && scopes != locked.Scopes {
			locked.Scopes = scopes
			locked.Revision++
		}
		err = c.saveConnection(txCtx, locked)
		if err != nil {
			return err
		}
		*connection = *locked
		token = refreshed.AccessToken
		return nil
	})
	return token, err
}

// saveToolSnapshot 以连接独立契约保存工具，哈希变化不会继承旧审批。
func (c *AiPluginCase) saveToolSnapshot(ctx context.Context, pluginID int64, scope, source, operation, name, description, inputSchema, effect string) error {
	var err error
	var hash string
	hash, err = plugin.ContractHash(name, description, inputSchema)
	if err != nil {
		return err
	}
	query := c.toolRepo.Query(ctx).AiPluginTool
	opts := []repository.QueryOption{repository.Where(query.PluginID.Eq(pluginID)), repository.Where(query.DiscoveryScope.Eq(scope)), repository.Where(query.SourceName.Eq(name))}
	var row *models.AiPluginTool
	row, err = c.toolRepo.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return c.toolRepo.Create(ctx, &models.AiPluginTool{PluginID: pluginID, DiscoveryScope: scope, SourceName: name, Source: source, Operation: operation, Description: description, InputSchema: inputSchema, ContractHash: hash, Effect: effect, State: "discovered", Revision: 1})
	}
	if err != nil {
		return err
	}
	if row.ContractHash == hash && row.State == "discovered" {
		if row.Effect == effect {
			return nil
		}
		row.Effect = effect
		return c.toolRepo.Update(ctx, row, append(opts, repository.Select(query.Effect))...)
	}
	row.ContractHash = hash
	row.Description = description
	row.InputSchema = inputSchema
	row.Effect = effect
	row.State = "discovered"
	row.Revision++
	return c.toolRepo.Update(ctx, row, append(opts, repository.Select(query.ContractHash, query.Description, query.InputSchema, query.Effect, query.State, query.Revision))...)
}

// findToolPolicy 查询租户安装中已审核的稳定工具键。
func (c *AiPluginCase) findToolPolicy(ctx context.Context, installationID int64, key string) (*models.AiPluginToolPolicy, error) {
	query := c.policyRepo.Query(ctx).AiPluginToolPolicy
	opts := []repository.QueryOption{repository.Where(query.InstallationID.Eq(installationID)), repository.Where(query.ToolKey.Eq(key))}
	return c.policyRepo.Find(ctx, opts...)
}

// failConnection 只在原修订仍有效时登记失败，绝不让迟到的网络响应复活已撤销账号。
func (c *AiPluginCase) failConnection(ctx context.Context, connection *models.AiPluginConnection, state, message string) error {
	return c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		query := c.connectionRepo.Query(txCtx).AiPluginConnection
		var locked *models.AiPluginConnection
		locked, err = c.connectionRepo.Find(txCtx, repository.Where(query.ID.Eq(connection.ID)), repository.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if locked.Revision != connection.Revision {
			return errorsx.Conflict("连接已变化，请刷新状态")
		}
		locked.State = state
		locked.LastError = message
		locked.Revision++
		err = c.saveConnection(txCtx, locked)
		if err != nil {
			return err
		}
		*connection = *locked
		return nil
	})
}

// pluginVisible 允许本租户管理员审查个人目录元数据，账号和执行权限仍独立校验。
func pluginVisible(row *models.AiPlugin, identity *authdata.UserTokenPayload) bool {
	return row.Visibility == "system" || (row.TenantID == identity.TenantId && (row.Visibility == "tenant" || (row.Visibility == "private" && (row.OwnerUserID == identity.UserId || identity.RoleCode == "tenant" || pluginPlatform(identity)))))
}

// pluginCanUse 将个人定义使用权始终限制在本人，不因管理员可审查目录而扩大。
func pluginCanUse(row *models.AiPlugin, identity *authdata.UserTokenPayload) bool {
	return pluginVisible(row, identity) && (row.Visibility != "private" || row.OwnerUserID == identity.UserId)
}

// pluginCanManageDefinition 个人定义只有本人可修改，管理员仅管理其安装及工具策略。
func pluginCanManageDefinition(row *models.AiPlugin, identity *authdata.UserTokenPayload) bool {
	if !pluginVisible(row, identity) {
		return false
	}
	if row.Visibility == "private" {
		return row.TenantID == identity.TenantId && row.OwnerUserID == identity.UserId
	}
	return pluginPlatform(identity) || (row.Visibility == "tenant" && row.TenantID == identity.TenantId && identity.RoleCode == "tenant")
}

// pluginPlatform 默认租户的 super/admin 才能修改平台安全底线。
func pluginPlatform(identity *authdata.UserTokenPayload) bool {
	return identity.TenantId == 1 && (identity.RoleCode == "super" || identity.RoleCode == "admin")
}

// pluginBool 将协议布尔值映射为数据库开关。
func pluginBool(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// pluginInstallationDTO 转换安装的逗号终端策略。
func pluginInstallationDTO(row *models.AiPluginInstallation) *basev1.AiPluginInstallation {
	return &basev1.AiPluginInstallation{Id: strconv.FormatInt(row.ID, 10), PluginId: strconv.FormatInt(row.PluginID, 10), Enabled: row.Enabled == 1, Terminals: strings.FieldsFunc(row.Terminals, func(value rune) bool { return value == ',' }), Revision: row.Revision}
}

// sealPluginCredential 复用SecretCrypto信封与宿主派生密钥，将密文绑定具体租户账号。
func sealPluginCredential(ctx context.Context, row *models.AiPluginConnection, value dto.AiPluginCredential) (string, error) {
	var err error
	key := sdk.Runtime.GetKey()
	if key == nil {
		return "", errorsx.Internal("连接凭据加密密钥未初始化")
	}
	var derived []byte
	derived, err = key.Derive(ctx, "kratos-admin:ai-plugin:credential")
	if err != nil {
		return "", err
	}
	var raw []byte
	raw, err = json.Marshal(value)
	if err != nil {
		return "", err
	}
	return secretcrypto.EncryptFieldEnvelope(derived, fmt.Sprintf("ai_plugin_connection:%d:%d:%d", row.TenantID, row.OwnerUserID, row.ID), string(raw))
}

// openPluginCredential 仅在服务端连接和调用边界解密，不向DTO、模型或检查点返回。
func openPluginCredential(ctx context.Context, row *models.AiPluginConnection) (dto.AiPluginCredential, error) {
	var err error
	var value dto.AiPluginCredential
	key := sdk.Runtime.GetKey()
	if key == nil {
		return value, errorsx.Internal("连接凭据加密密钥未初始化")
	}
	var derived []byte
	derived, err = key.Derive(ctx, "kratos-admin:ai-plugin:credential")
	if err != nil {
		return value, err
	}
	var raw string
	raw, err = secretcrypto.DecryptFieldEnvelope(derived, fmt.Sprintf("ai_plugin_connection:%d:%d:%d", row.TenantID, row.OwnerUserID, row.ID), row.Credential)
	if err != nil {
		return value, err
	}
	err = json.Unmarshal([]byte(raw), &value)
	return value, err
}

// pluginConnectionDTO 公开账号状态与归属，排除所有令牌和加密信封。
func pluginConnectionDTO(row *models.AiPluginConnection, identity *authdata.UserTokenPayload) *basev1.AiPluginConnection {
	result := &basev1.AiPluginConnection{Id: strconv.FormatInt(row.ID, 10), PluginId: strconv.FormatInt(row.PluginID, 10), Label: row.Label, AuthType: row.AuthType, State: row.State, Sharing: row.Sharing, Scopes: row.Scopes, ExpiresAt: row.ExpiresAt, Revision: row.Revision, LastError: row.LastError, OwnerUserId: row.OwnerUserID}
	result.CanManage = (identity == nil || identity.UserId == row.OwnerUserID)
	return result
}

// preferredPluginConnection 在历史重复记录中优先保留已连接账号，否则保留调用方排序后的第一条。
func preferredPluginConnection(rows []*models.AiPluginConnection) *models.AiPluginConnection {
	var preferred *models.AiPluginConnection
	for _, row := range rows {
		if row == nil {
			continue
		}
		if preferred == nil || row.State == "connected" && preferred.State != "connected" {
			preferred = row
		}
	}
	return preferred
}

// pluginConnectionBusy 判断连接是否仍处于进行中或已可用，避免重复创建同一账号连接。
func pluginConnectionBusy(state string) bool {
	return state == "connected" || state == "checking" || state == "authorizing"
}

// pluginConnectionOwnerKey 返回同一租户用户下插件连接的去重键。
func pluginConnectionOwnerKey(pluginID, ownerUserID int64) string {
	return strconv.FormatInt(pluginID, 10) + ":" + strconv.FormatInt(ownerUserID, 10)
}

// pluginOAuthConfig 使用平台预注册的公开PKCE客户端，不使用登录OAuth配置。
func pluginOAuthConfig(config *plugin.OAuthConfig) *oauth2.Config {
	return &oauth2.Config{ClientID: config.ClientID, RedirectURL: config.RedirectURL, Scopes: config.Scopes, Endpoint: oauth2.Endpoint{AuthURL: config.AuthorizationURL, TokenURL: config.TokenURL, AuthStyle: oauth2.AuthStyleInParams}}
}

// marshalXbergExtractArguments 构造 Xberg extract 的 bytes 输入，避免把字节数组编码成 base64 字符串。
func marshalXbergExtractArguments(fileName string, content []byte) (string, error) {
	bytesValue := make([]int, len(content))
	for index, value := range content {
		bytesValue[index] = int(value)
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName)))
	if mimeType == "" {
		mimeType = http.DetectContentType(content)
	}
	arguments, err := json.Marshal(map[string]any{
		"input": map[string]any{
			"kind":      "bytes",
			"bytes":     bytesValue,
			"mime_type": mimeType,
			"filename":  filepath.Base(fileName),
		},
	})
	if err != nil {
		return "", fmt.Errorf("构造Xberg抽取参数失败: %w", err)
	}
	return string(arguments), nil
}

// parseXbergExtractResult 只接受 Xberg extract 约定的 results[].content 文本。
func parseXbergExtractResult(result *mcp.CallToolResult) (string, error) {
	if result == nil || result.IsError {
		return "", fmt.Errorf("远端返回错误结果")
	}
	var candidates [][]byte
	if result.StructuredContent != nil {
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return "", fmt.Errorf("编码结构化抽取结果失败: %w", err)
		}
		candidates = append(candidates, raw)
	}
	for _, item := range result.Content {
		textContent, ok := item.(*mcp.TextContent)
		if ok && strings.TrimSpace(textContent.Text) != "" {
			candidates = append(candidates, []byte(textContent.Text))
		}
	}
	var err error
	for _, raw := range candidates {
		var output struct {
			Results []struct {
				Content string `json:"content"`
			} `json:"results"`
			Errors  []json.RawMessage `json:"errors"`
			Summary json.RawMessage   `json:"summary"`
		}
		if err = json.Unmarshal(raw, &output); err != nil {
			continue
		}
		if len(output.Results) == 0 || len(output.Summary) == 0 || len(output.Errors) > 0 {
			continue
		}
		contents := make([]string, 0, len(output.Results))
		valid := true
		for _, item := range output.Results {
			text := strings.TrimSpace(item.Content)
			if text == "" {
				valid = false
				break
			}
			contents = append(contents, text)
		}
		if valid {
			return strings.Join(contents, "\n\n"), nil
		}
	}
	return "", fmt.Errorf("未发现有效的 results[].content 文本")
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

// callResolvedMCPTool 在已复核的连接上转换审批参数并且只发起一次工具调用。
func callResolvedMCPTool(ctx context.Context, session *mcp.ClientSession, ref dto.AiPluginResolvedTool, arguments string) (*mcp.CallToolResult, error) {
	var err error
	if ref.ReportPDF {
		arguments, err = renderGotenbergReportArguments(arguments, ref.Snapshot.InputSchema)
		if err != nil {
			return nil, errorsx.InvalidArgument("报告参数无法渲染或不符合远端html_to_pdf契约").WithCause(err)
		}
	} else {
		arguments = decorateGotenbergPdfArguments(ref.Plugin.Code, ref.Snapshot.SourceName, arguments)
	}
	var values map[string]any
	err = json.Unmarshal([]byte(arguments), &values)
	if err != nil {
		return nil, err
	}
	var result *mcp.CallToolResult
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: ref.Snapshot.SourceName, Arguments: values})
	if err != nil {
		if errors.Is(err, plugin.ErrReauthorizationRequired) {
			return nil, err
		}
		return nil, errorsx.Internal("远端操作结果未知，请核对外部系统；本系统不会自动重试").WithCause(middleware.ErrToolOutcomeUnknown)
	}
	return restoreGotenbergPDFFilename(ref.Plugin.Code, ref.Snapshot.SourceName, arguments, result), nil
}

// renderGotenbergReportArguments 将结构化报告参数转换为一次性的远端 html_to_pdf 调用参数。
func renderGotenbergReportArguments(arguments, remoteSchema string) (string, error) {
	htmlContent, filename, err := report.Render(arguments)
	if err != nil {
		return "", err
	}
	var raw []byte
	raw, err = json.Marshal(map[string]string{"html_content": htmlContent, "filename": filename})
	if err != nil {
		return "", err
	}
	result := string(raw)
	if err = plugin.ValidateArguments(remoteSchema, result); err != nil {
		return "", err
	}
	return result, nil
}

// deriveGotenbergReportTool 为已审核且支持中文文件名的 html_to_pdf 快照派生结构化报告工具。
func deriveGotenbergReportTool(ref dto.AiPluginResolvedTool) (dto.AiPluginResolvedTool, bool) {
	if ref.Plugin.Source != "MCP" || ref.Plugin.Code != "gotenberg" || ref.Snapshot.SourceName != "html_to_pdf" {
		return dto.AiPluginResolvedTool{}, false
	}
	var schema jsonschema.Schema
	err := json.Unmarshal([]byte(ref.Snapshot.InputSchema), &schema)
	if err != nil || schema.Properties == nil || schema.Properties.Len() == 0 {
		return dto.AiPluginResolvedTool{}, false
	}
	if _, ok := schema.Properties.Get("html_content"); !ok {
		return dto.AiPluginResolvedTool{}, false
	}
	err = plugin.ValidateArguments(ref.Snapshot.InputSchema, `{"html_content":"<html><body>报告</body></html>","filename":"日报.pdf"}`)
	if err != nil {
		return dto.AiPluginResolvedTool{}, false
	}
	// 仅替换模型侧的契约；连接、策略、远端名称和审批快照保持原样。
	sum := sha256.Sum256([]byte("report:" + ref.Name))
	ref.Name = "mcp_" + hex.EncodeToString(sum[:24])
	ref.ReportPDF = true
	contract := sha256.Sum256([]byte(report.Description + report.Schema))
	ref.Revision += ":report:" + hex.EncodeToString(contract[:])
	return ref, true
}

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

// restoreGotenbergPDFFilename 同步结构化和文本结果中的中文文件名，保留远端返回的有效期等元数据。
func restoreGotenbergPDFFilename(code, sourceName, arguments string, result *mcp.CallToolResult) *mcp.CallToolResult {
	if code != "gotenberg" || result == nil || result.IsError || sourceName != "markdown_to_pdf" && sourceName != "html_to_pdf" {
		return result
	}
	var values map[string]any
	err := json.Unmarshal([]byte(arguments), &values)
	if err != nil {
		return result
	}
	filename, _ := values["filename"].(string)
	if filename == "" && sourceName == "markdown_to_pdf" {
		filename, _ = values["title"].(string)
	}
	filename = normalizeGotenbergPDFFilename(filename)
	if filename == "" {
		return result
	}
	if payload, ok := result.StructuredContent.(map[string]any); ok {
		if url, ok := payload["download_url"].(string); ok && url != "" {
			payload["filename"] = filename
		}
	}
	for _, content := range result.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		var payload map[string]any
		decoder := json.NewDecoder(strings.NewReader(text.Text))
		decoder.UseNumber()
		if err = decoder.Decode(&payload); err != nil || strings.TrimSpace(text.Text[decoder.InputOffset():]) != "" {
			continue
		}
		if url, ok := payload["download_url"].(string); !ok || url == "" {
			continue
		}
		payload["filename"] = filename
		var raw []byte
		raw, err = json.Marshal(payload)
		if err != nil {
			continue
		}
		text.Text = string(raw)
	}
	return result
}

// normalizeGotenbergPDFFilename 保留 Unicode 展示名并阻断路径穿越及控制字符。
func normalizeGotenbergPDFFilename(filename string) string {
	filename = path.Base(strings.ReplaceAll(filename, `\`, "/"))
	filename = strings.Map(func(char rune) rune {
		if char < 0x20 || char == 0x7f {
			return -1
		}
		return char
	}, filename)
	if filename == "" || filename == "." || filename == ".." {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".pdf") {
		filename += ".pdf"
	}
	return filename
}

// paginateAiPluginTools 按请求页码裁剪已完成权限过滤的工具快照；页大小为零时保留全量兼容行为。
func paginateAiPluginTools(items []*models.AiPluginTool, pageNum, pageSize int64) []*models.AiPluginTool {
	if pageSize <= 0 {
		return items
	}
	if pageNum < 1 {
		pageNum = 1
	}
	total := int64(len(items))
	maxPage := (total + pageSize - 1) / pageSize
	if total == 0 || pageNum > maxPage {
		return nil
	}
	start := (pageNum - 1) * pageSize
	end := min(start+pageSize, total)
	return items[int(start):int(end)]
}

// inferMCPToolEffect 根据工具名称和描述推断默认读写效果；无法命中写操作词时按读取处理。
// shortcut: 关键词无法覆盖复杂业务语义，后续仍可在工具策略中人工调整。
func inferMCPToolEffect(name, description string) string {
	content := strings.ToLower(name + " " + description)
	for _, keyword := range []string{
		"create", "update", "delete", "remove", "clear", "write", "send", "upload", "convert", "generate", "render", "merge", "execute", "run", "warm", "publish", "save", "set",
		"创建", "更新", "删除", "移除", "清除", "写入", "发送", "上传", "转换", "生成", "渲染", "合并", "执行", "运行", "预热", "发布", "保存", "设置",
	} {
		if strings.Contains(content, keyword) {
			return "write"
		}
	}
	return "read"
}
