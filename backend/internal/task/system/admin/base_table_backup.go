package admin

import (
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/backup"
	adminBiz "github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/internal/i18n"
	"github.com/liujitcn/kratos-core/biz"
	_const "github.com/liujitcn/kratos-core/const"
	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/oss"
	"github.com/liujitcn/kratos-kit/oss/local"
	"github.com/liujitcn/kratos-kit/transport/cron"
)

const (
	// TableBackupTaskName 是数据库表备份任务的稳定调用目标。
	TableBackupTaskName = "system.admin.BaseTableBackup"
	backupFilePrefix    = "kratos-admin"
	backupStaleAfter    = 24 * time.Hour
)

// pendingBackupVerificationAt 表示备份尚未完成对象校验时的数据库占位时间。
var pendingBackupVerificationAt = time.Unix(0, 0).UTC()

var _ cron.TaskExec = (*TableBackupTask)(nil)

// TableBackupTask 按备份配置对命名数据源执行加密全量备份并上传 OSS。
type TableBackupTask struct {
	baseCase   *biz.BaseCase
	backupRepo *data.BaseTableBackupRepository
	recordRepo *data.BaseTableBackupRecordRepository
}

// NewTableBackupTask 创建数据库表备份任务。
func NewTableBackupTask(baseCase *biz.BaseCase, backupRepo *data.BaseTableBackupRepository, recordRepo *data.BaseTableBackupRecordRepository) *TableBackupTask {
	return &TableBackupTask{baseCase: baseCase, backupRepo: backupRepo, recordRepo: recordRepo}
}

// Task 返回交由 base_job 调度的任务定义。
func (t *TableBackupTask) Task() cron.Task {
	return cron.Task{Name: TableBackupTaskName, Exec: t}
}

// Exec 执行所有启用的数据库备份配置。
func (t *TableBackupTask) Exec(ctx context.Context, _ map[string]string) ([]string, error) {
	var err error
	err = t.recoverStaleBackupRecords(ctx)
	if err != nil {
		return nil, i18n.WrapMessageError("system.backup.error.backup_task_failed", err)
	}
	query := t.backupRepo.Query(ctx).BaseTableBackup
	var configs []*models.BaseTableBackup
	configs, err = t.backupRepo.List(ctx, repository.Where(query.Status.Eq(_const.STATUS_STATUS_ENABLE)), repository.Order(query.ID.Asc()))
	if err != nil {
		return nil, i18n.WrapMessageError("system.backup.error.backup_task_failed", fmt.Errorf("查询数据库备份配置失败: %w", err))
	}
	if len(configs) == 0 {
		return []string{i18n.EncodeMessage("system.backup.result.backup_none_enabled", nil)}, nil
	}
	completed := 0
	for _, config := range configs {
		if err = t.backupOne(ctx, config); err != nil {
			return nil, i18n.WrapMessageError("system.backup.error.backup_task_failed", err)
		}
		completed++
	}
	return []string{i18n.EncodeMessage("system.backup.result.backup_completed", map[string]string{"Count": strconv.Itoa(completed)})}, nil
}

// recoverStaleBackupRecords 将进程异常遗留的超时 RUNNING 记录标记为失败。
func (t *TableBackupTask) recoverStaleBackupRecords(ctx context.Context) error {
	query := t.recordRepo.Query(ctx).BaseTableBackupRecord
	cutoff := time.Now().Add(-backupStaleAfter)
	records, err := t.recordRepo.List(ctx,
		repository.Where(query.Status.Eq(int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_RUNNING))),
		repository.Where(query.StartedAt.Lt(cutoff)),
	)
	if err != nil {
		return fmt.Errorf("查询超时数据库备份记录失败: %w", err)
	}
	for _, record := range records {
		record.Status = int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_FAILED)
		record.Error = i18n.EncodeMessage("system.backup.error.backup_task_reset", nil)
		record.FinishedAt = time.Now()
		if err = t.recordRepo.UpdateByID(ctx, record); err != nil {
			return fmt.Errorf("复位超时数据库备份记录失败: %w", err)
		}
	}
	return nil
}

