package module

import (
	"context"
	"fmt"
	nethttp "net/http"
	"os"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3/log"

	admindata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"

	"github.com/go-kratos/kratos/v3/middleware"
	kratosGRPC "github.com/go-kratos/kratos/v3/transport/grpc"
	"github.com/go-kratos/kratos/v3/transport/http"
	"github.com/liujitcn/kratos-core/module"
	"github.com/liujitcn/kratos-core/queue"
	"github.com/liujitcn/kratos-core/resource/i18n"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/queue/data"
	"github.com/liujitcn/kratos-kit/secretcrypto"
	"github.com/liujitcn/kratos-kit/transport/mcp"
	"github.com/liujitcn/kratos-kit/transport/mqtt"
	"google.golang.org/grpc"

	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	basemfa "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	bibiz "github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	biz "github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin/logstream"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	mqttdata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/internal/server/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/server/bi/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/conflictmessage"
	logmiddleware "github.com/liujitcn/kratos-admin/backend/internal/server/middleware/log"
	serverlogstream "github.com/liujitcn/kratos-admin/backend/internal/server/middleware/logstream"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/oauth"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/passwordpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/securityheaders"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/sessionpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/server/rag/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/server/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/server/system/app/v1"
	adminservice "github.com/liujitcn/kratos-admin/backend/internal/service/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/aiautomation"
	pkgbi "github.com/liujitcn/kratos-admin/backend/pkg/bi"
)

// Module 聚合 Admin 注册到 Core 宿主的协议服务。
type Module struct {
	secretCrypto   *secretcrypto.Service
	baseConfigCase *biz.BaseConfigCase
	configCase     *basemfa.ConfigCase
	redactResolver *kit.RedactPolicyResolver
	baseServices   *base.Services
	adminServices  *admin.Services
	aiShortcut     *adminservice.AiShortcutService
	appServices    *app.Services
	ragServices    *rag.Services
	biServices     *bi.Services
	biRegistry     *pkgbi.Registry
	aiRuntime      *ai.Runtime
	catalog        *i18n.I18n
	aiPluginCase   *basemfa.AiPluginCase
	aiFileRepo     *mqttdata.AiFileRepository
}

var _ module.Module = (*Module)(nil)

