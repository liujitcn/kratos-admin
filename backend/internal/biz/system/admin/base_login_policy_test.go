package biz

import (
	"testing"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// TestRefreshBaseLoginPolicy 验证受限用户刷新全量缓存后，管理端依然只返回本租户可见策略。
func TestRefreshBaseLoginPolicy(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseLoginPolicy), new(models.BaseLoginPolicyRule), new(models.BaseTenant), new(models.BaseUser))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	for _, row := range []any{
		&models.BaseTenant{ID: 2, Code: "tenant-b", Name: "租户乙", CreatedBy: 7},
		&models.BaseUser{ID: 8, TenantID: 2, UserName: "用户乙", CreatedBy: 7},
		&models.BaseLoginPolicy{ID: 1, ScopeType: loginpolicy.ScopeGlobal, Status: 1, CreatedBy: 7},
		&models.BaseLoginPolicy{ID: 2, ScopeType: loginpolicy.ScopeUser, TenantID: 2, UserID: 8, Status: 1, CreatedBy: 7},
		&models.BaseLoginPolicy{ID: 3, ScopeType: loginpolicy.ScopeTenant, TenantID: 3, Status: 1, CreatedBy: 9},
		&models.BaseLoginPolicy{ID: 4, ScopeType: loginpolicy.ScopeTenant, TenantID: 2, Status: 1, CreatedBy: 9, DeletedAt: 1},
		&models.BaseLoginPolicyRule{ID: 1, PolicyID: 2, Status: 1, CreatedBy: 7},
		&models.BaseLoginPolicyRule{ID: 2, PolicyID: 3, Status: 1, CreatedBy: 7},
		&models.BaseLoginPolicyRule{ID: 3, PolicyID: 2, Status: 1, CreatedBy: 7, DeletedAt: 1},
	} {
		if err = client.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	policies := NewBaseLoginPolicyCase(&biz.BaseCase{Cache: cache}, store, data.NewBaseLoginPolicyRepository(store),
		data.NewBaseLoginPolicyRuleRepository(store), data.NewBaseTenantRepository(store), data.NewBaseUserRepository(store))
	user := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "tenant-b", UserId: 9, DataScope: gorm.DataScopeSelfUser}
	ctx := engine.ContextWithAuthClaims(t.Context(), user.MakeAuthClaims())
	if err = policies.RefreshBaseLoginPolicy(ctx); err != nil {
		t.Fatal(err)
	}
	var snapshot loginpolicy.PolicySet
	snapshot, err = loginpolicy.LoadFromCacheStrict(cache)
	if err != nil {
		t.Fatal(err)
	}
	cached := snapshot.Policies
	if len(cached) != 3 || cached[0].ID != 1 || cached[1].ID != 2 || cached[2].ID != 3 ||
		len(cached[1].Rules) != 1 || cached[1].Rules[0].ID != 1 || len(cached[2].Rules) != 1 || cached[2].Rules[0].ID != 2 {
		t.Errorf("登录策略缓存不完整或包含已删除记录，策略数 %d", len(cached))
	}
	var page *adminv1.PageBaseLoginPolicyResponse
	page, err = policies.PageBaseLoginPolicy(ctx, &adminv1.PageBaseLoginPolicyRequest{PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	items := page.GetBaseLoginPolicies()
	if page.GetTotal() != 1 || len(items) != 1 || items[0].GetId() != 2 || len(items[0].GetRules()) != 1 ||
		items[0].GetTenantName() != "" || items[0].GetUserName() != "" {
		t.Fatalf("管理端应仅展示本租户策略和规则，并保留租户及用户名称的访问限制，结果 %v", page)
	}
}