// backupOne 执行单条数据库备份配置并记录 OSS 对象元数据。
func (t *TableBackupTask) backupOne(ctx context.Context, config *models.BaseTableBackup) error {
	if config.BackupType != int32(adminv1.BaseTableBackupType_BASE_TABLE_BACKUP_TYPE_FULL) {
		return fmt.Errorf("数据源 %s 暂不支持增量备份", config.SourceName)
	}
	var databaseConfig *configv1.Data_Database
	var err error
	databaseConfig, err = databaseConfigByName(t.baseCase, config.SourceName)
	if err != nil {
		return err
	}
	client := t.baseCase.GormClients[config.SourceName]
	if client == nil && config.SourceName == gorm.DefaultClientName {
		client = t.baseCase.GormClients[gorm.DefaultClientName]
	}
	if client == nil || client.DB == nil {
		return fmt.Errorf("数据源 %s 未初始化", config.SourceName)
	}
	// 备份导出按数据源驱动分通道：MySQL 系走 mysqldump，PostgreSQL 走 pg_dump。
	driverName := client.Driver()
	var databaseName string
	var dsn *mysql.Config
	var pgDSN backup.PostgresDSN
	if adminBiz.MysqlFamilyDriver(driverName) {
		dsn, err = mysql.ParseDSN(databaseConfig.GetSource())
		if err != nil {
			return fmt.Errorf("解析数据源 %s 失败: %w", config.SourceName, err)
		}
		databaseName = dsn.DBName
	} else if driverName == adminBiz.SqlDriverPostgres {
		pgDSN, err = backup.ParsePostgresDSN(databaseConfig.GetSource())
		if err != nil {
			return fmt.Errorf("解析数据源 %s 失败: %w", config.SourceName, err)
		}
		databaseName = pgDSN.Database
	} else {
		return fmt.Errorf("数据源 %s 的驱动 %s 暂不支持数据库备份导出", config.SourceName, driverName)
	}
	var sqlDB *sql.DB
	sqlDB, err = client.DB.DB()
	if err != nil {
		return fmt.Errorf("获取数据源 %s 的 SQL 连接失败: %w", config.SourceName, err)
	}
	var runtime backup.Config
	runtime, err = backup.FromRuntime()
	if err != nil {
		return err
	}
	if strings.TrimSpace(runtime.IntegrityKey) == "" || strings.TrimSpace(runtime.EncryptionKey) == "" {
		return fmt.Errorf("数据库备份完整性密钥和加密密钥必须配置")
	}
	now := time.Now()
	record := &models.BaseTableBackupRecord{
		BackupID: config.ID, SourceName: config.SourceName, DatabaseName: databaseName, BackupType: config.BackupType,
		ObjectKey: "", SizeBytes: 0, Sha256: "", Hmac: "",
		Status: int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_RUNNING), Error: "",
		StartedAt: now, FinishedAt: now, VerifiedAt: pendingBackupVerificationAt,
	}
	err = t.recordRepo.Create(ctx, record)
	if err != nil {
		return fmt.Errorf("创建数据库备份记录失败: %w", err)
	}
	temporaryDirectory, err := os.MkdirTemp("", "kratos-table-backup-")
	if err != nil {
		return t.failBackupRecord(ctx, record, fmt.Errorf("创建备份临时目录失败: %w", err))
	}
	defer os.RemoveAll(temporaryDirectory)
	sqlPath := path.Join(temporaryDirectory, backupFilePrefix+".sql")
	compressedPath := sqlPath + ".gz"
	encryptedPath := compressedPath + ".enc"
	err = dumpDatabase(ctx, driverName, sqlDB, dsn, databaseConfig, sqlPath)
	if err == nil {
		err = gzipFile(sqlPath, compressedPath)
	}
	if err == nil {
		err = encryptBackup(ctx, runtime.EncryptionKey, compressedPath, encryptedPath)
	}
	if err != nil {
		return t.failBackupRecord(ctx, record, err)
	}
	var sizeBytes int64
	var digest string
	var hmacValue string
	sizeBytes, digest, hmacValue, err = fileDigest(encryptedPath, runtime.IntegrityKey)
	if err != nil {
		return t.failBackupRecord(ctx, record, fmt.Errorf("计算加密备份校验值失败: %w", err))
	}
	prefix := strings.Trim(config.OSSPrefix, "/")
	objectDirectory := buildObjectPath(prefix, config.SourceName, databaseName)
	objectName := id.NewGUIDv7NoHyphen() + ".sql.gz.enc"
	objectKey := buildObjectPath(objectDirectory, objectName)
	if t.baseCase.OSS == nil {
		return t.failBackupRecord(ctx, record, fmt.Errorf("OSS 未配置"))
	}
	err = uploadVerifiedObject(t.baseCase.OSS, objectName, objectDirectory, encryptedPath, sizeBytes, digest)
	if err != nil {
		return t.failBackupRecord(ctx, record, fmt.Errorf("上传数据库备份失败: %w", err))
	}
	record.ObjectKey = objectKey
	record.SizeBytes = sizeBytes
	record.Sha256 = digest
	record.Hmac = hmacValue
	record.Status = int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_SUCCESS)
	record.FinishedAt = time.Now()
	record.VerifiedAt = record.FinishedAt
	if err = t.recordRepo.UpdateByID(ctx, record); err != nil {
		cleanupErr := t.baseCase.OSS.DeleteFile(objectKey)
		if cleanupErr != nil {
			return errors.Join(fmt.Errorf("更新数据库备份记录失败: %w", err), fmt.Errorf("清理未登记数据库备份对象失败: %w", cleanupErr))
		}
		return fmt.Errorf("更新数据库备份记录失败: %w", err)
	}
	return t.rotateBackupRecords(ctx, config)
}