// NewModules 创建包含 Admin 服务的模块集合。
func NewModules(
	dispatcher *aiautomation.Dispatcher,
	aiAutomationCase *basemfa.AiAutomationCase,
	baseServices *base.Services,
	adminServices *admin.Services,
	aiShortcut *adminservice.AiShortcutService,
	appServices *app.Services,
	ragServices *rag.Services,
	biServices *bi.Services,
	biRegistry *pkgbi.Registry,
	biQueryCase *bibiz.BiQueryCase,
	biQueryRecordCase *bibiz.BiQueryRecordCase,
	biSourceCase *bibiz.BiSourceCase,
	aiRuntime *ai.Runtime,
	catalog *i18n.I18n,
	baseConfigCase *biz.BaseConfigCase,
	configCase *basemfa.ConfigCase,
	aiProviderCase *biz.AiProviderCase,
	aiModelCase *biz.AiModelCase,
	baseLoginPolicyCase *biz.BaseLoginPolicyCase,
	baseUserCase *biz.BaseUserCase,
	projectGrantCase *biz.BaseTenantProjectGrantCase,
	baseOauthProviderCase *biz.BaseOauthProviderCase,
	aiFileRepo *mqttdata.AiFileRepository,
	redactResolver *kit.RedactPolicyResolver,
	rateLimitResolver *kit.RateLimitPolicyResolver,
	secretFieldStorage *kit.SecretFieldRuntime,
	mfaCase *basemfa.MfaCase,
	aiPluginCase *basemfa.AiPluginCase,
) (module.Modules, error) {
	// 迁移可能新增系统配置，模块启动前刷新缓存，避免认证策略沿用旧快照。
	var err error
	err = redactResolver.Initialize(context.Background())
	if err != nil {
		return nil, err
	}
	bibiz.ConfigureProjectAccess(biQueryCase, biQueryRecordCase, biSourceCase, projectGrantCase.EffectiveProjects)
	redactResolver.SetProjectScopeLoader(func(ctx context.Context) (gorm.ProjectScope, error) {
		tenants, err := projectGrantCase.EffectiveProjects(ctx)
		return gorm.ProjectScope{Tenants: tenants}, err
	})
	baseConfigCase.SetSecurityConfigReloader(func() error {
		config, err := loadSecurityConfig(baseConfigCase)
		if err != nil {
			return err
		}
		securityconfig.Set(config)
		return nil
	})
	err = baseConfigCase.RefreshBaseConfig(context.Background())
	if err != nil {
		return nil, err
	}
	err = baseUserCase.RenameReservedUsers(context.Background())
	if err != nil {
		return nil, err
	}
	secretCryptoService := secretcrypto.NewService(adminServices.BaseCase.Cache)
	secretFieldStorage.ConfigureConfigEncryption(runtimeconfig.SensitiveFields, secretCryptoService)
	// 脱敏存储策略已保护的表交给该策略加密，配置加密回调跳过，避免同列双重加密。
	secretFieldStorage.SetProtectedTableChecker(redactResolver.HasStoragePolicies)
	if err = secretFieldStorage.BackfillConfig(context.Background()); err != nil {
		return nil, err
	}
	// 把存量独立加密的 TOTP 密钥改写为明文，交由入库脱敏策略重新加密。
	if err = mfaCase.BackfillLegacyTotpSecrets(context.Background()); err != nil {
		return nil, err
	}
	err = aiModelCase.RefreshModels(context.Background())
	if err != nil {
		return nil, err
	}
	err = baseLoginPolicyCase.RefreshBaseLoginPolicy(context.Background())
	if err != nil {
		return nil, err
	}
	err = baseOauthProviderCase.RefreshBaseOauthProvider(context.Background())
	if err != nil {
		return nil, err
	}
	err = rateLimitResolver.Initialize(context.Background())
	if err != nil {
		return nil, err
	}
	err = logstream.InitializeRuntimeLogging()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "启动运行日志采集失败: %v\n", err)
	}
	err = aiPluginCase.SyncBuiltinTools(context.Background())
	if err != nil {
		return nil, fmt.Errorf("同步内置AI工具失败: %w", err)
	}
	dispatcher.Bind(aiAutomationCase.Dispatch)
	instance := &Module{
		baseConfigCase: baseConfigCase,
		configCase:     configCase,
		redactResolver: redactResolver,
		secretCrypto:   secretCryptoService,
		baseServices:   baseServices,
		adminServices:  adminServices,
		aiShortcut:     aiShortcut,
		appServices:    appServices,
		ragServices:    ragServices,
		biServices:     biServices,
		biRegistry:     biRegistry,
		aiRuntime:      aiRuntime,
		aiPluginCase:   aiPluginCase,
		aiFileRepo:     aiFileRepo,
		catalog:        catalog,
	}
	err = instance.InitializeSensitiveStorage(context.Background(), admindata.Models()...)
	if err != nil {
		return nil, err
	}
	return module.Modules{instance}, nil
}

// InitializeSensitiveStorage 注册宿主模型，并仅在部署显式启用时回填历史敏感数据。
func (m *Module) InitializeSensitiveStorage(ctx context.Context, models ...any) error {
	err := m.redactResolver.RegisterStorageModels(ctx, models...)
	if err != nil {
		return err
	}
	if !securityconfig.Current().BackfillSensitiveData {
		return nil
	}
	var count int64
	count, err = m.redactResolver.Backfill(ctx, models...)
	if err != nil {
		return err
	}
	defaultMigration, err := runtimeconfig.DefaultJSON(runtimeconfig.SecurityMigrationKey)
	if err != nil {
		return err
	}
	err = m.baseConfigCase.SetConfigValue(ctx, _const.BASE_CONFIG_SITE_SYSTEM, runtimeconfig.SecurityMigrationKey, defaultMigration)
	if err != nil {
		return err
	}
	securityRuntimeConfig := securityconfig.Current()
	securityRuntimeConfig.BackfillSensitiveData = false
	securityRuntimeConfig.LegacyPlaintextManifest = ""
	securityconfig.Set(securityRuntimeConfig)
	log.Info("敏感字段回填完成", "records", count)
	return nil
}

// RegisterBiSourceAdapters 注册宿主业务提供的 BI 数据源 Adapter。
func (m *Module) RegisterBiSourceAdapters(adapters ...pkgbi.SourceAdapter) error {
	for _, adapter := range adapters {
		if err := m.biRegistry.Register(adapter); err != nil {
			return err
		}
	}
	return nil
}

