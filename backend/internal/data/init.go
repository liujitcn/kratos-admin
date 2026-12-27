package data

import (
	"errors"

	"github.com/google/wire"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	ragdata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/rag/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// ProviderSet 汇总 Admin 数据访问依赖注入提供者和查询接口绑定。
var ProviderSet = wire.NewSet(
	data.ProviderSet,
	ragdata.ProviderSet,
	wire.Bind(new(ragdata.QueryProvider), new(*ragdata.Data)),
	NewMessageDeliveryWriter,
	NewSecretFieldStorage,
	NewAiCheckPointStore,
	wire.Bind(new(data.QueryProvider), new(*data.Data)),
)

// RegisterDataScopeExcludes 在默认库注册允许跨创建人查询的共享配置表。
func RegisterDataScopeExcludes(databases map[string]*gorm.Client) error {
	client := databases[gorm.DefaultClientName]
	if client == nil {
		return errors.New("默认数据库客户端不存在")
	}
	return gorm.RegisterDataScopeExcludes(client.DB,
		models.TableNameBaseDict, models.TableNameBaseDictItem,
		models.TableNameBaseLoginPolicy, models.TableNameBaseLoginPolicyRule,
		models.TableNameBaseLanguage, models.TableNameBaseI18NCustom,
		models.TableNameBaseRateLimitRule, models.TableNameBaseAPIRateLimitPolicy,
		models.TableNameAiProvider, models.TableNameAiModel, models.TableNameAiShortcut,
	)
}
