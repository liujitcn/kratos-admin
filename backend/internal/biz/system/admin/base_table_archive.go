package biz

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	_string "github.com/liujitcn/go-utils/string"
	"github.com/liujitcn/gorm-kit/repository"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/dbmeta"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	_const "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

var tableNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// BaseTableArchiveCase 管理表归档配置。
type BaseTableArchiveCase struct {
	*biz.BaseCase
	*data.BaseTableArchiveRepository
}

// NewBaseTableArchiveCase 创建表归档配置业务实例。
func NewBaseTableArchiveCase(baseCase *biz.BaseCase, repo *data.BaseTableArchiveRepository) *BaseTableArchiveCase {
	return &BaseTableArchiveCase{BaseCase: baseCase, BaseTableArchiveRepository: repo}
}

// PageBaseTableArchive 分页查询表归档配置。
func (c *BaseTableArchiveCase) PageBaseTableArchive(ctx context.Context, req *adminv1.PageBaseTableArchiveRequest) (*adminv1.PageBaseTableArchiveResponse, error) {
	query := c.Query(ctx).BaseTableArchive
	opts := []repository.QueryOption{repository.Order(query.CreatedAt.Desc()), repository.Order(query.ID.Desc())}
	if req.GetSourceName() != "" {
		opts = append(opts, repository.Where(query.SourceName.Eq(req.GetSourceName())))
	}
	if req.GetTableName() != "" {
		opts = append(opts, repository.Where(query.TableName_.Like("%"+req.GetTableName()+"%")))
	}
	if req.Status != nil {
		opts = append(opts, repository.Where(query.Status.Eq(int32(req.GetStatus()))))
	}
	list, total, err := c.Page(ctx, req.GetPageNum(), req.GetPageSize(), opts...)
	if err != nil {
		return nil, err
	}
	items := make([]*adminv1.BaseTableArchiveForm, 0, len(list))
	for _, item := range list {
		items = append(items, toBaseTableArchive(item))
	}
	return &adminv1.PageBaseTableArchiveResponse{BaseTableArchives: items, Total: int32(total)}, nil
}

// GetBaseTableArchive 查询表归档配置。
func (c *BaseTableArchiveCase) GetBaseTableArchive(ctx context.Context, id int64) (*adminv1.BaseTableArchiveForm, error) {
	item, err := c.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return toBaseTableArchive(item), nil
}

// CreateBaseTableArchive 创建表归档配置。
func (c *BaseTableArchiveCase) CreateBaseTableArchive(ctx context.Context, req *adminv1.BaseTableArchiveForm) error {
	if err := validateTableArchiveForm(c.BaseCase, req); err != nil {
		return err
	}
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	status := int32(req.GetStatus())
	if status == 0 {
		status = _const.STATUS_STATUS_DISABLE
	}
	entity := &models.BaseTableArchive{
		SourceName: req.GetSourceName(), TableName_: req.GetTableName(), ArchiveMode: int32(req.GetArchiveMode()),
		OnlineRetentionDays: req.GetOnlineRetentionDays(), ArchiveRetentionDays: req.GetArchiveRetentionDays(), BatchSize: req.GetBatchSize(),
		DeleteAfterVerify: boolToTinyint(req.GetDeleteAfterVerify()), OSSPrefix: req.GetOssPrefix(), Status: status,
		CreatedBy: authInfo.UserId, UpdatedBy: authInfo.UserId, CreatedAt: time.Now(),
	}
	return c.Create(ctx, entity)
}