// failBackupRecord 把备份记录标记为失败并落库；保留原备份错误并附加记录更新失败信息。
func (t *TableBackupTask) failBackupRecord(ctx context.Context, record *models.BaseTableBackupRecord, backupErr error) error {
	record.Status = int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_FAILED)
	record.Error = i18n.EncodeMessage("system.backup.error.backup_task_failed", nil)
	record.FinishedAt = time.Now()
	if err := t.recordRepo.UpdateByID(ctx, record); err != nil {
		return fmt.Errorf("%w；更新失败备份记录失败: %v", backupErr, err)
	}
	return backupErr
}

// rotateBackupRecords 按保留数量标记并删除过期的成功备份记录。
func (t *TableBackupTask) rotateBackupRecords(ctx context.Context, config *models.BaseTableBackup) error {
	query := t.recordRepo.Query(ctx).BaseTableBackupRecord
	records, err := t.recordRepo.List(ctx,
		repository.Where(query.BackupID.Eq(config.ID)),
		repository.Where(query.Status.Eq(int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_SUCCESS))),
		repository.Order(query.ID.Desc()),
	)
	if err != nil {
		return fmt.Errorf("查询历史备份记录失败: %w", err)
	}
	retention := max(int(config.RetentionCount), 1)
	if retention >= len(records) {
		return nil
	}
	for _, record := range records[retention:] {
		record.Status = int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_DELETED)
		if err = t.recordRepo.UpdateByID(ctx, record); err != nil {
			return fmt.Errorf("更新过期备份记录失败: %w", err)
		}
		if record.ObjectKey == "" || t.baseCase.OSS == nil {
			continue
		}
		if err = t.baseCase.OSS.DeleteFile(record.ObjectKey); err != nil {
			record.Status = int32(adminv1.BaseTableBackupRecordStatus_BASE_TABLE_BACKUP_RECORD_STATUS_SUCCESS)
			rollbackErr := t.recordRepo.UpdateByID(ctx, record)
			if rollbackErr != nil {
				return errors.Join(fmt.Errorf("删除过期 OSS 备份失败: %w", err), fmt.Errorf("恢复备份记录状态失败: %w", rollbackErr))
			}
			return fmt.Errorf("删除过期 OSS 备份失败: %w", err)
		}
	}
	return nil
}

