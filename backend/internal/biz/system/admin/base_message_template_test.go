package biz

import (
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// TestPasswordRecoveryTemplateBindingRequiresPlatformAdmin 验证非平台管理员不能配置重置邮件模板。
func TestPasswordRecoveryTemplateBindingRequiresPlatformAdmin(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseMessageCategory{}, &models.BaseMessageProvider{})
	ctx := t.Context()
	for _, row := range []any{
		&models.BaseMessageProvider{ID: 1, Provider: "email", Config: "{}"},
		&models.BaseMessageCategory{ID: 7, Code: _const.MessageCategoryPasswordRecovery, ProviderID: "[1]"},
		&models.BaseMessageCategory{ID: 8, Code: "OTHER", ProviderID: "[1]"},
	} {
		if err := client.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	templateCase := &BaseMessageTemplateCase{
		BaseCase: &biz.BaseCase{}, categoryRepo: data.NewBaseMessageCategoryRepository(store), providerRepo: data.NewBaseMessageProviderRepository(store),
	}
	for _, tc := range []struct {
		name, tenantCode, roleCode string
		categoryID                 int64
		wantStatus                 int
	}{
		{name: "平台管理员", tenantCode: gorm.DefaultTenantCode, roleCode: coreconst.BASE_ROLE_CODE_ADMIN, categoryID: 7, wantStatus: 200},
		{name: "其他租户", tenantCode: "0001", roleCode: coreconst.BASE_ROLE_CODE_ADMIN, categoryID: 7, wantStatus: 403},
		{name: "平台普通账号", tenantCode: gorm.DefaultTenantCode, roleCode: coreconst.BASE_ROLE_CODE_USER, categoryID: 7, wantStatus: 403},
		{name: "普通模板沿用现有权限", tenantCode: "0001", roleCode: coreconst.BASE_ROLE_CODE_ADMIN, categoryID: 8, wantStatus: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			identity := &authdata.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: tc.tenantCode, RoleCode: tc.roleCode, DataScope: gorm.DataScopeAll}
			err := templateCase.validateBinding(engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims()), tc.categoryID, 1)
			if errors.Code(err) != tc.wantStatus {
				t.Fatalf("模板权限校验返回 %v，预期状态码 %d", err, tc.wantStatus)
			}
		})
	}
}
