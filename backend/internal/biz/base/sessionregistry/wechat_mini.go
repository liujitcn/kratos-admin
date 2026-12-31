package sessionregistry

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionstate"
	"github.com/liujitcn/kratos-kit/cache"
	"github.com/redis/go-redis/v9"
)

// WechatMiniNotificationStream 是小程序会话可以订阅的个人通知流。
const WechatMiniNotificationStream = "base.notification"

type wechatMiniContextKey struct{}
type wechatSessionIDContextKey struct{}
type agreementContextKey bool

// WithValidatedAgreement 传递本次请求已校验的协议版本及主动确认状态。
func WithValidatedAgreement(ctx context.Context, version string, accepted bool) context.Context {
	return context.WithValue(ctx, agreementContextKey(accepted), version)
}

// ValidatedAgreement 获取当前请求已校验的协议版本。
func ValidatedAgreement(ctx context.Context, accepted bool) string {
	version, _ := ctx.Value(agreementContextKey(accepted)).(string)
	return version
}

// FindExpiredWechatRecovery 仅接受经微信重新识别、凭据匹配且自然过期的原会话。
func FindExpiredWechatRecovery(store cache.Cache, userID int64, refreshToken string, now time.Time) (Record, error) {
	sessionID, err := store.Get(wechatRecoveryKey(refreshToken))
	if err != nil {
		if isCacheMiss(err) {
			return Record{}, redis.Nil
		}
		return Record{}, err
	}
	record, err := Get(store, sessionID)
	if err != nil {
		return Record{}, err
	}
	if !record.WechatMini || record.UserID != userID || record.RefreshToken != refreshToken {
		return Record{}, redis.Nil
	}
	if err = CheckWechatRecoveryRevocation(store, record); err != nil {
		return Record{}, err
	}
	if !record.RefreshExpiresAt.IsZero() && !now.Before(record.RefreshExpiresAt) {
		return record, nil
	}
	_, err = sessionstate.Validate(store, sessionID, now)
	if errors.Is(err, sessionstate.ErrIdleExpired) || errors.Is(err, sessionstate.ErrMaxLifetimeExpired) {
		return record, nil
	}
	if err != nil && !errors.Is(err, sessionstate.ErrStateNotFound) {
		return Record{}, err
	}
	return Record{}, redis.Nil
}

// CheckWechatRecoveryRevocation 拒绝任何已发生整账号撤销的旧恢复会话。
func CheckWechatRecoveryRevocation(store cache.Cache, record Record) error {
	revokedAt, err := store.Get(wechatRevokedAtKey(record.UserID))
	if isCacheMiss(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var nanos int64
	nanos, err = strconv.ParseInt(revokedAt, 10, 64)
	if err != nil {
		return err
	}
	if record.IssuedAt.UnixNano() <= nanos {
		return redis.Nil
	}
	return nil
}

// InvalidateWechatRecovery 使用户此前的全部微信恢复凭据失效，包括令牌已过期的会话。
func InvalidateWechatRecovery(store cache.Cache, userID int64) error {
	return store.Set(wechatRevokedAtKey(userID), strconv.FormatInt(time.Now().UnixNano(), 10), recordTTL)
}

// ConfirmWechatAgreement 将已核对的协议版本保存到该微信会话。
func ConfirmWechatAgreement(store cache.Cache, sessionID, version string) error {
	return store.Set(wechatAgreementKey(sessionID), version, recordTTL)
}

// WechatAgreementVersion 返回服务端曾记录的同意版本。
func WechatAgreementVersion(store cache.Cache, sessionID string) (string, error) {
	version, err := store.Get(wechatAgreementKey(sessionID))
	if isCacheMiss(err) {
		return "", nil
	}
	return version, err
}

// ContextWithWechatSession 传递服务端校验过的小程序会话编号。
func ContextWithWechatSession(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ContextWithWechatMini(ctx), wechatSessionIDContextKey{}, sessionID)
}

// WechatSessionID 返回当前请求已校验的小程序会话编号。
func WechatSessionID(ctx context.Context) string {
	id, _ := ctx.Value(wechatSessionIDContextKey{}).(string)
	return id
}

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
		basev1.OperationConfigServiceGetConfig, basev1.OperationConfigServiceGetI18nCustom, basev1.OperationConfigServiceConfirmAgreement,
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

// indexWechatRecovery 保存带过期时间的微信会话恢复索引。
func indexWechatRecovery(store cache.Cache, record Record) error {
	if !record.WechatMini {
		return nil
	}
	return store.Set(wechatRecoveryKey(record.RefreshToken), record.SessionID, recordTTL)
}

// removeWechatRecovery 在撤销或轮换时使旧凭据不能再次用于恢复。
func removeWechatRecovery(store cache.Cache, record Record) error {
	return store.Del(wechatRecoveryKey(record.RefreshToken))
}

// wechatRecoveryKey 返回刷新凭据对应的恢复索引键。
func wechatRecoveryKey(refreshToken string) string {
	return "shared:auth:wechat-recovery:" + RefreshTokenAuthKey(refreshToken)
}

// wechatRevokedAtKey 返回用户主动撤销此前所有恢复凭据的时间键。
func wechatRevokedAtKey(userID int64) string {
	return fmt.Sprintf("shared:auth:wechat-revoked-at:%d", userID)
}

// wechatAgreementKey 返回某次会话的协议确认缓存键。
func wechatAgreementKey(sessionID string) string {
	return "shared:auth:wechat-agreement:" + sessionID
}
