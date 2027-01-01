package admin

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/backup"
	biz "github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/internal/i18n"
	coreBiz "github.com/liujitcn/kratos-core/biz"
	_const "github.com/liujitcn/kratos-core/const"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/oss"
	"github.com/liujitcn/kratos-kit/transport/cron"
	db "gorm.io/gorm"
)

const (
	// TableArchiveTaskName 是表归档任务的稳定调用目标。
	TableArchiveTaskName = "system.admin.BaseTableArchive"
	archiveBatchSize     = 5000
	archiveStaleAfter    = 24 * time.Hour
)

var (
	archiveTableNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
)

var _ cron.TaskExec = (*TableArchiveTask)(nil)

// TableArchiveTask 按归档配置将当前数据源中的历史表数据保存到内部归档表或 OSS。
type TableArchiveTask struct {
	baseCase    *coreBiz.BaseCase
	archiveRepo *data.BaseTableArchiveRepository
	recordRepo  *data.BaseTableArchiveRecordRepository
}

// NewTableArchiveTask 创建表归档任务。
func NewTableArchiveTask(baseCase *coreBiz.BaseCase, archiveRepo *data.BaseTableArchiveRepository, recordRepo *data.BaseTableArchiveRecordRepository) *TableArchiveTask {
	return &TableArchiveTask{baseCase: baseCase, archiveRepo: archiveRepo, recordRepo: recordRepo}
}

// Task 返回交由 base_job 调度的任务定义。
func (t *TableArchiveTask) Task() cron.Task {
	return cron.Task{Name: TableArchiveTaskName, Exec: t}
}

// Exec 执行所有启用的表归档配置。
func (t *TableArchiveTask) Exec(ctx context.Context, _ map[string]string) ([]string, error) {
	var err error
	err = t.recoverStaleArchiveRecords(ctx)
	if err != nil {
		return nil, i18n.WrapMessageError("system.backup.error.archive_task_failed", err)
	}
	query := t.archiveRepo.Query(ctx).BaseTableArchive
	var configs []*models.BaseTableArchive
	configs, err = t.archiveRepo.List(ctx, repository.Where(query.Status.Eq(_const.STATUS_STATUS_ENABLE)), repository.Order(query.ID.Asc()))
	if err != nil {
		return nil, i18n.WrapMessageError("system.backup.error.archive_task_failed", fmt.Errorf("查询表归档配置失败: %w", err))
	}
	if len(configs) == 0 {
		return []string{i18n.EncodeMessage("system.backup.result.archive_none_enabled", nil)}, nil
	}
	var archivedRows int64
	var deletedRows int64
	for _, config := range configs {
		var archived int64
		var deleted int64
		archived, deleted, err = t.archiveOne(ctx, config)
		if err != nil {
			return nil, i18n.WrapMessageError("system.backup.error.archive_task_failed", err)
		}
		if err = t.cleanupArchiveRetention(ctx, config); err != nil {
			return nil, i18n.WrapMessageError("system.backup.error.archive_task_failed", err)
		}
		archivedRows += archived
		deletedRows += deleted
	}
	return []string{i18n.EncodeMessage("system.backup.result.archive_completed", map[string]string{
		"Archived": strconv.FormatInt(archivedRows, 10), "Deleted": strconv.FormatInt(deletedRows, 10),
	})}, nil
}

// recoverStaleArchiveRecords 将进程异常遗留的超时 RUNNING 记录标记为失败。
func (t *TableArchiveTask) recoverStaleArchiveRecords(ctx context.Context) error {
	query := t.recordRepo.Query(ctx).BaseTableArchiveRecord
	cutoff := time.Now().Add(-archiveStaleAfter)
	records, err := t.recordRepo.List(ctx,
		repository.Where(query.Status.Eq(int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_RUNNING))),
		repository.Where(query.StartedAt.Lt(cutoff)),
	)
	if err != nil {
		return fmt.Errorf("查询超时表归档记录失败: %w", err)
	}
	for _, record := range records {
		record.Status = int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_FAILED)
		record.Error = i18n.EncodeMessage("system.backup.error.archive_task_reset", nil)
		record.FinishedAt = time.Now()
		if err = t.recordRepo.UpdateByID(ctx, record); err != nil {
			return fmt.Errorf("复位超时表归档记录失败: %w", err)
		}
	}
	return nil
}

