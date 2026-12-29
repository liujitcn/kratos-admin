package biz

import (
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	basebiz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
)

// TestUpdateProfileAccountName 验证资料编辑复用账号行，只补齐空编号，并受自动注册配置控制。
func TestUpdateProfileAccountName(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseConfig{}, &models.BaseLanguage{}, &models.BaseUser{})
	const enabled = coreconst.STATUS_STATUS_ENABLE
	autoRegister := &models.BaseConfig{ID: 1, Site: _const.BASE_CONFIG_SITE_APP, Key: _const.BASE_CONFIG_KEY_OAUTH_AUTO_REGISTER, Value: "true", Status: enabled}
	for _, fixture := range []any{
		autoRegister,
		&models.BaseConfig{ID: 2, Site: _const.BASE_CONFIG_SITE_SYSTEM, Key: runtimeconfig.SecurityIdentityKey, Value: "{\"reserved_usernames\":[\"root\"]}", Status: enabled},
		&models.BaseUser{ID: 1, TenantID: 1, UserName: "before", UserCode: "existing-code", Status: enabled, PasswordHistory: "[]"},
		&models.BaseUser{ID: 2, TenantID: 1, UserName: "empty-code", UserCode: "", Status: enabled, PasswordHistory: "[]"},
	} {
		if err := client.Create(fixture).Error; err != nil {
			t.Fatal(err)
		}
	}
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	base := &biz.BaseCase{Cache: cache}
	users := data.NewBaseUserRepository(store)
	configs := basebiz.NewConfigCase(base, data.NewBaseConfigRepository(store), nil, nil, data.NewBaseLanguageRepository(store), nil, nil)
	auth := NewAuthCase(base, NewBaseUserCase(base, users), nil, configs, nil, data.NewTransaction(store))
	for _, row := range []struct {
		id   int64
		name string
		code string
	}{
		{1, "after", "existing-code"},
		{2, "filled-code", "filled-code"},
	} {
		identity := &authdata.UserTokenPayload{UserId: row.id, TenantId: 1, TenantCode: "test"}
		ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
		err = auth.UpdateUserProfile(ctx, &appv1.UserProfileForm{UserName: row.name, UserCode: new("client-injected-code")})
		if err != nil {
			t.Fatal(err)
		}
		var user *models.BaseUser
		user, err = users.FindByID(t.Context(), row.id)
		if err != nil {
			t.Fatal(err)
		}
		if user.UserName != row.name || user.UserCode != row.code {
			t.Fatalf("账号或登录编号不匹配：%s %s", user.UserName, user.UserCode)
		}
	}
	if err = client.Model(autoRegister).Update("value", "false").Error; err != nil {
		t.Fatal(err)
	}
	if err = cache.Del(_const.BaseConfigCacheKey(int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_APP))); err != nil {
		t.Fatal(err)
	}
	identity := &authdata.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: "test"}
	ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	err = auth.UpdateUserProfile(ctx, &appv1.UserProfileForm{UserName: "not-allowed"})
	if errors.Code(err) != 403 {
		t.Fatalf("关闭配置时应拒绝修改用户名: %v", err)
	}
}

// TestUpdateProfileIdentity 验证个人资料保存会拦截重复值，并允许清空后让其他账号复用。
func TestUpdateProfileIdentity(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseTenant{}, &models.BaseUser{})
	const phone = "13800138000"
	const email = "old@example.test"
	const idCode = "ID1234"
	const enabled = coreconst.STATUS_STATUS_ENABLE
	for _, fixture := range []any{
		&models.BaseTenant{ID: 1, Code: "0000"},
		&models.BaseUser{ID: 1, TenantID: 1, UserName: "owner", UserCode: "owner", Status: enabled, Phone: phone, Email: email, IDType: 1, IDCode: idCode},
		&models.BaseUser{ID: 2, TenantID: 1, UserName: "editor", UserCode: "editor", Status: enabled},
	} {
		if err := client.Create(fixture).Error; err != nil {
			t.Fatal(err)
		}
	}
	base := &biz.BaseCase{}
	users := data.NewBaseUserRepository(store)
	auth := NewAuthCase(base, NewBaseUserCase(base, users), nil, nil, nil, data.NewTransaction(store))
	editor := &authdata.UserTokenPayload{UserId: 2, TenantId: 1, TenantCode: "0000"}
	editorCtx := engine.ContextWithAuthClaims(t.Context(), editor.MakeAuthClaims())
	for _, form := range []*appv1.UserProfileForm{
		{Phone: new(phone)}, {Email: email}, {IdType: 1, IdCode: idCode},
	} {
		if err := auth.UpdateUserProfile(editorCtx, form); errors.Code(err) != 409 {
			t.Fatalf("预期资料重复返回冲突，实际 %v", err)
		}
	}
	owner := &authdata.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: "0000"}
	ownerCtx := engine.ContextWithAuthClaims(t.Context(), owner.MakeAuthClaims())
	err := auth.UpdateUserProfile(ownerCtx, &appv1.UserProfileForm{Phone: new("")})
	if err != nil {
		t.Fatal(err)
	}
	if err = auth.UpdateUserProfile(editorCtx, &appv1.UserProfileForm{Phone: new(phone), Email: email, IdType: 1, IdCode: idCode}); err != nil {
		t.Fatal(err)
	}
	var profile *models.BaseUser
	profile, err = users.FindByID(t.Context(), editor.UserId)
	if err != nil || profile.Phone != phone || profile.Email != email || profile.IDType != 1 || profile.IDCode != idCode {
		t.Fatalf("未按预期保存资料，错误 %v", err)
	}
}