// RegisterAgentTools 将宿主业务工具注册到 Admin AI 运行时。
func (m *Module) RegisterAgentTools(terminal string, tools ...agent.Tool) error {
	err := m.aiRuntime.RegisterTools(terminal, tools...)
	if err != nil {
		return err
	}
	return m.aiPluginCase.SyncBuiltinTools(context.Background())
}

// RegisterAIResponseBlockRule 注册宿主业务提供的 AI 响应块规则。
func (m *Module) RegisterAIResponseBlockRule(rule ai.ResponseBlockRule) error {
	ai.RegisterResponseBlockRule(rule)
	return nil
}

// NewQueueConsumers 提供 Admin 自身投递事件的队列消费者集合。
func NewQueueConsumers(baseMessageCase *biz.BaseMessageCase, logConsumer data.ConsumerFunc, mqttMessageConsumer mqttMessageConsumer) queue.Consumers {
	return queue.Consumers{
		{Stream: "base.message.schedule", Handler: baseMessageCase.HandleScheduledMessage},
		{Stream: "base.message.dispatch", Handler: baseMessageCase.HandleDispatchMessage},
		{Stream: logmiddleware.AdminEventStream(), Handler: logConsumer},
		{Stream: "base.mqtt.message", Handler: data.ConsumerFunc(mqttMessageConsumer)},
	}
}

// NewMQTTMessageConsumer 创建 MQTT 消息记录消费者。
func NewMQTTMessageConsumer(repository *mqttdata.MqttMessageRepository) mqttMessageConsumer {
	return mqttMessageConsumer(func(message data.Message) error {
		record, err := queue.Decode[mqtt.MessageRecord](message)
		if err != nil {
			return err
		}
		createdAt := time.UnixMilli(record.CreatedAt)
		if record.CreatedAt <= 0 {
			createdAt = time.Now()
		}
		payloadSize := record.PayloadSize
		if payloadSize == 0 {
			payloadSize = int64(len(record.PayloadRaw))
		}
		payloadRaw := append([]byte{}, record.PayloadRaw...)
		err = repository.Create(context.Background(), &models.MqttMessage{
			Direction:     record.Direction,
			Topic:         record.Topic,
			PayloadRaw:    payloadRaw,
			PayloadJSON:   record.PayloadJSON,
			PayloadSize:   payloadSize,
			PayloadFormat: record.PayloadFormat,
			Qos:           int32(record.QoS),
			Retained:      boolToInt32(record.Retained),
			DuplicateFlag: boolToInt32(record.Duplicate),
			MessageID:     record.MessageID,
			Status:        record.Status,
			ErrorMessage:  record.ErrorMessage,
			LatencyMs:     record.LatencyMs,
			CreatedAt:     createdAt,
			HandledAt:     record.HandledAt,
		})
		return err
	})
}

type mqttMessageConsumer data.ConsumerFunc