// archiveOne 执行单条表归档配置并记录执行结果。
func (t *TableArchiveTask) archiveOne(ctx context.Context, config *models.BaseTableArchive) (int64, int64, error) {
	resource, err := archiveResource(config.TableName_)
	if err != nil {
		return 0, 0, err
	}
	var client *gorm.Client
	client, err = biz.GormClientBySourceName(t.baseCase, config.SourceName)
	if err != nil {
		return 0, 0, err
	}
	internal := config.ArchiveMode == int32(adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_INTERNAL_DATABASE)
	var databaseConfig *configv1.Data_Database
	if !internal && biz.MysqlFamilyDriver(client.Driver()) {
		databaseConfig, err = databaseConfigByName(t.baseCase, config.SourceName)
		if err != nil {
			return 0, 0, err
		}
	}
	cutoff := time.Now().AddDate(0, 0, -int(config.OnlineRetentionDays))
	record := &models.BaseTableArchiveRecord{
		ArchiveID: config.ID, SourceName: config.SourceName, TableName_: config.TableName_, ArchiveMode: config.ArchiveMode, CutoffAt: cutoff,
		Cursor: "", ObjectKey: "", SizeBytes: 0, Sha256: "",
		Status: int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_RUNNING), Error: "",
		StartedAt: time.Now(), FinishedAt: time.Now(),
	}
	if internal {
		record.ArchiveTableName = resource.archiveTableName
	}
	err = t.recordRepo.Create(ctx, record)
	if err != nil {
		return 0, 0, fmt.Errorf("创建表归档记录失败: %w", err)
	}
	var archivedRows int64
	var deletedRows int64
	if internal {
		resource.recordID = record.ID
		archivedRows, deletedRows, err = archiveIntoCurrentDatabase(ctx, client, resource, cutoff, config.BatchSize, config.DeleteAfterVerify != 0)
	} else if config.ArchiveMode == int32(adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_OSS) {
		archivedRows, deletedRows, record.ObjectKey, record.SizeBytes, record.Sha256, err = archiveIntoOSS(ctx, t.baseCase.OSS, client, databaseConfig, resource, config, cutoff, config.DeleteAfterVerify != 0)
	} else {
		err = fmt.Errorf("表 %s 的归档模式无效", config.TableName_)
	}
	record.FinishedAt = time.Now()
	// 内部归档按批提交。后续批次失败时，原编号必须仍能恢复已提交的数据，失败单独留痕。
	if err == nil || (internal && archivedRows > 0) {
		completed := *record
		completed.ScannedRows = archivedRows
		completed.ArchivedRows = archivedRows
		completed.DeletedRows = deletedRows
		completed.Status = int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_SUCCESS)
		if updateErr := t.recordRepo.UpdateByID(ctx, &completed); updateErr != nil {
			return archivedRows, deletedRows, errors.Join(err, fmt.Errorf("更新表归档记录失败: %w", updateErr))
		}
		if err == nil {
			return archivedRows, deletedRows, nil
		}
		record.ID = 0
	}
	record.Status = int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_FAILED)
	record.Error = i18n.EncodeMessage("system.backup.error.archive_task_failed", nil)
	var recordErr error
	if record.ID == 0 {
		recordErr = t.recordRepo.Create(ctx, record)
	} else {
		recordErr = t.recordRepo.UpdateByID(ctx, record)
	}
	err = fmt.Errorf("归档表 %s 失败: %w", config.TableName_, err)
	if recordErr != nil {
		return archivedRows, deletedRows, errors.Join(err, fmt.Errorf("保存失败归档记录失败: %w", recordErr))
	}
	return archivedRows, deletedRows, err
}

type archiveResourceDefinition struct {
	tableName        string
	timeColumn       string
	archiveTableName string
	recordID         int64
}

