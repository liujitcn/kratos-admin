package biz

import (
	"slices"
	"testing"

	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	adminbiz "github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
)

// TestListBaseMenu 验证同一菜单缓存下游客、角色、语言和父子权限相互隔离。
func TestListBaseMenu(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseMenu{}, &models.BaseUser{}, &models.BaseRole{}, &models.BaseLanguage{}, &models.BaseI18N{})
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	base := &biz.BaseCase{Cache: cache}
	languages := adminbiz.NewBaseLanguageCase(base, data.NewTransaction(store), data.NewBaseLanguageRepository(store))
	i18n := adminbiz.NewBaseI18nCase(base, data.NewBaseI18NRepository(store), languages, nil)
	menus := NewBaseMenuCase(base, data.NewBaseMenuRepository(store), NewBaseUserCase(base, data.NewBaseUserRepository(store)), NewBaseRoleCase(base, data.NewBaseRoleRepository(store)), i18n)
	const root = _const.BASE_MENU_APP_ROOT_ID
	const shared = `{"title":"公开","app":{"access":"PUBLIC"}}`
	const guest = `{"title":"游客","app":{"access":"GUEST_ONLY"}}`
	const private = `{"title":"个人","app":{"access":"AUTHENTICATED"}}`
	for _, row := range []any{
		&models.BaseMenu{ID: root, Type: 1, Status: 1, Meta: "{}"},
		&models.BaseMenu{ID: 1, ParentID: root, Type: 2, Sort: 3, Status: 1, Meta: shared},
		&models.BaseMenu{ID: 2, ParentID: root, Type: 2, Sort: 1, Status: 1, Meta: guest},
		&models.BaseMenu{ID: 3, ParentID: root, Type: 2, Sort: 2, Status: 1, Meta: private},
		&models.BaseMenu{ID: 4, ParentID: 1, Type: 3, Path: "add", Status: 1, Meta: shared},
		&models.BaseMenu{ID: 5, ParentID: 1, Type: 3, Path: "edit", Status: 1, Meta: private},
		&models.BaseMenu{ID: 6, ParentID: 1, Type: 3, Path: "login", Status: 1, Meta: guest},
		&models.BaseMenu{ID: 7, ParentID: 3, Type: 2, Status: 1, Meta: shared},
		&models.BaseMenu{ID: 8, ParentID: 1, Type: 3, Path: "disabled", Status: 2, Meta: shared},
		&models.BaseMenu{ID: 9, ParentID: 2, Type: 3, Path: "private-parent", Status: 1, Meta: shared},
		&models.BaseRole{ID: 10, TenantID: 1, Code: "user", Status: 1, Menus: "[99000000,1,2,5,6,7,8,9]"},
		&models.BaseRole{ID: 11, TenantID: 1, Code: "super", Status: 1, Menus: "[]"},
		&models.BaseUser{ID: 10, TenantID: 1, RoleID: 10, UserName: "user", Status: 1, PasswordHistory: "[]"},
		&models.BaseUser{ID: 11, TenantID: 1, RoleID: 11, UserName: "super", UserCode: "super", Status: 1, PasswordHistory: "[]"},
		&models.BaseLanguage{ID: 1, LanguageCode: "zh-CN", Status: 1, IsPrimary: true},
		&models.BaseLanguage{ID: 2, LanguageCode: "en-US", Status: 1},
		&models.BaseI18N{ID: 1, TargetKey: _const.I18N_TARGET_KEY_BASE_MENU_META_TITLE, TargetID: 1, Locale: "en-US", Name: "Shared"},
	} {
		if err = client.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		user          int64
		locale, title string
		ids           []int64
		buttons       []string
	}{
		{0, "zh-CN", "公开", []int64{2, 1}, []string{"add", "login"}},
		{10, "en-US", "Shared", []int64{1}, []string{"edit"}},
		{11, "zh-CN", "公开", []int64{3, 1, 7}, []string{"add", "edit"}},
		{0, "en-US", "Shared", []int64{2, 1}, []string{"add", "login"}},
	} {
		ctx := biz.WithLocale(t.Context(), tc.locale)
		if tc.user != 0 {
			ctx = engine.ContextWithAuthClaims(ctx, (&authdata.UserTokenPayload{TenantId: 1, UserId: tc.user}).MakeAuthClaims())
		}
		var items []*appv1.BaseMenu
		items, err = menus.ListBaseMenu(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, item := range items {
			ids = append(ids, item.Id)
			if item.Id == 1 && (item.GetMeta().GetTitle() != tc.title || !slices.Equal(item.Buttons, tc.buttons)) {
				t.Fatalf("用户 %d 标题或按钮错误 %v", tc.user, item)
			}
		}
		if !slices.Equal(ids, tc.ids) {
			t.Fatalf("用户 %d 页面 %v，期望 %v", tc.user, ids, tc.ids)
		}
	}
}
