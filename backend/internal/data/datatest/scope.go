package datatest

import (
	"testing"

	admindata "github.com/liujitcn/kratos-admin/backend/internal/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/database/gorm/driver"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// NewScopedData 用真实的租户和数据范围回调搭建独立的 SQLite 测试库。
func NewScopedData(t *testing.T, tables ...any) (*kitgorm.Client, *data.Data) {
	t.Helper()
	const dialect = "admin-scope-sqlite"
	driver.Opens[dialect] = sqlite.Open
	t.Cleanup(func() { delete(driver.Opens, dialect) })
	client, cleanup, err := kitgorm.NewGormClient(&configv1.Data_Database{Driver: dialect, Source: ":memory:"}, kitgorm.WithMigrateModels(tables...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	for _, model := range tables {
		// SQLite 自增主键需要 INTEGER 类型。
		stmt := &gorm.Statement{DB: client.DB}
		if err = stmt.Parse(model); err != nil {
			t.Fatal(err)
		}
		stmt.Schema.FieldsByName["ID"].DataType = schema.Int
	}
	if err = client.AutoMigrate(tables...); err != nil {
		t.Fatal(err)
	}
	clients := map[string]*kitgorm.Client{kitgorm.DefaultClientName: client}
	if err = admindata.RegisterDataScopeExcludes(clients); err != nil {
		t.Fatal(err)
	}
	var store *data.Data
	store, err = data.NewData(clients)
	if err != nil {
		t.Fatal(err)
	}
	return client, store
}