// archiveResource 解析可归档资源：校验表名白名单、按表名约定确定时间列（日志表用 occurred_at），并推导归档表名。
func archiveResource(tableName string) (archiveResourceDefinition, error) {
	if !archiveTableNamePattern.MatchString(tableName) || strings.HasPrefix(tableName, "base_table_") {
		return archiveResourceDefinition{}, fmt.Errorf("数据表名称不在可归档范围: %s", tableName)
	}
	timeColumn := "created_at"
	if strings.HasSuffix(tableName, "_log") {
		timeColumn = "occurred_at"
	}
	return archiveResourceDefinition{tableName: tableName, timeColumn: timeColumn, archiveTableName: biz.ArchiveHistoryPrefix + tableName}, nil
}

// archiveIntoCurrentDatabase 在同一事务内锁定、复制、核对并按配置删除每批在线记录。
//
//nolint:forbidigo // 动态归档表无生成模型，表名和列名来自受控定义，主键、批次和时间使用绑定参数。
func archiveIntoCurrentDatabase(ctx context.Context, client *gorm.Client, resource archiveResourceDefinition, cutoff time.Time, batchSize int32, deleteAfterVerify bool) (int64, int64, error) {
	if resource.recordID <= 0 || resource.archiveTableName != biz.ArchiveHistoryPrefix+resource.tableName || len(resource.archiveTableName) > 63 {
		return 0, 0, fmt.Errorf("内部归档表名或批次编号无效")
	}
	if batchSize <= 0 {
		batchSize = archiveBatchSize
	}
	driver := client.Driver()
	source := biz.QuoteSQLIdentifier(driver, resource.tableName)
	archive := biz.QuoteSQLIdentifier(driver, resource.archiveTableName)
	batch := biz.QuoteSQLIdentifier(driver, biz.ArchiveBatchColumn)
	database := gorm.SkipDataIsolation(client.DB.WithContext(ctx)).Session(&db.Session{})
	columns, err := biz.ArchiveSourceColumns(ctx, client, resource.tableName)
	if err != nil {
		return 0, 0, err
	}
	if err = database.Exec(biz.CreateArchiveTableSQL(driver, archive, source)).Error; err != nil {
		return 0, 0, fmt.Errorf("创建内部归档表失败: %w", err)
	}
	if !database.Migrator().HasColumn(resource.archiveTableName, biz.ArchiveBatchColumn) {
		if err = database.Exec("ALTER TABLE " + archive + " ADD COLUMN " + batch + " BIGINT NOT NULL DEFAULT 0").Error; err != nil {
			return 0, 0, fmt.Errorf("创建归档批次字段失败: %w", err)
		}
	}
	// 过期清理和全批次恢复均按批次查询，避免每次遍历整张历史表。
	indexName := "idx_" + resource.tableName + "_archive_record"
	if !database.Migrator().HasIndex(resource.archiveTableName, indexName) {
		if err = database.Exec("CREATE INDEX " + biz.QuoteSQLIdentifier(driver, indexName) + " ON " + archive + " (" + batch + ")").Error; err != nil {
			return 0, 0, fmt.Errorf("创建归档批次索引失败: %w", err)
		}
	}
	fields := strings.Join(columns, ", ")
	insert := "INSERT INTO " + archive + " (" + fields + ", " + batch + ") SELECT " + fields + ", ? FROM " + source + " WHERE id IN ?"
	if driver == biz.SqlDriverPostgres {
		insert += " ON CONFLICT (id) DO NOTHING"
	} else {
		insert += " ON DUPLICATE KEY UPDATE id = " + archive + ".id"
	}
	var archivedRows, deletedRows, lastID int64
	for {
		var ids []int64
		var copied int64
		err = database.Transaction(func(tx *db.DB) error {
			ids, err = readArchiveIDs(tx, driver, resource, cutoff, batchSize, lastID, deleteAfterVerify)
			if err != nil || len(ids) == 0 {
				return err
			}
			result := tx.Exec(insert, resource.recordID, ids)
			if result.Error != nil {
				return fmt.Errorf("复制内部归档数据失败: %w", result.Error)
			}
			copied = result.RowsAffected
			if !deleteAfterVerify {
				return nil
			}
			if err = verifyArchiveRows(tx, source, archive, columns, ids); err != nil {
				return err
			}
			// 曾经只复制而未删源的行，保留期从本次确认删源起重新计算。
			if err = tx.Exec("UPDATE "+archive+" SET "+batch+" = ? WHERE id IN ?", resource.recordID, ids).Error; err != nil {
				return fmt.Errorf("更新归档批次失败: %w", err)
			}
			result = tx.Exec("DELETE FROM "+source+" WHERE id IN ? AND "+biz.QuoteSQLIdentifier(driver, resource.timeColumn)+" < ?", ids, cutoff)
			if result.Error != nil {
				return fmt.Errorf("删除在线归档数据失败: %w", result.Error)
			}
			if result.RowsAffected != int64(len(ids)) {
				return fmt.Errorf("在线记录数量已变化，取消本批归档")
			}
			copied = result.RowsAffected
			return nil
		})
		if err != nil || len(ids) == 0 {
			return archivedRows, deletedRows, err
		}
		archivedRows += copied
		if deleteAfterVerify {
			deletedRows += copied
		}
		lastID = ids[len(ids)-1]
	}
}

