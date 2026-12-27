package data_test

import (
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/gen"
)

// TestRegisterDataScopeExcludes 验证共享表跨创建人可查，租户、软删除、其他表和写入仍受原有约束。
func TestRegisterDataScopeExcludes(t *testing.T) {
	shared := []any{
		&models.BaseLanguage{ID: 1, LanguageCode: "zh-CN"},
		&models.BaseI18NCustom{ID: 1, Site: 2, Key: "title", Locale: "zh-CN"},
		&models.BaseLoginPolicy{ID: 1, ScopeType: 2},
		&models.BaseLoginPolicyRule{ID: 1, PolicyID: 1},
		&models.BaseRateLimitRule{ID: 1, Code: "sample"},
		&models.BaseAPIRateLimitPolicy{ID: 1, RuleID: 1},
		&models.AiProvider{ID: 1, Name: "local"},
		&models.AiModel{ID: 1, ProviderID: 1, ModelName: "sample"},
		&models.AiShortcut{ID: 1, ShortcutKey: "sample"},
	}
	tables := append([]any{new(models.BaseDict), new(models.BaseDictItem), new(models.BaseRole)}, shared...)
	client, store := datatest.NewScopedData(t, tables...)
	creator := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "tenant-b", UserId: 7, DataScope: gorm.DataScopeSelfUser}
	creatorCtx := engine.ContextWithAuthClaims(t.Context(), creator.MakeAuthClaims())
	var err error
	for _, row := range append(shared,
		&models.BaseDict{ID: 1, Code: "color"},
		&models.BaseDict{ID: 2, Code: "size", DeletedAt: 1},
		&models.BaseDictItem{ID: 10, DictID: 1, Value: "red"},
		&models.BaseRole{ID: 1, Code: "operator"},
	) {
		if err = client.WithContext(creatorCtx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = client.Create(&models.AiShortcut{ID: 2, TenantID: 3, CreatedBy: 9, ShortcutKey: "other"}).Error; err != nil {
		t.Fatal(err)
	}
	identity := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "tenant-b", UserId: 9, DataScope: gorm.DataScopeSelfUser}
	ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	var total int64
	for _, row := range shared {
		if err = client.WithContext(ctx).Model(row).Count(&total).Error; err != nil || total != 1 {
			t.Errorf("%T 应仅查到本租户可见的共享数据，总数 %d，错误 %v", row, total, err)
		}
	}
	var dicts []*models.BaseDict
	dicts, total, err = data.NewBaseDictRepository(store).Page(ctx, 1, 10)
	if err != nil || total != 1 || len(dicts) != 1 || dicts[0].ID != 1 || dicts[0].CreatedBy != creator.UserId {
		t.Fatalf("字典分页异常，记录 %v，总数 %d，错误 %v", dicts, total, err)
	}
	var item *models.BaseDictItem
	item, err = data.NewBaseDictItemRepository(store).FindByID(ctx, 10)
	if err != nil || item.Value != "red" || item.CreatedBy != creator.UserId {
		t.Fatalf("字典项查询异常，记录 %v，错误 %v", item, err)
	}
	query := store.Query(ctx)
	var shortcuts []*models.AiShortcut
	shortcuts, err = query.AiShortcut.WithContext(ctx).Find()
	if err != nil || len(shortcuts) != 1 || shortcuts[0].ID != 1 || shortcuts[0].TenantID != creator.TenantId || shortcuts[0].CreatedBy != creator.UserId {
		t.Fatalf("快捷入口应保留创建人和租户，仅本租户可见，结果 %v，错误 %v", shortcuts, err)
	}
	total, err = query.BaseRole.WithContext(ctx).Count()
	if err != nil || total != 0 {
		t.Fatalf("其他表应按本人过滤，总数 %d，错误 %v", total, err)
	}
	var result gen.ResultInfo
	result, err = query.BaseDict.WithContext(ctx).Where(query.BaseDict.ID.Eq(1)).Update(query.BaseDict.Name, "颜色")
	if err != nil || result.RowsAffected != 0 {
		t.Fatalf("不应更新他人字典，结果 %v，错误 %v", result, err)
	}
	result, err = query.BaseDictItem.WithContext(ctx).Where(query.BaseDictItem.ID.Eq(10)).Delete()
	if err != nil || result.RowsAffected != 0 {
		t.Fatalf("不应删除他人字典项，结果 %v，错误 %v", result, err)
	}
	result, err = query.AiShortcut.WithContext(ctx).Where(query.AiShortcut.ID.Eq(1)).Update(query.AiShortcut.Title, "新标题")
	if err != nil || result.RowsAffected != 0 {
		t.Fatalf("不应更新他人快捷入口，结果 %v，错误 %v", result, err)
	}
	result, err = query.BaseLoginPolicyRule.WithContext(ctx).Where(query.BaseLoginPolicyRule.ID.Eq(1)).Delete()
	if err != nil || result.RowsAffected != 0 {
		t.Fatalf("不应删除他人登录策略规则，结果 %v，错误 %v", result, err)
	}
	result, err = query.AiShortcut.WithContext(creatorCtx).Where(query.AiShortcut.ID.Eq(1)).Update(query.AiShortcut.Title, "新标题")
	if err != nil || result.RowsAffected != 1 {
		t.Fatalf("创建人应能更新自己的快捷入口，结果 %v，错误 %v", result, err)
	}
}