// databaseConfigByName 按数据源名称解析数据库配置；默认数据源走 database 节点，其余查 databases 映射。
func databaseConfigByName(baseCase *biz.BaseCase, sourceName string) (*configv1.Data_Database, error) {
	dataConfig := baseCase.GetConfig().GetData()
	if dataConfig == nil {
		return nil, fmt.Errorf("数据源配置为空")
	}
	if sourceName == gorm.DefaultClientName && dataConfig.GetDatabase() != nil {
		return dataConfig.GetDatabase(), nil
	}
	databaseConfig := dataConfig.GetDatabases()[sourceName]
	if databaseConfig == nil {
		return nil, fmt.Errorf("数据源 %s 未配置", sourceName)
	}
	return databaseConfig, nil
}

// uploadVerifiedObject 用恢复时的对象路径回读比对上传前的摘要，失败时不允许轮转或删除在线记录。
func uploadVerifiedObject(storage oss.OSS, name, directory, filePath string, size int64, digest string) error {
	key := buildObjectPath(directory, name)
	_, err := storage.Upload(name, directory, filePath)
	if err == nil {
		var actualSize int64
		var actualDigest string
		if disk, ok := storage.(*local.Local); ok {
			actualSize, actualDigest, _, err = fileDigest(filepath.Join(disk.RootDirectory, key), "")
		} else {
			// 当前通用 OSS 只提供整对象回读，不再为校验额外复制内容。
			var content []byte
			content, err = storage.GetFileByte(key)
			if err == nil {
				actualSize = int64(len(content))
				sum := sha256.Sum256(content)
				actualDigest = hex.EncodeToString(sum[:])
			}
		}
		if err == nil && (actualSize != size || actualDigest != digest) {
			err = fmt.Errorf("回读对象大小或 SHA-256 校验失败")
		}
	}
	if err != nil {
		if cleanupErr := storage.DeleteFile(key); cleanupErr != nil {
			return errors.Join(err, fmt.Errorf("清理未通过校验的对象失败: %w", cleanupErr))
		}
	}
	return err
}

// buildObjectPath 按对象存储目录和文件名拼接规范化对象路径。
func buildObjectPath(prefix string, segments ...string) string {
	parts := make([]string, 0, len(segments)+1)
	if prefix = strings.Trim(prefix, "/"); prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, segments...)
	return path.Join(parts...)
}

// dumpDatabase 将数据库完整导出为 SQL 文件，按数据源驱动选择导出通道。
func dumpDatabase(ctx context.Context, driverName string, sqlDB *sql.DB, dsn *mysql.Config, databaseConfig *configv1.Data_Database, output string) error {
	if driverName == adminBiz.SqlDriverPostgres {
		return dumpPostgresDatabase(ctx, sqlDB, databaseConfig, output)
	}
	if !backup.CommandAvailable(backup.MysqldumpCommand) {
		return dumpDatabaseByGo(ctx, sqlDB, dsn, output)
	}
	var err error
	var passwordFile string
	passwordFile, err = backup.WriteMySQLDefaultsFile(dsn.Passwd)
	if err != nil {
		return err
	}
	defer os.Remove(passwordFile)
	args := []string{"--defaults-extra-file=" + passwordFile, "--single-transaction", "--routines", "--events"}
	if dsn.Net == "unix" && dsn.Addr != "" {
		args = append(args, "--socket="+dsn.Addr)
	} else if dsn.Addr != "" {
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
	// 不使用 --databases，避免导出文件写入源数据库的 CREATE DATABASE/USE 语句，
	// 使恢复流程可以将内容导入调用方明确指定的目标数据库。
	args = append(args, dsn.DBName, "--result-file="+output)
	command := exec.CommandContext(ctx, backup.MysqldumpCommand, args...)
	if err = command.Run(); err != nil {
		return fmt.Errorf("执行 mysqldump 失败: %w", err)
	}
	return nil
}

// dumpDatabaseByGo 使用 Go 生成完整数据库 SQL 导出文件。
func dumpDatabaseByGo(ctx context.Context, sqlDB *sql.DB, dsn *mysql.Config, output string) error {
	file, err := os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建 Go 数据库备份文件失败: %w", err)
	}
	if err = backup.DumpMySQL(ctx, sqlDB, backup.MySQLDumpOptions{
		Database:        dsn.DBName,
		IncludeSchema:   true,
		IncludeData:     true,
		IncludeRoutines: true,
		IncludeEvents:   true,
		IncludeTriggers: true,
	}, file); err != nil {
		_ = file.Close()
		return fmt.Errorf("Go 导出数据库失败: %w", err)
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("同步 Go 数据库备份文件失败: %w", err)
	}
	if err = file.Close(); err != nil {
		return fmt.Errorf("关闭 Go 数据库备份文件失败: %w", err)
	}
	return nil
}