// verifyArchiveRows 锁定归档副本并逐行逐字段核对，区分空值、空字符串和大小写差异。
func verifyArchiveRows(tx *db.DB, source, archive string, columns []string, ids []int64) error {
	projection := "s." + strings.Join(columns, ", s.") + ", a." + strings.Join(columns, ", a.")
	//nolint:forbidigo // 动态表按已验证的相同列顺序读取两份记录，主键参数绑定。
	rows, err := tx.Raw("SELECT "+projection+" FROM "+source+" s JOIN "+archive+" a ON a.id=s.id WHERE s.id IN ? FOR UPDATE", ids).Rows()
	if err != nil {
		return fmt.Errorf("查询归档副本失败: %w", err)
	}
	defer rows.Close()
	values := make([][]byte, 2*len(columns))
	targets := make([]any, len(values))
	for i := range values {
		targets[i] = &values[i]
	}
	count := 0
	for rows.Next() {
		if err = rows.Scan(targets...); err != nil {
			return fmt.Errorf("读取归档副本失败: %w", err)
		}
		for i := range columns {
			left, right := values[i], values[i+len(columns)]
			if (left == nil) != (right == nil) || !bytes.Equal(left, right) {
				return fmt.Errorf("内部归档数据与在线记录不一致，取消删除")
			}
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("遍历归档副本失败: %w", err)
	}
	if count != len(ids) {
		return fmt.Errorf("内部归档数据校验数量不一致")
	}
	return nil
}

// archiveIntoOSS 将过期数据导出并上传到 OSS，仅对受控归档删除语句豁免请求级隔离。
func archiveIntoOSS(ctx context.Context, storage oss.OSS, client *gorm.Client, databaseConfig *configv1.Data_Database, resource archiveResourceDefinition, config *models.BaseTableArchive, cutoff time.Time, deleteAfterVerify bool) (int64, int64, string, int64, string, error) {
	if storage == nil {
		return 0, 0, "", 0, "", fmt.Errorf("OSS 未配置")
	}
	var err error
	var ids []int64
	var count int64
	var where string
	driverName := client.Driver()
	quotedID := biz.QuoteSQLIdentifier(driverName, "id")
	quotedTime := biz.QuoteSQLIdentifier(driverName, resource.timeColumn)
	if deleteAfterVerify {
		batchSize := config.BatchSize
		if batchSize <= 0 {
			batchSize = archiveBatchSize
		}
		ids, err = listArchiveIDs(ctx, client, resource, cutoff, batchSize, 0)
		if err != nil {
			return 0, 0, "", 0, "", err
		}
		if len(ids) == 0 {
			return 0, 0, "", 0, "", nil
		}
		count = int64(len(ids))
		where = quotedID + " IN (" + archiveIDList(ids) + ")"
	} else {
		count, err = countArchiveRows(ctx, client, resource, cutoff)
		if err != nil || count == 0 {
			return count, 0, "", 0, "", err
		}
		where = quotedTime + " < '" + cutoff.UTC().Format("2006-01-02 15:04:05") + "'"
	}
	var temporary *os.File
	temporary, err = os.CreateTemp("", "kratos-table-archive-*.sql")
	if err != nil {
		return 0, 0, "", 0, "", fmt.Errorf("创建表归档临时文件失败: %w", err)
	}
	temporaryPath := temporary.Name()
	if err = temporary.Close(); err != nil {
		return 0, 0, "", 0, "", fmt.Errorf("关闭表归档临时文件失败: %w", err)
	}
	defer os.Remove(temporaryPath)
	if biz.MysqlFamilyDriver(driverName) {
		err = dumpMysqlArchiveFile(ctx, databaseConfig, resource.tableName, where, temporaryPath)
	} else {
		err = dumpPostgresArchiveFile(ctx, client, resource.tableName, where, temporaryPath)
	}
	if err != nil {
		return 0, 0, "", 0, "", err
	}
	var fileSize int64
	var digest string
	fileSize, digest, _, err = fileDigest(temporaryPath, "")
	if err != nil {
		return 0, 0, "", 0, "", fmt.Errorf("计算表归档校验值失败: %w", err)
	}
	prefix := strings.Trim(config.OSSPrefix, "/")
	objectDirectory := buildObjectPath(prefix, config.SourceName, resource.tableName)
	objectName := id.NewGUIDv7NoHyphen() + ".sql"
	objectKey := buildObjectPath(objectDirectory, objectName)
	err = uploadVerifiedObject(storage, objectName, objectDirectory, temporaryPath, fileSize, digest)
	if err != nil {
		return 0, 0, objectKey, fileSize, digest, fmt.Errorf("上传表归档对象失败: %w", err)
	}
	var deletedRows int64
	if deleteAfterVerify {
		//nolint:forbidigo // 表名和字段名来自受控归档资源定义，主键来自同一数据源的查询结果。
		deleteResult := gorm.SkipDataIsolation(client.DB.WithContext(ctx)).Exec("DELETE FROM "+biz.QuoteSQLIdentifier(driverName, resource.tableName)+" WHERE "+quotedID+" IN ? AND "+quotedTime+" < ?", ids, cutoff)
		if deleteResult.Error != nil {
			return count, 0, objectKey, fileSize, digest, fmt.Errorf("删除在线归档数据失败: %w", deleteResult.Error)
		}
		deletedRows = deleteResult.RowsAffected
	}
	return count, deletedRows, objectKey, fileSize, digest, nil
}

// dumpMysqlArchiveFile 使用 mysqldump 命令或 Go 导出器生成单表数据归档 SQL 文件。
func dumpMysqlArchiveFile(ctx context.Context, databaseConfig *configv1.Data_Database, tableName, where, output string) error {
	dsn, err := mysql.ParseDSN(databaseConfig.GetSource())
	if err != nil {
		return fmt.Errorf("解析数据源失败: %w", err)
	}
	var sqlDB *sql.DB
	useCommand := backup.CommandAvailable(backup.MysqldumpCommand)
	if !useCommand {
		sqlDB, err = sql.Open("mysql", dsn.FormatDSN())
		if err != nil {
			return fmt.Errorf("创建 Go 导出连接失败: %w", err)
		}
		defer sqlDB.Close()
		if err = sqlDB.PingContext(ctx); err != nil {
			return fmt.Errorf("连接 Go 导出数据库失败: %w", err)
		}
	}
	args := []string{"--single-transaction", "--no-create-info", "--skip-triggers"}
	if dsn.Net == "unix" && dsn.Addr != "" {
		args = append(args, "--socket="+dsn.Addr)
	} else {
		host := dsn.Addr
		port := "3306"
		parsedHost, parsedPort, splitErr := net.SplitHostPort(dsn.Addr)
		if splitErr == nil {
			host = parsedHost
			port = parsedPort
		}
		args = append(args, "--host="+host, "--port="+port)
	}
	if dsn.User != "" {
		args = append(args, "--user="+dsn.User)
	}
	args = append(args, dsn.DBName, tableName, "--where="+where, "--result-file="+output)
	if useCommand {
		var passwordFile string
		passwordFile, err = backup.WriteMySQLDefaultsFile(dsn.Passwd)
		if err != nil {
			return err
		}
		defer os.Remove(passwordFile)
		args = append([]string{"--defaults-extra-file=" + passwordFile}, args...)
		command := exec.CommandContext(ctx, backup.MysqldumpCommand, args...)
		if err = command.Run(); err != nil {
			return fmt.Errorf("导出表归档数据失败: %w", err)
		}
		return nil
	}
	var file *os.File
	file, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建 Go 表归档文件失败: %w", err)
	}
	dumpErr := backup.DumpMySQL(ctx, sqlDB, backup.MySQLDumpOptions{
		Database:    dsn.DBName,
		Table:       tableName,
		Where:       where,
		IncludeData: true,
	}, file)
	if dumpErr == nil {
		dumpErr = file.Sync()
	}
	closeErr := file.Close()
	if dumpErr != nil {
		return fmt.Errorf("Go 导出表归档数据失败: %w", dumpErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭 Go 表归档文件失败: %w", closeErr)
	}
	return nil
}

// dumpPostgresArchiveFile 归档需要逐行筛选，pg_dump 不支持该条件，统一使用 Go 导出器。
func dumpPostgresArchiveFile(ctx context.Context, client *gorm.Client, tableName, where, output string) error {
	var sqlDB *sql.DB
	var err error
	sqlDB, err = client.DB.DB()
	if err != nil {
		return fmt.Errorf("获取数据源 SQL 连接失败: %w", err)
	}
	var file *os.File
	file, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建 Go 表归档文件失败: %w", err)
	}
	dumpErr := backup.DumpPostgres(ctx, sqlDB, backup.PostgresDumpOptions{
		Table:       tableName,
		Where:       where,
		IncludeData: true,
	}, file)
	if dumpErr == nil {
		dumpErr = file.Sync()
	}
	closeErr := file.Close()
	if dumpErr != nil {
		return fmt.Errorf("Go 导出表归档数据失败: %w", dumpErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭 Go 表归档文件失败: %w", closeErr)
	}
	return nil
}

// countArchiveRows 在受控归档查询中豁免请求级隔离，统计指定截止时间前的待归档行数。
func countArchiveRows(ctx context.Context, client *gorm.Client, resource archiveResourceDefinition, cutoff time.Time) (int64, error) {
	var count int64
	//nolint:forbidigo // 表名和字段名来自受控归档资源定义，时间值通过参数绑定。
	row := gorm.SkipDataIsolation(client.DB.WithContext(ctx)).Raw("SELECT COUNT(*) FROM "+biz.QuoteSQLIdentifier(client.Driver(), resource.tableName)+" WHERE "+biz.QuoteSQLIdentifier(client.Driver(), resource.timeColumn)+" < ?", cutoff).Row()
	if err := row.Scan(&count); err != nil {
		return 0, fmt.Errorf("统计表归档数据失败: %w", err)
	}
	return count, nil
}

// listArchiveIDs 在受控归档查询中豁免请求级隔离，按游标读取本次归档候选记录主键。
func listArchiveIDs(ctx context.Context, client *gorm.Client, resource archiveResourceDefinition, cutoff time.Time, batchSize int32, afterID int64) ([]int64, error) {
	return readArchiveIDs(gorm.SkipDataIsolation(client.DB.WithContext(ctx)), client.Driver(), resource, cutoff, batchSize, afterID, false)
}

// readArchiveIDs 在调用方的数据源会话内读取候选主键，删源前持有行锁直到本批事务提交。
func readArchiveIDs(database *db.DB, driver string, resource archiveResourceDefinition, cutoff time.Time, batchSize int32, afterID int64, lock bool) ([]int64, error) {
	quotedID := biz.QuoteSQLIdentifier(driver, "id")
	quotedTime := biz.QuoteSQLIdentifier(driver, resource.timeColumn)
	query := "SELECT " + quotedID + " FROM " + biz.QuoteSQLIdentifier(driver, resource.tableName) + " WHERE " + quotedTime + " < ?"
	args := []any{cutoff}
	if afterID > 0 {
		query += " AND " + quotedID + " > ?"
		args = append(args, afterID)
	}
	query += " ORDER BY " + quotedID + " ASC LIMIT ?"
	args = append(args, batchSize)
	if lock {
		query += " FOR UPDATE"
	}
	//nolint:forbidigo // 表名和字段名来自受控归档资源定义，时间值和批量大小通过参数绑定。
	rows, err := database.Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("查询待归档记录主键失败: %w", err)
	}
	defer rows.Close()
	ids := make([]int64, 0, batchSize)
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("读取待归档记录主键失败: %w", err)
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历待归档记录主键失败: %w", err)
	}
	return ids, nil
}

