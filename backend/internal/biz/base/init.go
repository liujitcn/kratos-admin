package biz

import (
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"

	"github.com/google/wire"
)

// ProviderSet 汇总 base 业务依赖注入提供者。
var ProviderSet = wire.NewSet(
	NewAccountCase,
	sessionregistry.NewLoginLocker,
	NewAiSessionCase,
	NewAiMemoryCase,
	NewAiModelCase,
	NewAiPluginCase,
	NewAiAutomationCase,
	NewAiFileCase,
	NewAiMessageCase,
	NewAiToolCase,
	NewAiSearchCase,
	NewAiKnowledgeCase,
	ai.NewKnowledgeEngine,
	ai.NewModelTranslator,
	NewBaseDeptCase,
	NewBaseRoleCase,
	NewBaseThirdAccountCase,
	NewBaseUserCase,
	NewConfigCase,
	NewLanguageCase,
	NewFileCase,
	NewMfaCase,
	NewLoginCase,
	NewPasswordRecoveryCase,
	NewSecretCryptoCase,
	NewSecretCryptoService,
	NewMcpCase,
	NewNotificationCase,
	wire.Bind(new(ai.ToolAccessChecker), new(*McpCase)),
	NewOauthCase,
	NewOauthClientCase,
	NewSseCase,
)
