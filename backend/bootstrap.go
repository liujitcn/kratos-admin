package backend

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/report"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-admin/backend/pkg/aiautomation"
	"github.com/liujitcn/kratos-admin/backend/pkg/aiplugin"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-admin/backend/pkg/mqtt"
	"github.com/liujitcn/kratos-admin/backend/pkg/projectaccess"

	"github.com/google/wire"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/job"
	"github.com/liujitcn/kratos-core/module"
	"github.com/liujitcn/kratos-core/queue"
	"github.com/liujitcn/kratos-core/resource/i18n"
	"github.com/liujitcn/kratos-core/resource/migration"
	"github.com/liujitcn/kratos-core/resource/openapi"
	"github.com/liujitcn/kratos-core/sse"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	authnEngine "github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/authz/engine"
	"github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/broker"
	"github.com/liujitcn/kratos-kit/database/gorm"
	mqtttransport "github.com/liujitcn/kratos-kit/transport/mqtt"

	"github.com/liujitcn/kratos-admin/backend/adapter/core"
	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	mqttbiz "github.com/liujitcn/kratos-admin/backend/internal/biz/mqtt"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin/codegen"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin/logstream"
	admindata "github.com/liujitcn/kratos-admin/backend/internal/data"
	adminModule "github.com/liujitcn/kratos-admin/backend/internal/module"
)

// CodeGenManager 表示宿主内服务与 SSE 共享的代码生成任务管理器。
type CodeGenManager = codegen.Manager

// AdminResources 表示 Admin 提供的静态资源集合。
type AdminResources module.Resources

// AdminModules 表示 Admin 提供的协议模块集合。
type AdminModules module.Modules

// AIResponseBlockRule 描述一条按工具结果注入结构化引导块的规则。
type AIResponseBlockRule = ai.ResponseBlockRule

// RegisterAgentTools 将宿主业务工具注册到 Admin AI 运行时，未装配运行时模块时跳过。
func (modules AdminModules) RegisterAgentTools(terminal string, tools ...agent.Tool) error {
	for _, item := range modules {
		registrar, ok := item.(interface {
			RegisterAgentTools(string, ...agent.Tool) error
		})
		if !ok {
			continue
		}
		return registrar.RegisterAgentTools(terminal, tools...)
	}
	return nil
}

// RegisterAIResponseBlockRule 注册宿主业务提供的 AI 响应块规则。
func (modules AdminModules) RegisterAIResponseBlockRule(rule AIResponseBlockRule) error {
	for _, item := range modules {
		registrar, ok := item.(interface {
			RegisterAIResponseBlockRule(AIResponseBlockRule) error
		})
		if !ok {
			continue
		}
		return registrar.RegisterAIResponseBlockRule(rule)
	}
	return nil
}

// RegisterAIPlugin 显式装配本地插件，未装配插件模块时跳过。
func (modules AdminModules) RegisterAIPlugin(manifest aiplugin.Manifest) error {
	for _, item := range modules {
		registrar, ok := item.(interface{ RegisterAIPlugin(aiplugin.Manifest) error })
		if ok {
			return registrar.RegisterAIPlugin(manifest)
		}
	}
	return nil
}

// RegisterReportBuilder 注册宿主只读报告构建器，构建结果依次为标准报告、证据摘要和授权快照。
func (modules AdminModules) RegisterReportBuilder(name string, description string, build func(context.Context, string, func(context.Context, string, string) (string, error)) (string, string, string, error), recheck func(context.Context, string, func(context.Context, string, string) (string, error)) error) error {
	for _, item := range modules {
		if registrar, ok := item.(interface{ RegisterReportBuilder(report.Builder) error }); ok {
			return registrar.RegisterReportBuilder(report.Builder{Name: name, Description: description, Build: build, Recheck: recheck})
		}
	}
	return nil
}

