package admin

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	biz "github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	admindata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	corebiz "github.com/liujitcn/kratos-core/biz"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
	_ "github.com/liujitcn/kratos-kit/database/gorm/driver/mysql"
	_ "github.com/liujitcn/kratos-kit/database/gorm/driver/postgres"
)

// TestArchiveWithAuthenticatedContext 验证手工调度归档时允许受控 SQL，且不污染原客户端的数据隔离。
func TestArchiveWithAuthenticatedContext(t *testing.T) {
	for driver, env := range map[string]string{"mysql": "KRATOS_ARCHIVE_TEST_DSN", "postgres": "KRATOS_POSTGRES_TEST_DSN"} {
		t.Run(driver, func(t *testing.T) {
			dsn := os.Getenv(env)
			if dsn == "" {
				t.Skipf("设置 %s 指向独立测试库后运行", env)
			}
			checkArchive(t, driver, dsn)
		})
	}
}

// checkArchive 使用独立测试表核对指定数据库的归档行为。
func checkArchive(t *testing.T, driver, dsn string) {
	client, cleanup, err := gorm.NewGormClient(&configv1.Data_Database{Driver: driver, Source: dsn})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	var sqlDB *sql.DB
	sqlDB, err = client.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	name := "e2e_archive_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	resource := archiveResourceDefinition{tableName: name, timeColumn: "created_at", archiveTableName: biz.ArchiveHistoryPrefix + name, recordID: 1}
	_, err = sqlDB.ExecContext(t.Context(), "CREATE TABLE "+name+" (id BIGINT PRIMARY KEY, created_at TIMESTAMP NOT NULL, title VARCHAR(20))")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, cleanupErr := sqlDB.Exec("DROP TABLE IF EXISTS " + resource.archiveTableName + ", " + name)
		if cleanupErr != nil {
			t.Error(cleanupErr)
		}
	})
	_, err = sqlDB.ExecContext(t.Context(), "INSERT INTO "+name+" VALUES (1,'2000-01-01','a'),(2,'2000-01-01','b'),(3,'2037-01-01','c')")
	if err != nil {
		t.Fatal(err)
	}
	identity := &data.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: "0000", RoleCode: "super"}
	ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	cutoff := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if driver == biz.SqlDriverPostgres {
		path := t.TempDir() + "/archive.sql"
		if err = dumpPostgresArchiveFile(ctx, client, name, "id IN (1)", path); err != nil {
			t.Fatal(err)
		}
		var dump []byte
		dump, err = os.ReadFile(path)
		if err != nil || !bytes.Contains(dump, []byte("'a'")) || bytes.Count(dump, []byte("INSERT INTO")) != 1 {
			t.Fatalf("条件导出未仅保留目标行: %s, %v", dump, err)
		}
		storage := &verificationStorage{content: []byte("损坏的副本")}
		var removed int64
		_, removed, _, _, _, err = archiveIntoOSS(ctx, storage, client, nil, resource, &models.BaseTableArchive{BatchSize: 1}, cutoff, true)
		if err == nil || removed != 0 || storage.deleted == "" {
			t.Fatalf("未阻止损坏归档删源：%d, %v", removed, err)
		}
	}
	var archived, deleted int64
	archived, deleted, err = archiveIntoCurrentDatabase(ctx, client, resource, cutoff, 1, false)
	if err != nil || archived != 2 || deleted != 0 {
		t.Fatalf("保留在线数据归档 = %d/%d, err = %v", archived, deleted, err)
	}
	resource.recordID = 2
	_, err = sqlDB.ExecContext(ctx, "UPDATE "+name+" SET title='A' WHERE id=1")
	if err != nil {
		t.Fatal(err)
	}
	_, deleted, err = archiveIntoCurrentDatabase(ctx, client, resource, cutoff, 1, true)
	if err == nil || deleted != 0 {
		t.Fatalf("副本内容不一致时不应删源: %d, %v", deleted, err)
	}
	_, err = sqlDB.ExecContext(ctx, "UPDATE "+name+" SET title='a' WHERE id=1")
	if err != nil {
		t.Fatal(err)
	}
	archived, deleted, err = archiveIntoCurrentDatabase(ctx, client, resource, cutoff, 1, true)
	if err != nil || archived != 2 || deleted != 2 {
		t.Fatalf("校验后删除归档 = %d/%d, err = %v", archived, deleted, err)
	}
	var ids []int64
	ids, err = listArchiveIDs(ctx, client, resource, cutoff.AddDate(100, 0, 0), 10, 0)
	if err != nil || !slices.Equal(ids, []int64{3}) {
		t.Fatalf("剩余在线主键 = %v, err = %v", ids, err)
	}
	var count int64
	count, err = countArchiveRows(ctx, client, resource, cutoff)
	if err != nil || count != 0 {
		t.Fatalf("剩余历史行数 = %d, err = %v", count, err)
	}
	// 模拟恢复后再次归档：第一批的内容一致，第二批已被编辑，应当分别留下可恢复记录和失败记录。
	_, err = sqlDB.ExecContext(ctx, "INSERT INTO "+name+" VALUES (1,'2000-01-01','a'),(2,'2000-01-01','B')")
	if err != nil {
		t.Fatal(err)
	}
	metadata, store := datatest.NewScopedData(t, new(models.BaseTableArchiveRecord))
	if err = metadata.Create(&models.BaseTableArchiveRecord{ID: 2}).Error; err != nil {
		t.Fatal(err)
	}
	task := NewTableArchiveTask(&corebiz.BaseCase{GormClients: map[string]*gorm.Client{"default": client}}, nil, admindata.NewBaseTableArchiveRecordRepository(store))
	config := &models.BaseTableArchive{ID: 1, TableName_: name, SourceName: "default", OnlineRetentionDays: 180, BatchSize: 1, DeleteAfterVerify: 1, ArchiveMode: int32(adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_INTERNAL_DATABASE)}
	archived, deleted, err = task.archiveOne(t.Context(), config)
	if err == nil || archived != 1 || deleted != 1 {
		t.Fatalf("部分失败归档结果 = %d/%d, err = %v", archived, deleted, err)
	}
	var completed, failed models.BaseTableArchiveRecord
	if err = metadata.First(&completed, 3).Error; err != nil {
		t.Fatal(err)
	}
	if err = metadata.First(&failed, 4).Error; err != nil {
		t.Fatal(err)
	}
	var batchID int64
	if err = sqlDB.QueryRowContext(ctx, "SELECT "+biz.ArchiveBatchColumn+" FROM "+resource.archiveTableName+" WHERE id=1").Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	if batchID != completed.ID || completed.Status != int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_SUCCESS) || completed.DeletedRows != 1 || failed.Status != int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_FAILED) {
		t.Fatalf("已提交行无法恢复或失败批次未记录：%d %+v %+v", batchID, completed, failed)
	}
	if err = client.DB.WithContext(ctx).Exec("SELECT 1").Error; !errors.Is(err, gorm.ErrRawDataIsolationUnsupported) {
		t.Fatalf("原客户端仍应拒绝无旁路的 SQL，实际 = %v", err)
	}
}

