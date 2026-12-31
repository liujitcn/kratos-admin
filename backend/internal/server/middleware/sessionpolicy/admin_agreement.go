package sessionpolicy

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-admin/backend/internal/service/base/v1/authcookie"
)

// NewAgreementMiddleware 在管理端浏览器和微信小程序的业务处理开始前检查协议确认。
func NewAgreementMiddleware(checkAdmin, checkWechat func(context.Context, string) error) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			tr, ok := transport.FromServerContext(ctx)
			if !ok {
				return next(ctx, req)
			}
			var err error
			if sessionID := sessionregistry.WechatSessionID(ctx); sessionID != "" {
				if requiresAgreement(tr.Operation(), true) {
					err = checkWechat(ctx, sessionID)
				}
			} else if sessionID := sessionregistry.AdminSessionID(ctx); sessionID != "" && authcookie.HideRefreshTokenFromResponse(ctx) {
				if requiresAgreement(tr.Operation(), false) {
					err = checkAdmin(ctx, sessionID)
					if err != nil && canRepairAgreement(tr.Operation()) &&
						errors.FromError(err).Metadata[sessionregistry.AgreementConfigurationMissing] == "true" {
						return next(ctx, req)
					}
				}
			}
			if err != nil {
				return nil, err
			}
			return next(ctx, req)
		}
	}
}

// requiresAgreement 排除续期、退出、协议确认、页面初始化及常驻通知。
func requiresAgreement(operation string, wechat bool) bool {
	switch operation {
	case basev1.OperationLoginServiceLogout, basev1.OperationLoginServiceRefreshToken,
		basev1.OperationConfigServiceConfirmAgreement, basev1.OperationConfigServiceGetConfig,
		basev1.OperationConfigServiceGetI18nCustom, basev1.OperationSseServiceSubscribeSse,
		basev1.OperationNotificationServiceGetNotificationSummary:
		return false
	case adminv1.OperationAuthServiceGetUserInfo, adminv1.OperationAuthServiceTreeUserMenu, adminv1.OperationAuthServiceListUserButton:
		return wechat
	case appv1.OperationAuthServiceGetUserProfile, appv1.OperationBaseMenuServiceListBaseMenu:
		return !wechat
	default:
		return true
	}
}

// canRepairAgreement 限定正文缺失时可继续走原权限校验的配置接口。
func canRepairAgreement(operation string) bool {
	switch operation {
	case adminv1.OperationBaseConfigServicePageBaseConfig, adminv1.OperationBaseConfigServiceGetBaseConfig,
		adminv1.OperationBaseConfigServiceCreateBaseConfig, adminv1.OperationBaseConfigServiceUpdateBaseConfig,
		adminv1.OperationBaseConfigServiceSetBaseConfigStatus, adminv1.OperationBaseConfigServiceRefreshBaseConfigCache:
		return true
	default:
		return false
	}
}
