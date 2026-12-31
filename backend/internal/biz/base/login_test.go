package biz

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/liujitcn/go-utils/crypto"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/authn/engine/jwt"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache"
	"github.com/liujitcn/kratos-kit/locker"
	"gorm.io/gorm"
)

type logoutTestLocker struct {
	locker.Locker
	busy chan struct{}
	once sync.Once
}

// TestLogoutRevokesRotatedSession 验证退出等待刷新释放用户锁，并撤销轮换后的令牌与确认记录。
func TestLogoutRevokesRotatedSession(t *testing.T) {
	store, cleanup, err := cache.NewCache(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	var locks locker.Locker
	locks, err = locker.NewLocker(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := locks.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var signer engine.Authenticator
	signer, err = jwt.NewAuthenticator(jwt.WithKey([]byte("logout-rotation-test-only")))
	if err != nil {
		t.Fatal(err)
	}
	tokens := authdata.NewUserToken(store, signer, "logout-access:", "logout-refresh:", time.Hour, time.Hour)
	testLocker := &logoutTestLocker{Locker: locks, busy: make(chan struct{})}
	login := &LoginCase{BaseCase: &biz.BaseCase{Cache: store}, loginLocker: testLocker, userToken: tokens}
	user := &authdata.UserTokenPayload{UserId: 1, UserName: "user"}
	record := sessionregistry.NewRecord(user.UserId, user.UserName, "", "", "", "", "", "", time.Now())
	record.AccessToken, record.RefreshToken, err = tokens.GenerateTokenForSession(user, record.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err = sessionregistry.Register(store, record); err != nil {
		t.Fatal(err)
	}
	if err = sessionregistry.SaveAdminAgreement(store, record.SessionID, "confirmed"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var lock locker.Lease
	lock, err = sessionregistry.AcquireMutation(ctx, locks, user.UserId, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if releaseErr := lock.Release(); releaseErr != nil {
			t.Error(releaseErr)
		}
	}()
	ctx = sessionregistry.ContextWithAdminSession(engine.ContextWithAuthClaims(ctx, user.MakeAuthClaims()), record.SessionID)
	result := make(chan error, 1)
	go func() {
		result <- login.Logout(ctx, &basev1.LogoutRequest{})
	}()
	select {
	case <-testLocker.busy:
	case <-ctx.Done():
		t.Fatal("退出未等待刷新持有的锁")
	}
	var nextAccess, nextRefresh string
	nextAccess, err = tokens.GenerateAccessTokenForSession(user, record.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	nextRefresh, err = tokens.GenerateRefreshTokenForSession(user, record.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err = sessionregistry.UpdateTokens(store, record.SessionID, nextAccess, nextRefresh, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err = lock.Release(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("刷新完成后退出未返回")
	}
	if tokens.IsAccessTokenValid(user.UserId, nextAccess) || tokens.IsRefreshTokenValid(user.UserId, nextRefresh) {
		t.Fatal("退出后仍可使用轮换后的令牌")
	}
	var accepted string
	accepted, err = sessionregistry.AdminAgreementVersion(store, record.SessionID)
	if err != nil || accepted != "" {
		t.Fatalf("退出未删除协议确认记录: %v", err)
	}
}

// Acquire 在遇到刷新持锁时通知测试，随后交由真实内存锁处理。
func (l *logoutTestLocker) Acquire(ctx context.Context, key string, ttl time.Duration) (locker.Lease, error) {
	lease, err := l.Locker.Acquire(ctx, key, ttl)
	if errors.Is(err, locker.ErrNotObtained) {
		l.once.Do(func() { close(l.busy) })
	}
	return lease, err
}

// TestLoginWithUserName 验证密码登录接受资料中的用户名，单独的用户编号无法登录。
func TestLoginWithUserName(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseUser{}, &models.BaseTenant{},
		&models.BaseRole{}, &models.BaseDept{}, &models.BaseConfig{}, &models.BaseLanguage{})
	ctx := t.Context()
	const enabled = coreconst.STATUS_STATUS_ENABLE
	const testPassword = "Login-username-test-1"
	hash, err := crypto.Encrypt(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []any{
		&models.BaseTenant{ID: 1, Code: "test", Status: enabled},
		&models.BaseRole{ID: 1, TenantID: 1, Code: coreconst.BASE_ROLE_CODE_USER, Status: enabled},
		&models.BaseDept{ID: 1, TenantID: 1, Status: enabled},
		&models.BaseUser{ID: 1, TenantID: 1, RoleID: 1, DeptID: 1, UserName: "profile-name", UserCode: "user-number", Status: enabled, Password: hash, PasswordHistory: "[]"},
		&models.BaseConfig{ID: 1, Site: int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_APP), Key: _const.BASE_CONFIG_KEY_SECURITY_MFA_POLICY, Value: mfaPolicyDisabled, Status: enabled},
	} {
		if err = client.WithContext(ctx).Create(fixture).Error; err != nil {
			t.Fatal(err)
		}
	}
	var sharedCache cache.Cache
	var cleanup func()
	sharedCache, cleanup, err = cache.NewCache(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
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
	var signer engine.Authenticator
	signer, err = jwt.NewAuthenticator(jwt.WithKey([]byte("login-username-test-only")))
	if err != nil {
		t.Fatal(err)
	}
	base := &biz.BaseCase{Cache: sharedCache}
	login := &LoginCase{
		BaseCase: base, loginLocker: loginLocker,
		baseUserCase:   NewBaseUserCase(base, data.NewBaseUserRepository(store)),
		baseTenantRepo: data.NewBaseTenantRepository(store),
		baseRoleCase:   NewBaseRoleCase(base, data.NewBaseRoleRepository(store)),
		baseDeptCase:   NewBaseDeptCase(base, data.NewBaseDeptRepository(store)),
		userToken:      authdata.NewUserToken(sharedCache, signer, "login-access:", "login-refresh:", time.Hour, 24*time.Hour),
		mfaCase:        &MfaCase{BaseCase: base, configCase: NewConfigCase(base, data.NewBaseConfigRepository(store), nil, nil, data.NewBaseLanguageRepository(store), nil, nil)},
	}
	for _, identifier := range []string{"profile-name", "user-number"} {
		if err = sharedCache.Set(loginCaptchaTypeKey(identifier), "digit", time.Minute); err != nil {
			t.Fatal(err)
		}
		const captchaToken = "verified-test-captcha"
		if err = sharedCache.Set(loginCaptchaTokenKey(identifier, captchaToken), identifier, time.Minute); err != nil {
			t.Fatal(err)
		}
		var res *basev1.LoginResponse
		res, err = login.Login(ctx, &basev1.LoginRequest{
			TenantCode: "test", UserName: identifier, CaptchaId: identifier, CaptchaCode: captchaToken,
			Password: &commonv1.SecretCrypto{Text: testPassword},
		})
		if identifier == "profile-name" {
			if err != nil || res.GetStatus() != basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED || res.GetAccessToken() == "" {
				t.Fatalf("用户名登录失败：%v", err)
			}
		} else if kratoserrors.Code(err) != 401 {
			t.Fatalf("独立的用户编号应被拒绝：%v", err)
		}
	}
}

// TestLoginAndRecoveryAccountLookup 验证登录只按用户名匹配，找回时独立查询三种标识。
func TestLoginAndRecoveryAccountLookup(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseUser{})
	ctx := t.Context()
	for _, row := range []*models.BaseUser{
		{ID: 1, TenantID: 1, UserName: "system-name", UserCode: "current-code", Phone: "13800138000", Email: "u@example.test", PasswordHistory: "[]"},
		{ID: 2, TenantID: 1, UserName: "another-name", UserCode: "another-code", Phone: "13800138000", PasswordHistory: "[]"},
		{ID: 3, TenantID: 2, UserName: "system-name", UserCode: "current-code", Phone: "13800138000", Email: "u@example.test", PasswordHistory: "[]"},
	} {
		if err := client.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	baseCase := &biz.BaseCase{}
	login := &LoginCase{BaseCase: baseCase, baseUserCase: NewBaseUserCase(baseCase, data.NewBaseUserRepository(store))}
	for _, test := range []struct {
		tenant int64
		value  string
		field  accountField
		wantID int64
	}{
		{1, "current-code", accountUserName, 0},
		{1, "u@example.test", accountUserName, 0},
		{1, "13800138000", accountUserName, 0},
		{1, "system-name", accountUserName, 1},
		{1, "u@example.test", accountEmail, 1},
		{1, "13800138000", accountPhone, 0},
		{2, "13800138000", accountPhone, 3},
		{2, "system-name", accountUserName, 3},
	} {
		row, err := login.findUserByIdentifier(ctx, test.tenant, test.value, test.field)
		if test.wantID == 0 {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Errorf("tenant=%d field=%d should reject %q: %+v, %v", test.tenant, test.field, test.value, row, err)
			}
			continue
		}
		if err != nil || row.ID != test.wantID {
			t.Errorf("tenant=%d field=%d expected %d: %+v, %v", test.tenant, test.field, test.wantID, row, err)
		}
	}
}