// TestArchiveRetention 验证仅清理到期的归档批次，不按业务发生时间误删新批次，也不丢弃无批次信息的旧记录。
func TestArchiveRetention(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseTableArchiveRecord))
	task := NewTableArchiveTask(&corebiz.BaseCase{GormClients: map[string]*gorm.Client{"default": client}}, nil, admindata.NewBaseTableArchiveRecordRepository(store))
	cfg := &models.BaseTableArchive{ID: 1, TableName_: "base_login_log", SourceName: "default", ArchiveRetentionDays: 30, ArchiveMode: int32(adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_OSS)}
	now := time.Now()
	table := biz.ArchiveHistoryPrefix + cfg.TableName_
	var err error
	for i, day := range []int{31, 0, 31} {
		finished := now.AddDate(0, 0, -day)
		row := &models.BaseTableArchiveRecord{ID: int64(i + 1), ArchiveID: cfg.ID, SourceName: cfg.SourceName, TableName_: cfg.TableName_, ArchiveTableName: table, ArchiveMode: int32(adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_INTERNAL_DATABASE), CutoffAt: finished.AddDate(0, 0, -180), FinishedAt: finished, StartedAt: finished, Status: int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_SUCCESS)}
		if i == 2 {
			row.ArchiveTableName = "base_table_archive_" + cfg.TableName_
		}
		if err = client.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	type entry struct {
		ID         int64
		OccurredAt time.Time
		RecordID   int64 `gorm:"column:kratos_archive_record_id"`
	}
	if err = client.Table(table).AutoMigrate(&entry{}); err != nil {
		t.Fatal(err)
	}
	if err = client.Table(table).Create(&[]entry{{1, now.AddDate(0, 0, -212), 1}, {2, now.AddDate(0, 0, -181), 2}}).Error; err != nil {
		t.Fatal(err)
	}
	if err = task.cleanupArchiveRetention(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	var remaining []entry
	if err = client.Table(table).Find(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].RecordID != 2 {
		t.Fatalf("保留批次错误：%v", remaining)
	}
	var legacy models.BaseTableArchiveRecord
	if err = client.First(&legacy, 3).Error; err != nil || legacy.Status != int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_SUCCESS) {
		t.Fatalf("旧归档应仍可恢复: %v, %v", legacy.Status, err)
	}
}