// boolToInt32 将布尔消息属性转换为数据库标志值。
func boolToInt32(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// RegisterGRPC 注册 Admin 的全部 gRPC 服务及会话协议校验。
func (m *Module) RegisterGRPC(registrar grpc.ServiceRegistrar) {
	if server, ok := registrar.(*kratosGRPC.Server); ok {
		policyMiddleware := passwordpolicy.NewMiddleware(m.adminServices.BaseUserRepository, m.adminServices.BaseCase.Cache)
		sessionMiddleware := sessionpolicy.NewMiddleware(m.adminServices.BaseCase, m.adminServices.UserToken)
		agreementMiddleware := sessionpolicy.NewAgreementMiddleware(m.configCase.CheckAdminAgreement, m.configCase.CheckWechatAgreement)
		// Core 默认按错误原因选择通用文案，先补充冲突错误的原始消息键和接口位置。
		server.Use("/*", middleware.Chain(m.adminServices.LogMiddleware, sessionMiddleware, agreementMiddleware, policyMiddleware, conflictmessage.NewConflictMessageKeyMiddleware(), m.secretCrypto.Middleware()))
		server.Use("/system.admin.v1.RuntimeLogService/*", middleware.Chain(m.adminServices.LogMiddleware, sessionMiddleware, policyMiddleware, serverlogstream.RuntimeAccessMiddleware(), conflictmessage.NewConflictMessageKeyMiddleware()))
	}
	m.baseServices.RegisterGRPC(registrar)
	m.adminServices.RegisterGRPC(registrar)
	adminv1.RegisterAiShortcutServiceServer(registrar, adminv1.RedactedAiShortcutServiceServer(m.aiShortcut))
	m.appServices.RegisterGRPC(registrar)
	m.ragServices.RegisterGRPC(registrar)
	m.biServices.RegisterGRPC(registrar)
}

// RegisterHTTP 注册 Admin 的全部 HTTP 服务及会话协议校验，并把根路径重定向到管理端 SPA 入口。
func (m *Module) RegisterHTTP(server *http.Server) {
	// 静态目录只注册 /admin 等子目录路由，根路径补一条跳转，避免直接访问端口时 404。
	server.Handle("/", nethttp.RedirectHandler("/admin", nethttp.StatusFound))
	m.baseServices.RegisterHTTP(server)
	m.adminServices.RegisterHTTP(server)
	adminv1.RegisterAiShortcutServiceHTTPServer(server, adminv1.RedactedAiShortcutServiceServer(m.aiShortcut))
	m.appServices.RegisterHTTP(server)
	m.ragServices.RegisterHTTP(server)
	m.biServices.RegisterHTTP(server)
	policyMiddleware := passwordpolicy.NewMiddleware(m.adminServices.BaseUserRepository, m.adminServices.BaseCase.Cache)
	sessionMiddleware := sessionpolicy.NewMiddleware(m.adminServices.BaseCase, m.adminServices.UserToken)
	agreementMiddleware := sessionpolicy.NewAgreementMiddleware(m.configCase.CheckAdminAgreement, m.configCase.CheckWechatAgreement)
	// Kratos matcher 对同一 selector 是整体替换而非追加，全局链必须一次性注册完整，
	// 否则会覆盖 adminServices 已注册的审计、会话与策略中间件。
	server.Use("/*", middleware.Chain(
		oauth.NewIPMiddleware(m.adminServices.OauthClientRepository),
		oauth.NewClientMiddleware(m.adminServices.OauthClientRepository, m.adminServices.BaseAPICase),
		m.adminServices.LogMiddleware,
		sessionMiddleware,
		agreementMiddleware,
		policyMiddleware,
		conflictmessage.NewConflictMessageKeyMiddleware(),
		m.secretCrypto.Middleware(),
	))
	server.Use("/system.admin.v1.RuntimeLogService/*", middleware.Chain(
		oauth.NewIPMiddleware(m.adminServices.OauthClientRepository),
		oauth.NewClientMiddleware(m.adminServices.OauthClientRepository, m.adminServices.BaseAPICase),
		m.adminServices.LogMiddleware,
		sessionMiddleware,
		agreementMiddleware,
		policyMiddleware,
		serverlogstream.RuntimeAccessMiddleware(),
		conflictmessage.NewConflictMessageKeyMiddleware(),
	))
	// 外部开放授权接口需要在 Proto HTTP 绑定前解密请求体，并在响应写出前加密数据。
	// 模块路由已全部注册，包裹底层 Handler 可以覆盖所有动态生成的 HTTP 路由。
	server.Server.Handler = securityheaders.NewHandler(oauth.NewCryptoFilter(
		m.adminServices.OauthClientRepository,
		m.adminServices.Authenticator,
		m.catalog,
	)(protectStaticFileAccess(
		blockStaticDirectoryListing(server.Server.Handler),
		m.adminServices.BaseFileRepository,
		m.aiFileRepo,
		m.adminServices.BaseCase.OSS,
		m.adminServices.Authenticator,
		m.adminServices.UserToken,
	)))
}

// blockStaticDirectoryListing 阻止本地 OSS 静态路由返回目录索引，同时保留精确文件访问。
func blockStaticDirectoryListing(handler nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(writer nethttp.ResponseWriter, request *nethttp.Request) {
		if strings.HasPrefix(request.URL.Path, "/data/") && strings.HasSuffix(request.URL.Path, "/") {
			nethttp.NotFound(writer, request)
			return
		}
		handler.ServeHTTP(writer, request)
	})
}

// RegisterMCP 注册 Admin 的全部 MCP 工具。
func (m *Module) RegisterMCP(server *mcp.Server) {
	m.baseServices.RegisterMCP(server)
	m.adminServices.RegisterMCP(server)
	m.appServices.RegisterMCP(server)
	m.ragServices.RegisterMCP(server)
	m.biServices.RegisterMCP(server)
}
