package useridentity_test

import (
	"context"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/useridentity"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/sdk"
)

type identityTestKey struct{}

// Derive 返回专用于测试环境的固定密钥。
func (identityTestKey) Derive(context.Context, string) ([]byte, error) {
	return []byte("test-user-identity-key-32-bytes!"), nil
}

// TestCheckUnique 验证联系方式和证件组合按租户判重，并排除本人、空值及软删除。
func TestCheckUnique(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseTenant{}, &models.BaseUser{},
		&models.BaseRedactRule{}, &models.BaseRedactOutputPolicy{}, &models.BaseRedactStoragePolicy{}, &models.BaseRedactStorageValue{})

	for _, row := range []any{
		&models.BaseTenant{ID: 1, Code: "0000"}, &models.BaseTenant{ID: 2, Code: "0002"},
		&models.BaseRedactRule{ID: 1, Code: "test_mask", RuleType: "FIXED_LENGTH", DefaultParams: `{"fixed_length":{"char":"X"}}`, Status: 1},
		&models.BaseRedactStoragePolicy{ID: 1, TenantID: 1, SourceName: "default", TableName_: "base_user", ColumnName: "phone", RuleID: 1, RuleParams: "{}", Status: 1},
		&models.BaseRedactStoragePolicy{ID: 2, TenantID: 1, SourceName: "default", TableName_: "base_user", ColumnName: "email", RuleID: 1, RuleParams: "{}", Status: 1},
		&models.BaseRedactStoragePolicy{ID: 3, TenantID: 1, SourceName: "default", TableName_: "base_user", ColumnName: "id_code", RuleID: 1, RuleParams: "{}", Status: 1},
	} {
		if err := client.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	originalKey := sdk.Runtime.GetKey()
	sdk.Runtime.SetKey(identityTestKey{})
	t.Cleanup(func() { sdk.Runtime.SetKey(originalKey) })
	resolver, err := kit.NewRedactPolicyResolver(map[string]*gorm.Client{gorm.DefaultClientName: client})
	if err != nil {
		t.Fatal(err)
	}
	if err = resolver.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}

	const phone = "13800138000"
	const email = "shared@example.test"
	const idCode = "TEST1234"
	users := data.NewBaseUserRepository(store)
	for _, user := range []*models.BaseUser{
		{ID: 11, TenantID: 1, UserName: "used", UserCode: "used", Phone: phone, Email: email, IDType: 1, IDCode: idCode, CreatedBy: 11},
		{ID: 12, TenantID: 1, UserName: "deleted", UserCode: "deleted", Phone: "13900139000", Email: "deleted@example.test", IDType: 1, IDCode: "REMOVED", DeletedAt: 1, CreatedBy: 12},
		{ID: 13, TenantID: 1, UserName: "editor", UserCode: "editor", CreatedBy: 13},
	} {
		if err = users.Create(t.Context(), user); err != nil {
			t.Fatal(err)
		}
	}

	ctx := engine.ContextWithAuthClaims(t.Context(), (&authdata.UserTokenPayload{UserId: 13, TenantId: 1, TenantCode: "0000", DataScope: gorm.DataScopeSelfUser}).MakeAuthClaims())
	for _, tc := range []struct {
		name  string
		user  models.BaseUser
		field string
	}{
		{"手机号重复", models.BaseUser{ID: 13, TenantID: 1, Phone: phone}, "phone"},
		{"邮箱重复", models.BaseUser{ID: 13, TenantID: 1, Email: email}, "email"},
		{"证件组合重复", models.BaseUser{ID: 13, TenantID: 1, IDType: 1, IDCode: idCode}, "id_type,id_code"},
		{"相同证件号不同类型", models.BaseUser{ID: 13, TenantID: 1, IDType: 2, IDCode: idCode}, ""},
		{"相同掩码不同原值", models.BaseUser{ID: 13, TenantID: 1, Phone: "13900138000", Email: "unique@example.test", IDType: 1, IDCode: "DIFF1234"}, ""},
		{"本人未修改", models.BaseUser{ID: 11, TenantID: 1, Phone: phone, Email: email, IDType: 1, IDCode: idCode}, ""},
		{"跨租户复用", models.BaseUser{TenantID: 2, Phone: phone, Email: email, IDType: 1, IDCode: idCode}, ""},
		{"软删除后复用", models.BaseUser{TenantID: 1, Phone: "13900139000", Email: "deleted@example.test", IDType: 1, IDCode: "REMOVED"}, ""},
		{"允许留空", models.BaseUser{TenantID: 1, IDType: 1}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := store.Transaction(ctx, func(txCtx context.Context) error {
				return useridentity.CheckUnique(txCtx, users, &tc.user)
			})
			if tc.field == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			reply := errors.FromError(err)
			if reply.GetCode() != 409 || reply.GetMetadata()[errorsx.METADATA_KEY_FIELD] != tc.field {
				t.Fatalf("预期 %s 字段冲突，实际 %v", tc.field, err)
			}
		})
	}

	err = useridentity.UpdatePhone(ctx, store, users, 13, 1, phone)
	if errors.Code(err) != 409 {
		t.Fatalf("更新手机号时应拒绝重复，实际 %v", err)
	}
	if err = useridentity.UpdatePhone(ctx, store, users, 13, 1, "13900139000"); err != nil {
		t.Fatal(err)
	}
	var updated *models.BaseUser
	updated, err = users.FindByID(t.Context(), 13)
	if err != nil || updated.Phone != "13900139000" {
		t.Fatalf("未更新选定的手机号，错误 %v", err)
	}
}
