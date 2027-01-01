package biz

import (
	"testing"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// TestUpdateBaseTableArchive 验证关闭删源开关和清空其他可选项后不会沿用旧值。
func TestUpdateBaseTableArchive(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseTableArchive), new(models.BaseUser))
	row := &models.BaseTableArchive{ID: 1, TableName_: "base_user", SourceName: "default", ArchiveMode: 1, OnlineRetentionDays: 365, ArchiveRetentionDays: 30, DeleteAfterVerify: 1, Status: 1, BatchSize: 5000, OSSPrefix: "old"}
	err := client.Create(row).Error
	if err != nil {
		t.Fatal(err)
	}
	c := NewBaseTableArchiveCase(&biz.BaseCase{GormClients: map[string]*gorm.Client{"default": client}}, data.NewBaseTableArchiveRepository(store))
	ctx := engine.ContextWithAuthClaims(t.Context(), (&authdata.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: "0000", RoleCode: "super"}).MakeAuthClaims())
	err = c.UpdateBaseTableArchive(ctx, &adminv1.BaseTableArchiveForm{Id: 1, SourceName: "default", TableName: "base_user", ArchiveMode: 1, OnlineRetentionDays: 365, ArchiveRetentionDays: 0, BatchSize: 5001, DeleteAfterVerify: false})
	if err != nil {
		t.Fatal(err)
	}
	var got models.BaseTableArchive
	if err = client.First(&got, 1).Error; err != nil {
		t.Fatal(err)
	}
	if got.DeleteAfterVerify != 0 || got.ArchiveRetentionDays != 0 || got.OSSPrefix != "" || got.BatchSize != 5001 || got.Status != 1 {
		t.Fatalf("归档配置未正确更新: %+v", got)
	}
}