// RegisterBiSourceAdapters 注册宿主业务提供的 BI 数据源 Adapter，未装配 BI 模块时跳过。
func (modules AdminModules) RegisterBiSourceAdapters(adapters ...bi.SourceAdapter) error {
	for _, item := range modules {
		registrar, ok := item.(interface {
			RegisterBiSourceAdapters(...bi.SourceAdapter) error
		})
		if !ok {
			continue
		}
		return registrar.RegisterBiSourceAdapters(adapters...)
	}
	return nil
}

// InitializeSensitiveStorage 在受控启动阶段为宿主模型补齐存量加密，沿用 Admin 的策略和密钥。
func (modules AdminModules) InitializeSensitiveStorage(ctx context.Context, models ...any) error {
	for _, item := range modules {
		if initializer, ok := item.(interface {
			InitializeSensitiveStorage(context.Context, ...any) error
		}); ok {
			return initializer.InitializeSensitiveStorage(ctx, models...)
		}
	}
	return errors.New("敏感字段运行时模块未注册")
}

// AdminTasks 表示 Admin 提供的定时任务集合。
type AdminTasks job.Tasks

// AdminStreams 表示 Admin 提供的 SSE 业务流集合。
type AdminStreams sse.Streams

// AdminConsumers 表示 Admin 提供的队列消费者集合。
type AdminConsumers queue.Consumers

// StructuredModels 为宿主业务提供与 AI 助手共享的数据库模型快照。
type StructuredModels struct {
	registry *model.Registry
}

// NewStructuredModels 创建由管理模块在启动和配置变更时刷新的模型注册表。
func NewStructuredModels() *StructuredModels {
	return &StructuredModels{registry: model.NewRegistry()}
}

// DefaultRunner 为一次结构化任务选取当前首个启用的聊天模型，无可用模型时返回禁用的运行器。
func (m *StructuredModels) DefaultRunner() *agent.StructuredRunner {
	return agent.NewStructuredRunner(m.registry.DefaultChatClient())
}

// ProviderSet 提供可被外部 Core 宿主复用的 Backend 业务、模块和运行时能力。
//
// 外部项目将本集合与其他业务模块的具名贡献合并后，再交给 kratos-core.ProviderSet
// 统一创建 HTTP、gRPC、MCP、SSE、队列、定时任务和 MQTT 运行时。
var ProviderSet = wire.NewSet(
	NewStructuredModels,
	aiautomation.NewDispatcher,
	core.ProviderSet,
	kit.ProviderSet,
	NewCodeGenManager,
	NewModuleResources,
	NewModules,
	NewTasks,
	NewStreams,
	NewQueueConsumers,
)

// NewCodeGenManager 在公开边界创建共享任务管理器，避免宿主 Wire 导入内部实现包。
func NewCodeGenManager() *CodeGenManager {
	return codegen.NewManager()
}

// NewModuleResources 返回 Backend 提供给 Core 的模型、迁移、文档、OpenAPI 和语言资源。
func NewModuleResources() AdminResources {
	return AdminResources(adminModule.NewModuleResources())
}

