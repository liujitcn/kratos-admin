package sessionregistry

import (
	"context"
	"strings"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
)

// WechatMiniNotificationStream 是小程序会话可以订阅的个人通知流。
const WechatMiniNotificationStream = "base.notification"

type wechatMiniContextKey struct{}

// ContextWithWechatMini 将已校验的服务端会话用途传给应用层。
func ContextWithWechatMini(ctx context.Context) context.Context {
	return context.WithValue(ctx, wechatMiniContextKey{}, true)
}

// IsWechatMini 判断当前请求是否来自受限的微信小程序会话。
func IsWechatMini(ctx context.Context) bool {
	value, _ := ctx.Value(wechatMiniContextKey{}).(bool)
	return value
}

// WechatMiniAllowsOperation 判断应用端及共用接口是否接受微信小程序会话。
func WechatMiniAllowsOperation(operation string) bool {
	service, _, ok := strings.Cut(strings.TrimPrefix(operation, "/"), "/")
	if !ok {
		return false
	}
	parts := strings.Split(service, ".")
	if len(parts) == 4 && parts[1] == "app" {
		return true
	}
	switch service {
	case "base.v1.NotificationService", "base.v1.FileService":
		return true
	}
	switch operation {
	case basev1.OperationLoginServiceLogout, basev1.OperationLoginServiceRefreshToken,
		basev1.OperationLoginServiceCaptcha, basev1.OperationLoginServiceVerifyCaptcha,
		basev1.OperationConfigServiceGetConfig, basev1.OperationConfigServiceGetI18nCustom,
		basev1.OperationLanguageServiceOptionLanguage, basev1.OperationSecretCryptoServiceGetSecretPublicKey,
		basev1.OperationOauthServiceListOauthProvider, basev1.OperationOauthServiceListOauthBinding,
		basev1.OperationOauthServiceSetWechatMiniPassword,
		basev1.OperationAccountServiceGetCurrentPasswordPolicy,
		basev1.OperationMfaServiceGetMfaStatus, basev1.OperationMfaServiceBeginMfaSetup, basev1.OperationMfaServiceConfirmMfaSetup,
		basev1.OperationMfaServiceBeginMfaDisable, basev1.OperationMfaServiceDisableMfa, basev1.OperationMfaServiceRegenerateMfaRecoveryCodes,
		basev1.OperationSseServiceSubscribeSse:
		return true
	case basev1.OperationAiSessionServiceListAiSession, basev1.OperationAiSessionServiceCreateAiSession,
		basev1.OperationAiSessionServiceCreateAiSessionBranch, basev1.OperationAiSessionServiceUpdateAiSession,
		basev1.OperationAiSessionServiceDeleteAiSession, basev1.OperationAiSessionServiceSetAiSessionPlugins,
		basev1.OperationAiSessionServiceListAiMessage, basev1.OperationAiMessageServiceListAiMessageEvent,
		basev1.OperationAiMessageServiceSendAiMessage, basev1.OperationAiMessageServiceStopAiMessage,
		basev1.OperationAiMessageServiceUpdateAiMessage, basev1.OperationAiMessageServiceDeleteAiMessage,
		basev1.OperationAiMessageServiceRetryAiUserMessage, basev1.OperationAiMessageServiceRegenerateAiMessage,
		basev1.OperationAiToolServiceListAiShortcut, basev1.OperationAiModelServiceListAiProviderModelOptions,
		basev1.OperationAiSearchServiceSearchAiWeb, basev1.OperationAiKnowledgeServiceListAiKnowledgeOptions,
		basev1.OperationAiAutomationServiceListAiAutomation, basev1.OperationAiAutomationServiceGetAiAutomation,
		basev1.OperationAiAutomationServiceCountAiAutomation, basev1.OperationAiAutomationServiceListAiAutomationRun,
		basev1.OperationAiAutomationServiceGetAiAutomationRun,
		basev1.OperationAiPluginServiceListAiPlugin, basev1.OperationAiPluginServiceCountAiPlugin,
		basev1.OperationAiPluginServiceListAiPluginTool, basev1.OperationAiPluginServiceListAiPluginConnection,
		basev1.OperationAiFileServicePageAiFile, basev1.OperationAiFileServiceCountAiFile,
		basev1.OperationAiFileServiceRenameAiFile, basev1.OperationAiFileServiceTrashAiFile,
		basev1.OperationAiFileServiceRestoreAiFile, basev1.OperationAiFileServiceDeleteAiFile,
		basev1.OperationAiMemoryServicePageAiMemory, basev1.OperationAiMemoryServiceGetAiMemory,
		basev1.OperationAiMemoryServiceCreateAiMemory, basev1.OperationAiMemoryServiceUpdateAiMemory,
		basev1.OperationAiMemoryServiceDecideAiMemory, basev1.OperationAiMemoryServiceDeleteAiMemory,
		basev1.OperationAiMemoryServiceClearAiMemory, basev1.OperationAiMemoryServicePageAiMemoryAudit:
		return true
	default:
		return false
	}
}
