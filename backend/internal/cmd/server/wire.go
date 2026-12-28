//go:build wireinject

package main

import (
	"github.com/go-kratos/kratos/v3"
	"github.com/google/wire"
	"github.com/liujitcn/kratos-admin/backend"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/sessionpolicy"
	"github.com/liujitcn/kratos-admin/backend/pkg/projectaccess"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/config"
	"github.com/liujitcn/kratos-core/data"
	"github.com/liujitcn/kratos-core/job"
	"github.com/liujitcn/kratos-core/mcp"
	"github.com/liujitcn/kratos-core/module"
	"github.com/liujitcn/kratos-core/mqtt"
	"github.com/liujitcn/kratos-core/queue"
	"github.com/liujitcn/kratos-core/resource"
	"github.com/liujitcn/kratos-core/server"
	"github.com/liujitcn/kratos-core/sse"
	"github.com/liujitcn/kratos-kit/bootstrap"
)

// hostProviderSet 将 Admin 的具名贡献收口为 Core 最终集合。
var hostProviderSet = wire.NewSet(
	projectaccess.NewLifecycle,
	provideResources,
	provideModules,
	provideTasks,
	provideStreams,
	provideConsumers,
)

// NewApp 组装宿主与 Core 组件，为原生 SSE 使用与 RPC 一致的会话用途校验。
func NewApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	panic(wire.Build(
		config.ProviderSet, biz.ProviderSet, module.ProviderSet, data.ProviderSet, resource.ProviderSet,
		queue.ProviderSet, job.ProviderSet, mcp.ProviderSet, mqtt.ProviderSet, server.ProviderSet,
		sse.NewRegistry, sessionpolicy.NewStreamResolver, sse.NewServer, sse.NewSSE, provideApp,
		backend.ProviderSet,
		hostProviderSet,
	))
}