// gzipFile 将备份文件压缩到目标路径并确保文件落盘。
func gzipFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("打开待压缩备份失败: %w", err)
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建压缩备份失败: %w", err)
	}
	compressor := gzip.NewWriter(output)
	if _, err = io.Copy(compressor, input); err != nil {
		_ = compressor.Close()
		_ = output.Close()
		return fmt.Errorf("压缩备份失败: %w", err)
	}
	if err = compressor.Close(); err != nil {
		_ = output.Close()
		return fmt.Errorf("完成备份压缩失败: %w", err)
	}
	if err = output.Sync(); err != nil {
		_ = output.Close()
		return fmt.Errorf("同步压缩备份失败: %w", err)
	}
	if err = output.Close(); err != nil {
		return fmt.Errorf("关闭压缩备份失败: %w", err)
	}
	return nil
}

// encryptBackup 使用 OpenSSL AES-256-CBC 加密备份文件。
func encryptBackup(ctx context.Context, encryptionKey, source, target string) error {
	return backup.EncryptFile(ctx, encryptionKey, source, target)
}

// rotateBackups 按文件名顺序删除超过保留数量的旧备份。
func rotateBackups(directory string, retention int) error {
	if retention < 1 {
		return fmt.Errorf("备份保留数量必须大于零")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("读取备份目录失败: %w", err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), backupFilePrefix+"-") {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".sql") || strings.HasSuffix(entry.Name(), ".sql.gz") || strings.HasSuffix(entry.Name(), ".sql.enc") || strings.HasSuffix(entry.Name(), ".sql.gz.enc") {
			paths = append(paths, filepath.Join(directory, entry.Name()))
		}
	}
	slices.Sort(paths)
	for len(paths) > retention {
		if err = os.Remove(paths[0]); err != nil {
			return fmt.Errorf("删除过期备份失败: %w", err)
		}
		paths = paths[1:]
	}
	return nil
}

// writeBackupChecksum 为备份文件生成 sha256 与 HMAC 完整性校验文件（.sha256/.hmac），密钥取备份配置。
func writeBackupChecksum(path, integrityKey string) error {
	input, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打开备份文件失败: %w", err)
	}
	defer input.Close()
	digest := sha256.New()
	if _, err = io.Copy(digest, input); err != nil {
		return fmt.Errorf("计算备份校验值失败: %w", err)
	}
	if err = writeSyncedFile(path+".sha256", []byte(hex.EncodeToString(digest.Sum(nil))+"  "+filepath.Base(path)+"\n"), 0o600); err != nil {
		return err
	}
	if strings.TrimSpace(integrityKey) == "" {
		return fmt.Errorf("备份完整性密钥为空")
	}
	input, err = os.Open(path)
	if err != nil {
		return fmt.Errorf("打开备份文件失败: %w", err)
	}
	defer input.Close()
	macValue := hmac.New(sha256.New, []byte(integrityKey))
	if _, err = io.Copy(macValue, input); err != nil {
		return fmt.Errorf("计算备份 HMAC 失败: %w", err)
	}
	if err = writeSyncedFile(path+".hmac", []byte(hex.EncodeToString(macValue.Sum(nil))+"  "+filepath.Base(path)+"\n"), 0o600); err != nil {
		return fmt.Errorf("写入备份 HMAC 文件失败: %w", err)
	}
	return nil
}