// NewModules 使用宿主共享任务管理器创建 Backend 注册到 Core 的协议模块集合。
//
// Core 提供迁移就绪对象、数据库客户端、BaseCase、Job、SSE、国际化和 OpenAPI 运行时，
// Admin 注册默认库的共享查询表，并在迁移完成后初始化脱敏与限流策略解析器。
// 业务依赖在 Backend 内部完成装配，避免外部项目的生成代码引用 backend/internal 包。
func NewModules(
	models *StructuredModels,
	dispatcher *aiautomation.Dispatcher,
	migrations *migration.Migration,
	config *configv1.Bootstrap,
	databases map[string]*gorm.Client,
	baseCase *biz.BaseCase,
	authorizer engine.Engine,
	authenticator authnEngine.Authenticator,
	userToken *data.UserToken,
	jobRuntime *job.Job,
	sseRuntime *sse.SSE,
	catalog *i18n.I18n,
	openAPIRuntime *openapi.OpenAPI,
	redactResolver *kit.RedactPolicyResolver,
	rateLimitResolver *kit.RateLimitPolicyResolver,
	progressManager *CodeGenManager,
	lifecycle *projectaccess.Lifecycle,
	mqttServer *mqtttransport.Server,
) (AdminModules, func(), error) {
	err := admindata.RegisterDataScopeExcludes(databases)
	if err != nil {
		return nil, nil, fmt.Errorf("注册共享表查询数据范围失败: %w", err)
	}
	// 迁移完成后再加载策略和绑定存储回调，构造适配器时不查询尚未创建的表。
	err = redactResolver.Initialize(context.Background())
	if err != nil {
		return nil, nil, err
	}
	err = logstream.InitializeRuntimeLogging()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "启动运行日志采集失败: %v\n", err)
	}
	if mqttServer != nil {
		mqttServer.SetRecorder(mqttbiz.NewMessageRecorder())
		mqttConfig := config.GetServer().GetMqtt()
		if mqttConfig != nil && mqttConfig.GetRecordAll() {
			err = mqttServer.Register(mqtttransport.NewRegistration(
				"#",
				func(context.Context, broker.Event) error { return nil },
				nil,
				mqtttransport.WithQoS(1),
				mqtttransport.WithNoLocal(true),
			))
			if err != nil {
				return nil, nil, fmt.Errorf("注册 MQTT 全主题审计订阅失败: %w", err)
			}
		}
	}
	var modules module.Modules
	var cleanup func()
	modules, cleanup, err = adminModule.BuildModules(models.registry, dispatcher, migrations, config, databases, baseCase, authorizer, authenticator, userToken, jobRuntime, sseRuntime, catalog, openAPIRuntime, redactResolver, rateLimitResolver, progressManager, lifecycle, mqttServer)
	if err != nil {
		mqtt.SetDefaultClient(nil)
		stopErr := logstream.StopConsoleCapture()
		if stopErr != nil {
			err = errors.Join(err, fmt.Errorf("恢复启动日志输出失败: %w", stopErr))
		}
	}
	if err == nil && mqttServer != nil {
		mqtt.SetDefaultClient(mqtt.NewClient(mqttServer))
	} else if err == nil {
		mqtt.SetDefaultClient(nil)
	}
	if err == nil && cleanup != nil {
		moduleCleanup := cleanup
		cleanup = func() {
			mqtt.SetDefaultClient(nil)
			moduleCleanup()
		}
	}
	return AdminModules(modules), cleanup, err
}

// NewTasks 创建 Backend 提供给 Core 调度器的定时任务集合。
func NewTasks(
	models *StructuredModels,
	dispatcher *aiautomation.Dispatcher,
	databases map[string]*gorm.Client,
	baseCase *biz.BaseCase,
	catalog *i18n.I18n,
	sseRuntime *sse.SSE,
) (AdminTasks, func(), error) {
	tasks, cleanup, err := adminModule.BuildTasks(models.registry, dispatcher, databases, baseCase, catalog, sseRuntime)
	return AdminTasks(tasks), cleanup, err
}

// NewStreams 使用宿主共享任务管理器创建 Backend SSE 业务流集合。
func NewStreams(
	progressManager *CodeGenManager,
	databases map[string]*gorm.Client,
	baseCase *biz.BaseCase,
	catalog *i18n.I18n,
	mqttServer *mqtttransport.Server,
) (AdminStreams, func(), error) {
	streams, cleanup, err := adminModule.BuildStreams(progressManager, databases, baseCase, catalog, mqttServer)
	return AdminStreams(streams), cleanup, err
}

// NewQueueConsumers 创建 Backend 提供给 Core 队列服务的消费者集合。
func NewQueueConsumers(
	databases map[string]*gorm.Client,
	baseCase *biz.BaseCase,
	sseRuntime *sse.SSE,
) (AdminConsumers, func(), error) {
	consumers, cleanup, err := adminModule.BuildQueueConsumers(databases, baseCase, sseRuntime)
	return AdminConsumers(consumers), cleanup, err
}
