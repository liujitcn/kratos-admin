package sessionregistry

import (
	"context"
	"slices"

	"github.com/go-kratos/kratos/v3/errors"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/cache"
)

type adminSessionIDContextKey struct{}
type adminAgreementContextKey struct{}

// AgreementConfigurationMissing 标记缺少正文，只有具备权限的管理端配置请求可修复。
const AgreementConfigurationMissing = "agreement_configuration_missing"

// WithAgreementOperations 通过任一终端的本人资料权限派生公共协议确认权限。
func WithAgreementOperations(operations []string) []string {
	if !slices.Contains(operations, basev1.OperationConfigServiceConfirmAgreement) &&
		(slices.Contains(operations, adminv1.OperationAuthServiceGetUserInfo) || slices.Contains(operations, appv1.OperationAuthServiceGetUserProfile)) {
		return append(operations, basev1.OperationConfigServiceConfirmAgreement)
	}
	return operations
}

// ContextWithAdminSession 传递后端验证过的管理端会话编号。
func ContextWithAdminSession(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, adminSessionIDContextKey{}, sessionID)
}

// AdminSessionID 返回当前请求已验证的管理端会话编号。
func AdminSessionID(ctx context.Context) string {
	sessionID, _ := ctx.Value(adminSessionIDContextKey{}).(string)
	return sessionID
}

// WithValidatedAdminAgreement 传递本次主动同意且已核对的管理端协议版本。
func WithValidatedAdminAgreement(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, adminAgreementContextKey{}, version)
}

// ValidatedAdminAgreement 获取本次请求已核对的管理端协议版本。
func ValidatedAdminAgreement(ctx context.Context) string {
	version, _ := ctx.Value(adminAgreementContextKey{}).(string)
	return version
}

// SaveAdminAgreement 保存仅与当前会话关联的管理端确认，令牌轮换时保持有效。
func SaveAdminAgreement(store cache.Cache, sessionID, version string) error {
	return store.Set(adminAgreementKey(sessionID), version, recordTTL)
}

// AdminAgreementVersion 返回当前会话已确认的管理端协议版本。
func AdminAgreementVersion(store cache.Cache, sessionID string) (string, error) {
	version, err := store.Get(adminAgreementKey(sessionID))
	if isCacheMiss(err) {
		return "", nil
	}
	return version, err
}

// AdminAgreementRequired 返回客户端可识别的协议重新确认错误。
func AdminAgreementRequired() *errors.Error {
	return errorsx.Conflict("管理端协议已更新，请阅读并确认").WithMetadata(map[string]string{"agreement_confirmation_required": "true"})
}

// adminAgreementKey 返回独立于移动端确认记录的缓存键。
func adminAgreementKey(sessionID string) string {
	return "shared:auth:admin-agreement:" + sessionID
}