// UpdateBaseTableArchive 更新表归档配置。
func (c *BaseTableArchiveCase) UpdateBaseTableArchive(ctx context.Context, req *adminv1.BaseTableArchiveForm) error {
	err := validateTableArchiveForm(c.BaseCase, req)
	if err != nil {
		return err
	}
	var old *models.BaseTableArchive
	old, err = c.FindByID(ctx, req.GetId())
	if err != nil {
		return err
	}
	var authInfo *authdata.UserTokenPayload
	authInfo, err = c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	status := int32(req.GetStatus())
	if status == 0 {
		status = old.Status
	}
	query := c.Query(ctx).BaseTableArchive
	_, err = query.WithContext(ctx).Where(query.ID.Eq(old.ID)).UpdateSimple(
		query.SourceName.Value(req.GetSourceName()), query.TableName_.Value(req.GetTableName()),
		query.ArchiveMode.Value(int32(req.GetArchiveMode())), query.OnlineRetentionDays.Value(req.GetOnlineRetentionDays()),
		query.ArchiveRetentionDays.Value(req.GetArchiveRetentionDays()), query.BatchSize.Value(req.GetBatchSize()),
		query.DeleteAfterVerify.Value(boolToTinyint(req.GetDeleteAfterVerify())), query.OSSPrefix.Value(req.GetOssPrefix()),
		query.Status.Value(status), query.UpdatedBy.Value(authInfo.UserId),
	)
	return err
}

// DeleteBaseTableArchive 删除表归档配置。
func (c *BaseTableArchiveCase) DeleteBaseTableArchive(ctx context.Context, ids string) error {
	return c.DeleteByIDs(ctx, _string.ConvertStringToInt64Array(ids))
}

// SetBaseTableArchiveStatus 设置表归档配置状态。
func (c *BaseTableArchiveCase) SetBaseTableArchiveStatus(ctx context.Context, req *adminv1.SetBaseTableArchiveStatusRequest) error {
	if req.GetStatus() != _const.STATUS_STATUS_ENABLE && req.GetStatus() != _const.STATUS_STATUS_DISABLE {
		return errorsx.InvalidArgument("归档配置状态无效")
	}
	if _, err := c.FindByID(ctx, req.GetId()); err != nil {
		return errorsx.ResourceNotFound("归档配置不存在").WithCause(err)
	}
	return c.UpdateByID(ctx, &models.BaseTableArchive{ID: req.GetId(), Status: req.GetStatus()})
}

const (
	// ArchiveBatchColumn 是内部归档数据所属的执行记录编号，不属于在线表。
	ArchiveBatchColumn = "kratos_archive_record_id"
	// ArchiveHistoryPrefix 区分按批次管理的归档表和没有批次信息的历史表。
	ArchiveHistoryPrefix = "base_table_history_"
	// SqlDriverPostgres 是 PostgreSQL 驱动名。
	SqlDriverPostgres = "postgres"
)

// validateTableArchiveForm 校验归档配置的数据源、数据表和归档参数。
func validateTableArchiveForm(baseCase *biz.BaseCase, req *adminv1.BaseTableArchiveForm) error {
	if req.GetArchiveMode() != adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_INTERNAL_DATABASE && req.GetArchiveMode() != adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_OSS {
		return errorsx.InvalidArgument("归档模式无效")
	}
	// 内部表名同时满足 PostgreSQL 的 63 字节限制；归档表名仅包含 ASCII 字符。
	internal := req.GetArchiveMode() == adminv1.BaseTableArchiveMode_BASE_TABLE_ARCHIVE_MODE_INTERNAL_DATABASE
	if !tableNamePattern.MatchString(req.GetTableName()) || strings.HasPrefix(req.GetTableName(), "base_table_") ||
		internal && len(ArchiveHistoryPrefix+req.GetTableName()) > 63 {
		return errorsx.InvalidArgument("数据表名称不合法")
	}
	client, err := GormClientBySourceName(baseCase, req.GetSourceName())
	if err != nil {
		return errorsx.InvalidArgument("请选择已初始化的数据源").WithCause(err)
	}
	if !client.Migrator().HasTable(req.GetTableName()) {
		return errorsx.InvalidArgument("所选数据源中不存在该数据表")
	}
	if req.GetBatchSize() <= 0 {
		return errorsx.InvalidArgument("批处理数量必须大于零")
	}
	if req.GetOnlineRetentionDays() <= 0 {
		return errorsx.InvalidArgument("在线保留天数必须大于零")
	}
	securityLog := slices.Contains([]string{"base_login_log", "base_api_log", "base_operation_log", "base_data_access_log", "base_permission_log", "base_policy_evaluation_log"}, req.GetTableName())
	// 6 个自然月最长 184 天；校验总可恢复期限，不强制所有业务表在线保存半年。
	if securityLog && req.GetOnlineRetentionDays()+req.GetArchiveRetentionDays() < 184 {
		return errorsx.InvalidArgument("安全审计日志总保留期限不得少于六个月")
	}

	return nil
}