// writeSyncedFile 写入文件并强制刷盘，确保备份元数据在掉电场景下不丢失。
func writeSyncedFile(path string, content []byte, perm os.FileMode) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err = file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// fileDigest 流式计算文件大小、SHA-256 和可选 HMAC，避免把备份文件整体载入内存。
func fileDigest(filePath, hmacKey string) (int64, string, string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return 0, "", "", fmt.Errorf("打开待校验文件失败: %w", err)
	}
	defer file.Close()
	digest := sha256.New()
	writer := io.Writer(digest)
	var mac hash.Hash
	if hmacKey != "" {
		mac = hmac.New(sha256.New, []byte(hmacKey))
		writer = io.MultiWriter(digest, mac)
	}
	size, err := io.Copy(writer, file)
	if err != nil {
		return 0, "", "", fmt.Errorf("读取待校验文件失败: %w", err)
	}
	hmacValue := ""
	if mac != nil {
		hmacValue = hex.EncodeToString(mac.Sum(nil))
	}
	return size, hex.EncodeToString(digest.Sum(nil)), hmacValue, nil
}

// dumpPostgresDatabase 将 PostgreSQL 数据库完整导出为 SQL 文件；pg_dump 可用时走命令通道，否则使用 Go 导出器。
func dumpPostgresDatabase(ctx context.Context, sqlDB *sql.DB, databaseConfig *configv1.Data_Database, output string) error {
	if backup.CommandAvailable(backup.PgdumpCommand) {
		pgDSN, err := backup.ParsePostgresDSN(databaseConfig.GetSource())
		if err != nil {
			return err
		}
		args := []string{"--inserts", "--no-owner", "--no-privileges", "--schema=public"}
		if pgDSN.Host != "" {
			args = append(args, "--host="+pgDSN.Host)
		}
		if pgDSN.Port != "" {
			args = append(args, "--port="+pgDSN.Port)
		}
		if pgDSN.User != "" {
			args = append(args, "--username="+pgDSN.User)
		}
		if pgDSN.Database != "" {
			args = append(args, pgDSN.Database)
		}
		command := exec.CommandContext(ctx, backup.PgdumpCommand, args...)
		command.Env = append(os.Environ(), "PGPASSWORD="+pgDSN.Password)
		var outputFile *os.File
		outputFile, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("创建 PostgreSQL 备份文件失败: %w", err)
		}
		command.Stdout = outputFile
		if err = command.Run(); err != nil {
			_ = outputFile.Close()
			return fmt.Errorf("执行 pg_dump 失败: %w", err)
		}
		if err = outputFile.Close(); err != nil {
			return fmt.Errorf("关闭 PostgreSQL 备份文件失败: %w", err)
		}
		return nil
	}
	var file *os.File
	var err error
	file, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建 Go 数据库备份文件失败: %w", err)
	}
	dumpErr := backup.DumpPostgres(ctx, sqlDB, backup.PostgresDumpOptions{
		Schema:        "public",
		IncludeSchema: true,
		IncludeData:   true,
	}, file)
	if dumpErr == nil {
		dumpErr = file.Sync()
	}
	closeErr := file.Close()
	if dumpErr != nil {
		return fmt.Errorf("Go 导出数据库失败: %w", dumpErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭 Go 数据库备份文件失败: %w", closeErr)
	}
	return nil
}
