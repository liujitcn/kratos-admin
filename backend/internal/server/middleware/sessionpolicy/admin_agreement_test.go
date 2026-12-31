package sessionpolicy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	kratosHTTP "github.com/go-kratos/kratos/v3/transport/http"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-core/errorsx"
)

// TestAgreementMiddlewareBlocksBeforeBusiness 验证旧协议拦截及正文缺失时的管理端修复入口。
func TestAgreementMiddlewareBlocksBeforeBusiness(t *testing.T) {
	const businessOperation = "/test.admin.v1.BusinessService/Update"
	for _, scenario := range []struct {
		name      string
		operation string
		admin     bool
		wechat    bool
		cookie    bool
		missing   bool
		status    int
	}{
		{name: "管理端的旧版本阻断业务处理", operation: businessOperation, admin: true, cookie: true, status: http.StatusConflict},
		{name: "确认接口可以处理", operation: basev1.OperationConfigServiceConfirmAgreement, admin: true, cookie: true, status: http.StatusOK},
		{name: "退出接口可以处理", operation: basev1.OperationLoginServiceLogout, admin: true, cookie: true, status: http.StatusOK},
		{name: "无管理端会话时跳过确认", operation: businessOperation, cookie: true, status: http.StatusOK},
		{name: "其他客户端沿用原处理", operation: businessOperation, admin: true, status: http.StatusOK},
		{name: "正文缺失阻断常规管理端业务", operation: businessOperation, admin: true, cookie: true, missing: true, status: http.StatusConflict},
		{name: "正文缺失时允许修复配置", operation: adminv1.OperationBaseConfigServiceUpdateBaseConfig, admin: true, cookie: true, missing: true, status: http.StatusOK},
		{name: "正文存在时配置编辑也先确认", operation: adminv1.OperationBaseConfigServiceUpdateBaseConfig, admin: true, cookie: true, status: http.StatusConflict},
		{name: "小程序旧版本阻断业务处理", operation: appv1.OperationAuthServiceUpdateUserProfile, wechat: true, status: http.StatusConflict},
		{name: "小程序可以确认协议", operation: basev1.OperationConfigServiceConfirmAgreement, wechat: true, status: http.StatusOK},
		{name: "小程序仍可续期", operation: basev1.OperationLoginServiceRefreshToken, wechat: true, status: http.StatusOK},
		{name: "小程序仍可加载菜单", operation: appv1.OperationBaseMenuServiceListBaseMenu, wechat: true, status: http.StatusOK},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server := kratosHTTP.NewServer()
			nextCalled := false
			guard := NewAgreementMiddleware(func(_ context.Context, sessionID string) error {
				if sessionID != "admin" {
					t.Fatalf("收到意外的管理端会话编号 %q", sessionID)
				}
				if scenario.missing {
					return errorsx.Conflict("协议正文尚未配置").WithMetadata(map[string]string{sessionregistry.AgreementConfigurationMissing: "true"})
				}
				return sessionregistry.AdminAgreementRequired()
			}, func(_ context.Context, sessionID string) error {
				if sessionID != "wechat" {
					t.Fatalf("收到意外的微信会话编号 %q", sessionID)
				}
				return errorsx.Conflict("协议内容已更新，请刷新并重新确认")
			})
			server.Route("/").POST("/probe", func(ctx kratosHTTP.Context) error {
				kratosHTTP.SetOperation(ctx, scenario.operation)
				var requestContext context.Context = ctx
				if scenario.admin {
					requestContext = sessionregistry.ContextWithAdminSession(requestContext, "admin")
				}
				if scenario.wechat {
					requestContext = sessionregistry.ContextWithWechatSession(requestContext, "wechat")
				}
				_, err := guard(func(context.Context, any) (any, error) {
					nextCalled = true
					return nil, nil
				})(requestContext, nil)
				if err != nil {
					return err
				}
				return ctx.Result(http.StatusOK, map[string]bool{"ok": true})
			})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/probe", nil)
			if scenario.cookie {
				req.Header.Set("X-Refresh-Token-Transport", "cookie")
			}
			out := httptest.NewRecorder()
			server.ServeHTTP(out, req)
			if out.Code != scenario.status || nextCalled != (scenario.status == http.StatusOK) {
				t.Fatalf("状态码 %d，业务已执行 %t，响应 %s", out.Code, nextCalled, out.Body.String())
			}
		})
	}
}