// boolToTinyint 将布尔值转换为归档表 tinyint 列存储的 0/1。
func boolToTinyint(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// toBaseTableArchive 将归档策略模型转换为管理接口表单，tinyint 列还原为布尔值。
func toBaseTableArchive(item *models.BaseTableArchive) *adminv1.BaseTableArchiveForm {
	return &adminv1.BaseTableArchiveForm{Id: item.ID, SourceName: item.SourceName, TableName: item.TableName_, ArchiveMode: adminv1.BaseTableArchiveMode(item.ArchiveMode), OnlineRetentionDays: item.OnlineRetentionDays, ArchiveRetentionDays: item.ArchiveRetentionDays, BatchSize: item.BatchSize, DeleteAfterVerify: item.DeleteAfterVerify != 0, OssPrefix: item.OSSPrefix, Status: commonv1.Status(item.Status)}
}

// MysqlFamilyDriver 判断驱动是否属于 MySQL 方言系（含复用 MySQL 方言的 Doris 与 TiDB）。
func MysqlFamilyDriver(driverName string) bool {
	return dbmeta.MysqlFamilyDriver(driverName)
}

// QuoteSQLIdentifier 按数据库方言为表名、字段名加引号：MySQL 系使用反引号，其余使用 SQL 标准双引号。
func QuoteSQLIdentifier(driverName string, name string) string {
	if MysqlFamilyDriver(driverName) {
		return "`" + name + "`"
	}
	return `"` + name + `"`
}

// ArchiveSourceColumns 读取动态归档源表的列名，校验后按方言引用，供复制和恢复共用。
func ArchiveSourceColumns(ctx context.Context, client *gorm.Client, tableName string) ([]string, error) {
	columns, err := dbmeta.ListColumns(ctx, gorm.SkipDataIsolation(client.DB), client.Driver(), "", []string{tableName}, false)
	if err != nil {
		return nil, fmt.Errorf("获取归档源表字段失败: %w", err)
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("归档源表 %s 缺少字段", tableName)
	}
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		if !tableNamePattern.MatchString(column.Name) || strings.EqualFold(column.Name, ArchiveBatchColumn) {
			return nil, fmt.Errorf("不支持归档字段 %s", column.Name)
		}
		names = append(names, QuoteSQLIdentifier(client.Driver(), column.Name))
	}
	return names, nil
}

// CreateArchiveTableSQL 生成与源表结构一致的归档表建表 SQL。
func CreateArchiveTableSQL(driverName string, archive string, source string) string {
	if driverName == SqlDriverPostgres {
		// PostgreSQL 使用 LIKE 子句；INCLUDING ALL 连同主键、唯一索引一并复制，保证幂等归档。
		return "CREATE TABLE IF NOT EXISTS " + archive + " (LIKE " + source + " INCLUDING ALL)"
	}
	return "CREATE TABLE IF NOT EXISTS " + archive + " LIKE " + source
}

// copyRowsIgnoreConflictSQL 只恢复在线表字段，旧归档表无批次列时沿用全列复制。
func copyRowsIgnoreConflictSQL(driverName, target, source, condition string, columns []string) string {
	fields := "*"
	if len(columns) > 0 {
		fields = strings.Join(columns, ", ")
		target += " (" + fields + ")"
	}
	statement := target + " SELECT " + fields + " FROM " + source + condition
	if driverName == SqlDriverPostgres {
		return "INSERT INTO " + statement + " ON CONFLICT DO NOTHING"
	}
	return "INSERT IGNORE INTO " + statement
}
