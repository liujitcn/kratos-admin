//go:build wireinject

package module

import (
	"github.com/google/wire"
	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	"github.com/liujitcn/kratos-admin/backend/internal/biz"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/scripting"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin/codegen"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin/logstream"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin/sse"
	configProvider "github.com/liujitcn/kratos-admin/backend/internal/config"
	"github.com/liujitcn/kratos-admin/backend/internal/data"
	"github.com/liujitcn/kratos-admin/backend/internal/server"
	logmiddleware "github.com/liujitcn/kratos-admin/backend/internal/server/middleware/log"
	"github.com/liujitcn/kratos-admin/backend/internal/service"
	"github.com/liujitcn/kratos-admin/backend/internal/task"
	"github.com/liujitcn/kratos-admin/backend/pkg/aiautomation"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-admin/backend/pkg/projectaccess"
	coreBiz "github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/job"
	"github.com/liujitcn/kratos-core/module"
	"github.com/liujitcn/kratos-core/queue"
	"github.com/liujitcn/kratos-core/resource/i18n"
	"github.com/liujitcn/kratos-core/resource/migration"
	"github.com/liujitcn/kratos-core/resource/openapi"
	coreSSE "github.com/liujitcn/kratos-core/sse"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	authnEngine "github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/authz/engine"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/transport/mqtt"
)

// BuildModules 使用宿主共享的任务管理器装配 Admin 协议服务。
func BuildModules(
	registry *model.Registry,
	dispatcher *aiautomation.Dispatcher,
	migrations *migration.Migration,
	config *configv1.Bootstrap,
	databases map[string]*gorm.Client,
	baseCase *coreBiz.BaseCase,
	authorizer engine.Engine,
	authenticator authnEngine.Authenticator,
	userToken *authData.UserToken,
	jobRuntime *job.Job,
	sseRuntime *coreSSE.SSE,
	catalog *i18n.I18n,
	openAPIRuntime *openapi.OpenAPI,
	redactResolver *kit.RedactPolicyResolver,
	rateLimitResolver *kit.RateLimitPolicyResolver,
	progressManager *codegen.Manager,
	lifecycle *projectaccess.Lifecycle,
	mqttServer *mqtt.Server,
) (module.Modules, func(), error) {
	panic(wire.Build(
		ParseAdminAgentTools,
		ParseAppAgentTools,
		configProvider.ProviderSet,
		logstream.DefaultHub,
		NewModules,
		biz.ProviderSet,
		bi.NewRegistry,
		biz.MessageProviderSet,
		data.ProviderSet,
		service.ProviderSet,
		server.ProviderSet,
		scripting.ProviderSet,
	))
}

// BuildTasks 通过最小依赖集合装配 Admin 定时任务。
func BuildTasks(
	registry *model.Registry,
	dispatcher *aiautomation.Dispatcher,
	databases map[string]*gorm.Client,
	baseCase *coreBiz.BaseCase,
	catalog *i18n.I18n,
	sseRuntime *coreSSE.SSE,
) (job.Tasks, func(), error) {
	panic(wire.Build(
		data.ProviderSet,
		ai.NewModelTranslator,
		scripting.ProviderSet,
		biz.MessageProviderSet,
		task.ProviderSet,
	))
}

// BuildStreams 使用与协议服务相同的任务管理器装配 Admin SSE 流。
func BuildStreams(
	progressManager *codegen.Manager,
	databases map[string]*gorm.Client,
	baseCase *coreBiz.BaseCase,
	catalog *i18n.I18n,
	mqttServer *mqtt.Server,
) (coreSSE.Streams, func(), error) {
	panic(wire.Build(
		data.ProviderSet,
		sse.ProviderSet,
	))
}

// BuildQueueConsumers 装配 Admin 队列消费者集合。
func BuildQueueConsumers(
	databases map[string]*gorm.Client,
	baseCase *coreBiz.BaseCase,
	sseRuntime *coreSSE.SSE,
) (queue.Consumers, func(), error) {
	panic(wire.Build(
		data.ProviderSet,
		biz.MessageProviderSet,
		logmiddleware.NewConsumer,
		NewMQTTMessageConsumer,
		NewQueueConsumers,
	))
}
