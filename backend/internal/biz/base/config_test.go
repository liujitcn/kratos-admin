package biz

import (
	"maps"
	"testing"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// TestGetI18nCustom 验证按语言和键补齐默认文案，保留当前租户、站点、启用状态和软删除边界。
func TestGetI18nCustom(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseTenant), new(models.BaseI18NCustom))
	config := NewConfigCase(&biz.BaseCase{}, nil, nil, data.NewBaseI18NCustomRepository(store), nil, data.NewBaseTenantRepository(store), nil)
	user := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "tenant-b", UserId: 9, DataScope: gorm.DataScopeSelfUser}
	ctx := engine.ContextWithAuthClaims(t.Context(), user.MakeAuthClaims())
	err := client.Create([]*models.BaseI18NCustom{
		{ID: 1, TenantID: 2, Site: 2, Locale: "zh-CN", Key: "title", Value: "本地", Status: 1, CreatedBy: 7},
		{ID: 2, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "title", Value: "默认", Status: 1, CreatedBy: 7},
		{ID: 3, TenantID: 5, Site: 2, Locale: "en-US", Key: "title", Value: "Title", Status: 1, CreatedBy: 7},
		{ID: 4, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "help", Value: "帮助", Status: 1, CreatedBy: 7},
		{ID: 5, TenantID: 5, Site: 3, Locale: "zh-CN", Key: "app", Status: 1, CreatedBy: 7},
		{ID: 6, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "disabled", Status: 2, CreatedBy: 7},
		{ID: 7, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "deleted", Status: 1, DeletedAt: 1, CreatedBy: 7},
		{ID: 8, TenantID: 3, Site: 2, Locale: "zh-CN", Key: "other", Status: 1, CreatedBy: 9},
		{ID: 9, TenantID: 0, Site: 2, Locale: "zh-CN", Key: "zero", Status: 1, CreatedBy: 9},
	}).Error
	if err != nil {
		t.Fatal(err)
	}
	check := func(expected map[string]string) {
		t.Helper()
		var response *basev1.GetI18nCustomResponse
		response, err = config.GetI18nCustom(ctx, &basev1.GetI18nCustomRequest{Site: basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN})
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]string)
		for _, item := range response.GetItems() {
			got[item.GetLocale()+"/"+item.GetKey()] = item.GetValue()
		}
		if len(response.GetItems()) != len(expected) || !maps.Equal(got, expected) {
			t.Errorf("文案为 %v，期望 %v", got, expected)
		}
	}
	check(map[string]string{"zh-CN/title": "本地"})
	if err = client.Create(&models.BaseTenant{ID: 5, Code: gorm.DefaultTenantCode, Status: 1, CreatedBy: 7}).Error; err != nil {
		t.Fatal(err)
	}
	check(map[string]string{"zh-CN/title": "本地", "en-US/title": "Title", "zh-CN/help": "帮助"})
	query := store.Query(ctx)
	var total int64
	total, err = query.BaseI18NCustom.WithContext(ctx).Count()
	if err != nil || total != 1 {
		t.Fatalf("普通查询应只读取本租户文案，数量 %d，错误 %v", total, err)
	}
	total, err = query.BaseTenant.WithContext(ctx).Count()
	if err != nil || total != 0 {
		t.Fatalf("回退查询不应放开租户表，数量 %d，错误 %v", total, err)
	}
}
