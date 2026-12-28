package biz

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/liujitcn/go-utils/crypto"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/internal/server/middleware/sessionpolicy"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/authn/engine/jwt"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
	"github.com/liujitcn/kratos-kit/locker"
	"github.com/liujitcn/kratos-kit/oauth"
	"github.com/liujitcn/kratos-kit/oauth/provider"
)

// TestWechatMiniSession 验证同一账号的管理端 MFA、微信免 MFA、续期和未绑定静默恢复边界。
func TestWechatMiniSession(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseTenant), new(models.BaseRole), new(models.BaseDept),
		new(models.BaseUser), new(models.BaseUserMFA), new(models.BaseThirdAccount), new(models.BaseConfig), new(models.BaseLanguage))
	const enabled = coreconst.STATUS_STATUS_ENABLE
	const password = "Test-User-Password-1"
	hash, err := crypto.Encrypt(password)
	if err != nil {
		t.Fatal(err)
	}
	user := &models.BaseUser{ID: 7, TenantID: 1, UserName: "manager", Password: hash, RoleID: 1, DeptID: 1, Status: enabled, PasswordChangedAt: time.Now()}
	for _, row := range []any{
		&models.BaseTenant{ID: 1, Code: "0000", Status: enabled},
		&models.BaseRole{ID: 1, TenantID: 1, Code: coreconst.BASE_ROLE_CODE_ADMIN, Status: enabled},
		&models.BaseDept{ID: 1, TenantID: 1, Status: enabled},
		user,
		&models.BaseUserMFA{ID: 1, UserID: user.ID, TenantID: 1, Method: mfaMethodTOTP, Status: mfaStatusEnabled},
		&models.BaseThirdAccount{ID: 1, UserID: user.ID, TenantID: 1, Provider: string(oauth.WechatMini), Identifier: "bound-openid"},
		&models.BaseConfig{ID: 1, Site: int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN), Key: _const.BASE_CONFIG_KEY_SECURITY_MFA_POLICY, Value: mfaPolicyAllRequired, Status: enabled},
		&models.BaseConfig{ID: 2, Site: int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_APP), Key: _const.BASE_CONFIG_KEY_OAUTH_AUTO_REGISTER, Value: "true", Status: enabled},
		&models.BaseConfig{ID: 3, Site: int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN), Key: _const.BASE_CONFIG_KEY_SECURITY_MFA_METHOD, Value: mfaMethodWebAuthn, Status: enabled},
	} {
		if err = client.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	var signer engine.Authenticator
	signer, err = jwt.NewAuthenticator(jwt.WithKey([]byte("wechat-mini-session-test")))
	if err != nil {
		t.Fatal(err)
	}
	var loginLocker locker.Locker
	loginLocker, err = locker.NewLocker(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := loginLocker.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	baseCase := &biz.BaseCase{Cache: cache}
	tokens := authdata.NewUserToken(cache, signer, "access:", "refresh:", time.Hour, 24*time.Hour)
	userCase := NewBaseUserCase(baseCase, data.NewBaseUserRepository(store))
	roleCase := NewBaseRoleCase(baseCase, data.NewBaseRoleRepository(store))
	deptCase := NewBaseDeptCase(baseCase, data.NewBaseDeptRepository(store))
	configCase := NewConfigCase(baseCase, data.NewBaseConfigRepository(store), nil, nil, data.NewBaseLanguageRepository(store), nil, nil)
	mfaCase := NewMfaCase(baseCase, nil, data.NewBaseUserMFARepository(store), nil, nil, nil, userCase, configCase, tokens, nil)
	loginCase := NewLoginCase(baseCase, deptCase, roleCase, userCase, data.NewBaseTenantRepository(store), nil, nil, mfaCase, tokens, loginLocker)
	thirdAccountCase := NewBaseThirdAccountCase(baseCase, data.NewBaseThirdAccountRepository(store))
	oauthCase := &OauthCase{BaseCase: baseCase, tx: data.NewTransaction(store), baseThirdAccountCase: thirdAccountCase, baseUserCase: userCase,
		configCase: configCase, loginCase: loginCase, oauthManager: stubWechatMiniProviders{}}

	adminResult, err := loginCase.IssueUserLogin(t.Context(), user)
	if err != nil || adminResult.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_MFA_REQUIRED ||
		adminResult.GetMfaChallengeId() == "" || adminResult.GetAccessToken() != "" {
		t.Fatalf("管理端应要求 MFA，状态 %s，错误 %v", adminResult.GetStatus(), err)
	}

	unbound, err := oauthCase.CreateOauthSession(t.Context(), &basev1.CreateOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "unbound-openid", ExistingAccountOnly: new(true),
	})
	if err != nil || !unbound.GetBindingRequired() || unbound.GetAccessToken() != "" {
		t.Fatalf("开启自动注册也不应注册未绑定的静默登录，错误 %v", err)
	}
	var count int64
	if err = client.Model(&models.BaseUser{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("静默登录改变了账号数量 %d，错误 %v", count, err)
	}

	result, err := oauthCase.CreateOauthSession(t.Context(), &basev1.CreateOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "bound-openid", ExistingAccountOnly: new(true),
	})
	if err != nil || result.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED ||
		result.GetAccessToken() == "" || result.GetMfaChallengeId() != "" {
		t.Fatalf("同一账号通过微信应直接登录，状态 %s，错误 %v", result.GetStatus(), err)
	}
	verifyScope := func(token string) {
		t.Helper()
		claims, verifyErr := signer.AuthenticateToken(token)
		if verifyErr != nil {
			t.Fatal(verifyErr)
		}
		ctx := engine.ContextWithAuthClaims(t.Context(), claims)
		handler := sessionpolicy.NewMiddleware(baseCase, tokens)(func(ctx context.Context, _ any) (any, error) {
			return sessionregistry.IsWechatMini(ctx), nil
		})
		if value, callErr := handler(transport.NewServerContext(ctx, wechatMiniTestTransport{
			operation: appv1.OperationAuthServiceGetUserProfile, token: token,
		}), nil); callErr != nil || value != true {
			t.Fatalf("小程序会话应能获取个人资料，返回 %v，错误 %v", value, callErr)
		}
		for _, operation := range []string{
			adminv1.OperationBaseUserServicePageBaseUser,
			basev1.OperationSecretCryptoServiceRevealSecretField,
			basev1.OperationMcpServiceHandleMcp,
		} {
			if _, callErr := handler(transport.NewServerContext(ctx, wechatMiniTestTransport{operation: operation, token: token}), nil); errors.Code(callErr) != http.StatusForbidden {
				t.Errorf("小程序会话应拒绝访问 %s，错误 %v", operation, callErr)
			}
		}
		req := httptest.NewRequest(http.MethodGet, "/events?stream=system.admin.ops-monitoring", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if _, streamErr := sessionpolicy.NewStreamResolver(nil, signer, tokens, baseCase)(req); errors.Code(streamErr) != http.StatusForbidden {
			t.Errorf("小程序会话应拒绝原生运维 SSE，错误 %v", streamErr)
		}
	}
	verifyScope(result.GetAccessToken())

	var claims *engine.AuthClaims
	claims, err = signer.AuthenticateToken(result.GetAccessToken())
	if err != nil {
		t.Fatal(err)
	}
	miniCtx := sessionregistry.ContextWithWechatMini(engine.ContextWithAuthClaims(t.Context(), claims))
	if _, err = mfaCase.BeginMfaSetup(miniCtx, &basev1.BeginMfaSetupRequest{Password: &commonv1.SecretCrypto{Text: password}}); errors.Code(err) != http.StatusConflict {
		t.Fatalf("小程序会话不能在已启用 MFA 时添加替代因子，错误 %v", err)
	}

	refreshed, err := loginCase.RefreshToken(t.Context(), &basev1.RefreshTokenRequest{RefreshToken: new(result.GetRefreshToken())})
	if err != nil {
		t.Fatal(err)
	}
	verifyScope(refreshed.GetAccessToken())

	if err = client.Delete(&models.BaseThirdAccount{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	const captchaID, captchaToken = "binding-captcha", "binding-captcha-token"
	if err = cache.Set(loginCaptchaTypeKey(captchaID), "digit", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err = cache.Set(loginCaptchaTokenKey(captchaID, captchaToken), captchaID, time.Minute); err != nil {
		t.Fatal(err)
	}
	bound, err := oauthCase.BindOauthSession(t.Context(), &basev1.BindOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "unbound-openid", TenantCode: "0000", UserName: user.UserName,
		Password: &commonv1.SecretCrypto{Text: password}, CaptchaId: captchaID, CaptchaCode: captchaToken,
	})
	if err != nil || bound.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED || bound.GetMfaChallengeId() != "" {
		t.Fatalf("主动绑定应直接登录，状态 %s，错误 %v", bound.GetStatus(), err)
	}
	verifyScope(bound.GetAccessToken())
}

// stubWechatMiniProviders 为 OAuth 用例提供模拟微信服务。
type stubWechatMiniProviders struct{}

// Get 返回模拟的微信小程序提供者。
func (stubWechatMiniProviders) Get(oauth.Type) (provider.OAuth, error) { return stubWechatMini{}, nil }

// Providers 返回测试所需的授权提供者列表。
func (stubWechatMiniProviders) Providers() []oauth.Type { return nil }

// stubWechatMini 将测试授权码映射为模拟的微信用户标识。
type stubWechatMini struct{ provider.OAuth }

// GetToken 返回模拟微信服务签发的凭证。
func (stubWechatMini) GetToken(_ context.Context, code string, _ ...provider.Option) (*provider.Token, error) {
	return &provider.Token{OpenID: code}, nil
}

// GetUser 返回模拟微信标识。
func (stubWechatMini) GetUser(_ context.Context, token *provider.Token) (*provider.User, error) {
	return &provider.User{OpenID: token.OpenID}, nil
}

// wechatMiniTestTransport 为会话拦截器提供当前方法和测试令牌。
type wechatMiniTestTransport struct {
	transport.Transporter
	token     string
	operation string
}

// Operation 返回当前待执行接口。
func (tr wechatMiniTestTransport) Operation() string { return tr.operation }

// RequestHeader 返回测试令牌，并模拟客户端伪造管理端标记。
func (tr wechatMiniTestTransport) RequestHeader() transport.Header {
	return wechatMiniTestHeader{Header: http.Header{"Authorization": {"Bearer " + tr.token}, "Source-Client": {"admin"}}}
}

// wechatMiniTestHeader 为用例补齐 Kratos 所需的请求头枚举。
type wechatMiniTestHeader struct{ http.Header }

// Keys 返回当前请求头名称。
func (header wechatMiniTestHeader) Keys() []string {
	return slices.Collect(maps.Keys(header.Header))
}