// archiveIDList 将已查询的主键集合编码为安全的 SQL 数字列表。
func archiveIDList(ids []int64) string {
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, strconv.FormatInt(id, 10))
	}
	return strings.Join(values, ",")
}

// cleanupArchiveRetention 清理过期归档，仅对受控归档表删除语句豁免请求级隔离。
func (t *TableArchiveTask) cleanupArchiveRetention(ctx context.Context, config *models.BaseTableArchive) error {
	if config.ArchiveRetentionDays <= 0 {
		return nil
	}
	query := t.recordRepo.Query(ctx).BaseTableArchiveRecord
	cutoff := time.Now().AddDate(0, 0, -int(config.ArchiveRetentionDays))
	records, err := t.recordRepo.List(ctx,
		repository.Where(query.ArchiveID.Eq(config.ID)),
		repository.Where(query.Status.Eq(int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_SUCCESS))),
		repository.Where(query.FinishedAt.Lt(cutoff)),
		repository.Order(query.ID.Asc()),
	)
	if err != nil {
		return fmt.Errorf("查询过期归档记录失败: %w", err)
	}
	for _, record := range records {
		if record.ObjectKey != "" {
			if t.baseCase.OSS == nil {
				return fmt.Errorf("清理归档对象失败: OSS 未配置")
			}
			if err = t.baseCase.OSS.DeleteFile(record.ObjectKey); err != nil {
				return fmt.Errorf("删除过期归档对象失败: %w", err)
			}
		}
		if record.ArchiveMode == int32(adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_INTERNAL_DATABASE) {
			var resource archiveResourceDefinition
			resource, err = archiveResource(record.TableName_)
			if err != nil {
				return err
			}
			// 旧共享表没有批次归属，不按业务发生时间猜测删除范围，保留原记录供恢复。
			if record.ArchiveTableName != resource.archiveTableName || record.ID <= 0 {
				continue
			}
			var client *gorm.Client
			client, err = biz.GormClientBySourceName(t.baseCase, record.SourceName)
			if err != nil {
				return fmt.Errorf("清理内部归档表失败: %w", err)
			}
			archive := biz.QuoteSQLIdentifier(client.Driver(), record.ArchiveTableName)
			batch := biz.QuoteSQLIdentifier(client.Driver(), biz.ArchiveBatchColumn)
			//nolint:forbidigo // 动态表名必须与受控资源定义完全一致，仅清理绑定的过期批次。
			if err = gorm.SkipDataIsolation(client.DB.WithContext(ctx)).Exec("DELETE FROM "+archive+" WHERE "+batch+" = ?", record.ID).Error; err != nil {
				return fmt.Errorf("删除内部归档数据失败: %w", err)
			}
		}
		record.Status = int32(adminv1.BaseTableArchiveRecordStatus_BASE_TABLE_ARCHIVE_RECORD_STATUS_DELETED)
		if err = t.recordRepo.UpdateByID(ctx, record); err != nil {
			return fmt.Errorf("更新过期归档记录失败: %w", err)
		}
	}
	return nil
}

// deleteExpiredRows 按批次删除超过保留期的日志编号，并返回删除数量。
func deleteExpiredRows(ctx context.Context, fetch func(context.Context) ([]int64, error), remove func(context.Context, []int64) error, label string) (int, error) {
	deleted := 0
	for {
		ids, err := fetch(ctx)
		if err != nil {
			return deleted, fmt.Errorf("%s查询失败: %w", label, err)
		}
		if len(ids) == 0 {
			return deleted, nil
		}
		if err = remove(ctx, ids); err != nil {
			return deleted, fmt.Errorf("%s失败: %w", label, err)
		}
		deleted += len(ids)
	}
}
