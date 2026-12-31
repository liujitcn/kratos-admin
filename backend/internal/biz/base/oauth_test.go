package biz

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/liujitcn/go-utils/crypto"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionstate"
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

// TestWechatMiniSession 验证微信会话限制、已有账号绑定及自动注册。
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
		&models.BaseRole{ID: 2, TenantID: 1, Code: coreconst.BASE_ROLE_CODE_USER, Status: enabled},
		&models.BaseDept{ID: _const.BASE_DEPT_ID_APP_USER, TenantID: 1, Status: enabled},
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
		configCase: configCase, loginCase: loginCase, oauthManager: stubWechatMiniProviders{},
		baseRoleCase: roleCase, baseDeptCase: deptCase}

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

	version := strings.Repeat("a", 64)
	newVersion := strings.Repeat("b", 64)
	confirmed := sessionregistry.WithValidatedAgreement(t.Context(), version, true)
	recovery := &basev1.CreateOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "bound-openid", ExistingAccountOnly: new(true),
	}
	if _, err = oauthCase.CreateOauthSession(t.Context(), recovery); errors.Code(err) != http.StatusUnauthorized {
		t.Fatalf("仅凭已绑定的微信身份不能静默恢复: %v", err)
	}
	var result *basev1.CreateOauthSessionResponse
	result, err = oauthCase.CreateOauthSession(confirmed, &basev1.CreateOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "bound-openid",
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
			basev1.OperationAccountServiceUpdateUserPassword,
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

	var refreshed *basev1.RefreshTokenResponse
	refreshed, err = loginCase.RefreshToken(t.Context(), &basev1.RefreshTokenRequest{RefreshToken: new(result.GetRefreshToken())})
	if err != nil {
		t.Fatal(err)
	}
	verifyScope(refreshed.GetAccessToken())

	var record sessionregistry.Record
	record, err = sessionregistry.FindByRefreshToken(cache, tokens, user.ID, refreshed.GetRefreshToken())
	if err != nil {
		t.Fatal(err)
	}
	appSite := basev1.BaseConfigSite_BASE_CONFIG_SITE_APP
	confirmation := &basev1.ConfirmAgreementRequest{Site: appSite, AgreementVersion: newVersion}
	confirmCtx := sessionregistry.WithValidatedAgreement(sessionregistry.ContextWithWechatSession(t.Context(), record.SessionID), newVersion, true)
	if err = configCase.ConfirmAgreement(confirmCtx, &basev1.ConfirmAgreementRequest{Site: appSite, AgreementVersion: version}); errors.Code(err) != http.StatusBadRequest {
		t.Fatalf("应拒绝过期协议版本: %v", err)
	}
	adminCtx := sessionregistry.WithValidatedAgreement(sessionregistry.ContextWithAdminSession(t.Context(), "admin-session"), newVersion, true)
	if err = configCase.ConfirmAgreement(adminCtx, confirmation); errors.Code(err) != http.StatusForbidden {
		t.Fatalf("管理端会话不能确认移动端协议: %v", err)
	}
	if err = configCase.ConfirmAgreement(confirmCtx, confirmation); err != nil {
		t.Fatalf("未保存新版协议确认: %v", err)
	}
	recovery.AgreementVersion = new(newVersion)
	recoveryCtx := sessionregistry.WithValidatedAgreement(t.Context(), newVersion, false)
	recovery.RecoveryRefreshToken = new(refreshed.GetRefreshToken())
	if _, err = oauthCase.CreateOauthSession(recoveryCtx, recovery); errors.Code(err) != http.StatusUnauthorized {
		t.Fatalf("仍有效的会话应通过正常续期处理: %v", err)
	}
	if _, err = sessionstate.Start(cache, record.SessionID, "", "", time.Now().Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	recovery.RecoveryRefreshToken = new(result.GetRefreshToken())
	if _, err = oauthCase.CreateOauthSession(recoveryCtx, recovery); errors.Code(err) != http.StatusUnauthorized {
		t.Fatalf("轮换前的凭据不能恢复: %v", err)
	}
	recovery.RecoveryRefreshToken = new(refreshed.GetRefreshToken())
	latestVersion := strings.Repeat("c", 64)
	recovery.AgreementVersion = new(latestVersion)
	recoveryCtx = sessionregistry.WithValidatedAgreement(t.Context(), latestVersion, false)
	if _, err = oauthCase.CreateOauthSession(recoveryCtx, recovery); errors.FromError(err).Metadata["agreement_confirmation_required"] != "true" {
		t.Fatalf("协议更新后应要求主动确认: %v", err)
	}
	var restored *basev1.CreateOauthSessionResponse
	restored, err = oauthCase.CreateOauthSession(sessionregistry.WithValidatedAgreement(recoveryCtx, latestVersion, true), recovery)
	if err != nil || restored.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED {
		t.Fatalf("确认当前协议后应恢复自然过期的会话: %v", err)
	}
	verifyScope(restored.GetAccessToken())
	if _, err = oauthCase.CreateOauthSession(recoveryCtx, recovery); errors.Code(err) != http.StatusUnauthorized {
		t.Fatalf("已消费的恢复凭据不能再次使用: %v", err)
	}
	record, err = sessionregistry.FindByRefreshToken(cache, tokens, user.ID, restored.GetRefreshToken())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sessionstate.Start(cache, record.SessionID, "", "", time.Now().Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// 模拟有效令牌索引已过期，撤销仍应阻止保留在恢复索引中的旧凭据。
	if err = tokens.RemoveToken(user.ID); err != nil {
		t.Fatal(err)
	}
	if err = sessionregistry.RemoveAll(cache, tokens, user.ID); err != nil {
		t.Fatal(err)
	}
	recovery.RecoveryRefreshToken = new(restored.GetRefreshToken())
	if _, err = oauthCase.CreateOauthSession(recoveryCtx, recovery); errors.Code(err) != http.StatusUnauthorized {
		t.Fatalf("主动撤销后应拒绝恢复: %v", err)
	}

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

	var created *basev1.CreateOauthSessionResponse
	created, err = oauthCase.CreateOauthSession(t.Context(), &basev1.CreateOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "new-user-openid",
	})
	if err != nil || created.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED {
		t.Fatalf("自动注册未创建小程序会话: %v", err)
	}
	var newUser *models.BaseUser
	newUser, err = oauthCase.findWechatMiniUserByOpenID(t.Context(), "new-user-openid")
	if err != nil {
		t.Fatal(err)
	}
	if newUser.UserName == "" || newUser.UserName != newUser.UserCode {
		t.Fatal("自动注册的用户名和用户编号必须以相同初始值创建")
	}
	savedUser := new(models.BaseUser)
	if err = client.First(savedUser, newUser.ID).Error; err != nil {
		t.Fatal(err)
	}
	if savedUser.CreatedBy != savedUser.ID || savedUser.UpdatedBy != savedUser.ID {
		t.Fatalf("自动注册用户 %d 应记录本人为创建人和更新人，实际为 %d 和 %d", savedUser.ID, savedUser.CreatedBy, savedUser.UpdatedBy)
	}
	created, err = oauthCase.CreateOauthSession(t.Context(), &basev1.CreateOauthSessionRequest{
		Provider: string(oauth.WechatMini), Code: "new-user-openid",
	})
	if err != nil || created.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED {
		t.Fatalf("再次登录未使用原有账号: %v", err)
	}
	var newClaims *engine.AuthClaims
	newClaims, err = signer.AuthenticateToken(created.GetAccessToken())
	if err != nil {
		t.Fatal(err)
	}
	newMiniCtx := sessionregistry.ContextWithWechatMini(engine.ContextWithAuthClaims(t.Context(), newClaims))
	firstPassword := &basev1.SetWechatMiniPasswordRequest{
		Code: "new-user-openid", Password: &commonv1.SecretCrypto{Text: "First-H5-pass-1"},
	}
	if err = oauthCase.SetWechatMiniPassword(newMiniCtx, firstPassword); err != nil {
		t.Fatalf("小程序第一次设密失败: %v", err)
	}
	if err = oauthCase.SetWechatMiniPassword(newMiniCtx, firstPassword); errors.Code(err) != http.StatusConflict {
		t.Fatalf("小程序重复重置应被拒绝: %v", err)
	}
	accountCase := NewAccountCase(baseCase, data.NewBaseUserRepository(store), tokens)
	if err = accountCase.UpdateUserPassword(newMiniCtx, &basev1.UserPasswordForm{
		OldPwd: firstPassword.GetPassword(), NewPwd: &commonv1.SecretCrypto{Text: "Cannot-Change-2"},
	}); errors.Code(err) != http.StatusForbidden {
		t.Fatalf("小程序会话不应能调用 H5 改密: %v", err)
	}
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

// TestWriteFirstWechatPasswordPreservesUserCode 验证首次设密只用用户名补齐空编号。
func TestWriteFirstWechatPasswordPreservesUserCode(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseUser{})
	ctx := t.Context()
	base := &biz.BaseCase{}
	repo := data.NewBaseUserRepository(store)
	oauthCase := &OauthCase{BaseCase: base, baseUserCase: NewBaseUserCase(base, repo)}
	for _, test := range []struct {
		id   int64
		code string
		want string
	}{
		{1, "already-assigned", "already-assigned"},
		{2, "", "old-name"},
	} {
		user := &models.BaseUser{ID: test.id, TenantID: test.id, UserName: "old-name", UserCode: test.code,
			Status: coreconst.STATUS_STATUS_ENABLE, PasswordHistory: "[]"}
		err := client.WithContext(ctx).Create(user).Error
		if err != nil {
			t.Fatal(err)
		}
		if err = oauthCase.writeFirstWechatPassword(ctx, user, "test-hash"); err != nil {
			t.Fatal(err)
		}
		var stored *models.BaseUser
		stored, err = repo.FindByID(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.UserName != "old-name" || stored.UserCode != test.want || stored.Password != "test-hash" {
			t.Fatalf("首次设密的用户名、用户编号或密码不正确: %s, %s", stored.UserName, stored.UserCode)
		}
		if err = oauthCase.writeFirstWechatPassword(ctx, stored, "another-hash"); err == nil {
			t.Fatal("重复设密未被拒绝")
		}
	}
}
