package admin

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/bi/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	queryCompiler "github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/query"
	"github.com/liujitcn/kratos-admin/backend/internal/data/dbconn"
	"github.com/liujitcn/kratos-admin/backend/internal/data/dbmeta"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/biz"
	_const "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authz/engine"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	databaseGorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var biSourceIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// BiSourceCase 管理租户可配置的数据源，并将其接入 BI 查询注册表。
type BiSourceCase struct {
	*biz.BaseCase
	tx                 data.Transaction
	sourceRepo         *data.BiSourceRepository
	registry           *bi.Registry
	redactResolver     *kit.RedactPolicyResolver
	cardRepo           *data.BiCardRepository
	dashboardRepo      *data.BiDashboardRepository
	versionRepo        *data.BiDashboardVersionRepository
	authorizer         engine.Engine
	projectScopeLoader func(context.Context) (map[int64][]int64, error)
}

// NewBiSourceCase 创建 BI 数据源配置业务实例。
func NewBiSourceCase(baseCase *biz.BaseCase, tx data.Transaction, sourceRepo *data.BiSourceRepository, registry *bi.Registry, redactResolver *kit.RedactPolicyResolver, cardRepo *data.BiCardRepository, dashboardRepo *data.BiDashboardRepository, versionRepo *data.BiDashboardVersionRepository, authorizer engine.Engine) *BiSourceCase {
	return &BiSourceCase{BaseCase: baseCase, tx: tx, sourceRepo: sourceRepo, registry: registry, redactResolver: redactResolver, cardRepo: cardRepo, dashboardRepo: dashboardRepo, versionRepo: versionRepo, authorizer: authorizer}
}

// List 返回当前访问范围内的静态和可配置数据源目录。
func (c *BiSourceCase) List(ctx context.Context, scope bi.Scope) ([]bi.SourceDescriptor, error) {
	var err error
	var result []bi.SourceDescriptor
	if len(scope.ProjectIDs) == 0 {
		result, err = c.registry.List(ctx, scope)
		if err != nil {
			return result, err
		}
	}
	query := c.sourceRepo.Query(ctx).BiSource
	var items []*models.BiSource
	items, err = c.sourceRepo.List(ctx,
		repository.Where(query.TenantID.Eq(scope.TenantID)),
		repository.Where(query.Status.Eq(_const.STATUS_STATUS_ENABLE)),
		repository.Order(query.Code.Asc()),
	)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		var schema dto.ConfiguredSourceSchema
		err = json.Unmarshal([]byte(item.SchemaJSON), &schema)
		if err != nil {
			return nil, fmt.Errorf("解析 BI 数据源 %s 语义配置失败: %w", item.Code, err)
		}
		if scope.ProjectCount() > 0 && !schema.SupportsProjectScope() {
			continue
		}
		var driver string
		driver, err = c.driverForSource(item)
		if err != nil {
			continue
		}
		result = append(result, schema.Descriptor(item.Code, item.Name, item.Description, item.Version, item.MaxRows, driver))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Code < result[j].Code })
	return result, nil
}

// Execute 执行静态 Adapter 或可配置语义数据源查询。
func (c *BiSourceCase) Execute(ctx context.Context, scope bi.Scope, spec bi.QuerySpec) (bi.QueryResult, error) {
	execution, err := c.compile(ctx, scope, spec)
	if err != nil {
		return bi.QueryResult{}, err
	}
	return c.executeDefinition(ctx, scope, spec, execution, 0, time.Now())
}

// openSource 校验宿主连接权限后打开数据源，已有配置执行时同样不能绕过权限。
func (c *BiSourceCase) openSource(ctx context.Context, item *models.BiSource) (*configuredDatabase, error) {
	err := c.requireHostClientAccess(ctx, item.Host)
	if err != nil {
		return nil, err
	}
	var password string
	password, err = c.sourcePassword(ctx, item)
	if err != nil {
		return nil, err
	}
	return openConfiguredSource(ctx, c.GormClients, item, password)
}

// requireHostClientAccess 仅允许默认租户使用宿主数据库，普通租户必须提供独立连接凭据。
func (c *BiSourceCase) requireHostClientAccess(ctx context.Context, host string) error {
	if host != "" {
		return nil
	}
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	if authInfo.TenantCode != databaseGorm.DefaultTenantCode {
		return errorsx.PermissionDenied("只有默认租户可以使用服务端数据库客户端")
	}
	return nil
}

// PageBiSource 分页查询当前租户的数据源配置。
func (c *BiSourceCase) PageBiSource(ctx context.Context, req *adminv1.PageBiSourceRequest) (*adminv1.PageBiSourceResponse, error) {
	// 租户隔离由数据隔离回调注入，这里仅保留认证守卫。
	if _, err := c.GetAuthInfo(ctx); err != nil {
		return nil, err
	}
	query := c.sourceRepo.Query(ctx).BiSource
	opts := []repository.QueryOption{
		repository.Order(query.UpdatedAt.Desc()),
		repository.Order(query.ID.Desc()),
	}
	if code := strings.TrimSpace(req.GetCode()); code != "" {
		opts = append(opts, repository.Where(query.Code.Like("%"+code+"%")))
	}
	if name := strings.TrimSpace(req.GetName()); name != "" {
		opts = append(opts, repository.Where(query.Name.Like("%"+name+"%")))
	}
	if sourceName := strings.TrimSpace(req.GetSourceName()); sourceName != "" {
		opts = append(opts, repository.Where(query.SourceName.Eq(sourceName)))
	}
	if req.Status != nil {
		opts = append(opts, repository.Where(query.Status.Eq(req.GetStatus())))
	}
	var items []*models.BiSource
	var total int64
	var err error
	items, total, err = c.sourceRepo.Page(ctx, req.GetPageNum(), req.GetPageSize(), opts...)
	if err != nil {
		return nil, err
	}
	result := make([]*adminv1.BiSource, 0, len(items))
	for _, item := range items {
		var response *adminv1.BiSource
		response, err = c.sourceResponse(ctx, item)
		if err != nil {
			return nil, err
		}
		result = append(result, response)
	}
	return &adminv1.PageBiSourceResponse{Sources: result, Total: int32(total)}, nil
}

// GetBiSource 查询当前租户的数据源配置详情。
func (c *BiSourceCase) GetBiSource(ctx context.Context, req *adminv1.GetBiSourceRequest) (*adminv1.BiSource, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var item *models.BiSource
	item, err = c.findSource(ctx, authInfo.TenantId, req.GetId())
	if err != nil {
		return nil, err
	}
	return c.sourceResponse(ctx, item)
}

// CreateBiSource 创建当前租户的数据源配置。
func (c *BiSourceCase) CreateBiSource(ctx context.Context, req *adminv1.CreateBiSourceRequest) (*adminv1.BiSource, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	form := req.GetSource()
	if form == nil {
		return nil, errorsx.InvalidArgument("BI 数据源配置不能为空")
	}
	if err = c.validateForm(ctx, form); err != nil {
		return nil, err
	}
	if c.registry.Has(form.GetCode()) {
		return nil, errorsx.Conflict("数据源编码已被静态 Adapter 占用")
	}
	now := time.Now()
	item := &models.BiSource{
		TenantID: authInfo.TenantId, Code: form.GetCode(), Name: form.GetName(), Description: form.GetDescription(),
		SourceName: sourceName(form), Driver: form.GetDriver(), Host: form.GetHost(), Port: form.GetPort(), DatabaseName: form.GetDatabaseName(), Username: form.GetUsername(), Password: form.GetPassword().GetText(), SslMode: form.GetSslMode(), SchemaName: form.GetSchemaName(),
		SchemaJSON: "{}", Status: _const.STATUS_STATUS_DISABLE, Version: 1, MaxRows: normalizeMaxRows(form.GetMaxRows()),
		CreatedBy: authInfo.UserId, UpdatedBy: authInfo.UserId, CreatedAt: now,
	}
	if err = c.sourceRepo.Create(ctx, item); err != nil {
		if errorsx.IsDuplicateKey(err) {
			return nil, errorsx.Conflict("当前租户的数据源编码已存在").WithCause(err)
		}
		return nil, err
	}
	return c.sourceResponse(ctx, item)
}

// UpdateBiSource 在源锁内更新连接信息，不允许编码重置或绕过派生卡片同步。
func (c *BiSourceCase) UpdateBiSource(ctx context.Context, req *adminv1.UpdateBiSourceRequest) (*adminv1.BiSource, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	form := req.GetSource()
	if err = c.validateForm(ctx, form); err != nil {
		return nil, err
	}
	var initial *models.BiSource
	initial, err = c.findSource(ctx, authInfo.TenantId, form.GetId())
	if err != nil {
		return nil, err
	}
	if initial.Code != form.GetCode() {
		return nil, errorsx.InvalidArgument("数据源编码创建后不可修改")
	}
	var item *models.BiSource
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		item, err = c.lockSource(txCtx, authInfo.TenantId, initial.Code)
		if err != nil {
			return err
		}
		connectionChanged := item.SourceName != sourceName(form) || item.Driver != form.GetDriver() || item.Host != form.GetHost() || item.Port != form.GetPort() || item.DatabaseName != form.GetDatabaseName() || item.Username != form.GetUsername() || item.SslMode != form.GetSslMode() || item.SchemaName != form.GetSchemaName()
		if connectionChanged {
			if err = c.requireUnusedSource(txCtx, item); err != nil {
				return err
			}
			item.Status = _const.STATUS_STATUS_DISABLE
			var previous dto.ConfiguredSourceSchema
			if err = json.Unmarshal([]byte(item.SchemaJSON), &previous); err != nil {
				return err
			}
			var payload []byte
			payload, err = marshalConfiguredSourceModel(dto.ConfiguredSourceSchema{ModelRevision: previous.ModelRevision + 1})
			if err != nil {
				return err
			}
			item.SchemaJSON = string(payload)
			item.TableName_, item.TenantColumn = "", ""
		}
		if item.MaxRows != normalizeMaxRows(form.GetMaxRows()) && hasConfiguredSourceModel(item.SchemaJSON) {
			var model dto.ConfiguredSourceSchema
			if err = json.Unmarshal([]byte(item.SchemaJSON), &model); err != nil {
				return err
			}
			model.ModelRevision++
			item.MaxRows = normalizeMaxRows(form.GetMaxRows())
			_, err = c.synchronizeModel(txCtx, item, model, 0, true)
			if err != nil {
				return err
			}
			var payload []byte
			payload, err = marshalConfiguredSourceModel(model)
			if err != nil {
				return err
			}
			item.SchemaJSON = string(payload)
		}
		item.Name = form.GetName()
		item.Description = form.GetDescription()
		item.SourceName = sourceName(form)
		item.Driver = form.GetDriver()
		item.Host = form.GetHost()
		item.Port = form.GetPort()
		item.DatabaseName = form.GetDatabaseName()
		item.Username = form.GetUsername()
		item.SslMode = form.GetSslMode()
		item.SchemaName = form.GetSchemaName()
		item.MaxRows = normalizeMaxRows(form.GetMaxRows())
		if form.GetPassword().GetText() != "" {
			item.Password = form.GetPassword().GetText()
		}
		item.Version++
		item.UpdatedBy = authInfo.UserId
		return c.sourceRepo.UpdateByID(txCtx, item)
	})
	if err != nil {
		return nil, err
	}
	return c.sourceResponse(ctx, item)
}

// DeleteBiSource 在源锁内检查现存卡片和当前发布版本，保留软删除编码唯一约束。
func (c *BiSourceCase) DeleteBiSource(ctx context.Context, req *adminv1.DeleteBiSourceRequest) (*adminv1.DeleteBiSourceResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var initial *models.BiSource
	initial, err = c.findSource(ctx, authInfo.TenantId, req.GetId())
	if err != nil {
		return nil, err
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		var item *models.BiSource
		item, err = c.lockSource(txCtx, authInfo.TenantId, initial.Code)
		if err != nil {
			return err
		}
		if err = c.requireUnusedSource(txCtx, item); err != nil {
			return err
		}
		return c.sourceRepo.DeleteByIDs(txCtx, []int64{item.ID})
	})
	if err != nil {
		return nil, err
	}
	return &adminv1.DeleteBiSourceResponse{}, nil
}

// SetBiSourceStatus 在源锁内修改可用性并增加并发版本，不覆盖并发提交的公共模型。
func (c *BiSourceCase) SetBiSourceStatus(ctx context.Context, req *adminv1.SetBiSourceStatusRequest) (*adminv1.BiSource, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetStatus() != _const.STATUS_STATUS_ENABLE && req.GetStatus() != _const.STATUS_STATUS_DISABLE {
		return nil, errorsx.InvalidArgument("数据源状态无效")
	}
	var initial *models.BiSource
	initial, err = c.findSource(ctx, authInfo.TenantId, req.GetId())
	if err != nil {
		return nil, err
	}
	var item *models.BiSource
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		item, err = c.lockSource(txCtx, authInfo.TenantId, initial.Code)
		if err != nil {
			return err
		}
		if req.GetStatus() == _const.STATUS_STATUS_ENABLE && !hasConfiguredSourceModel(item.SchemaJSON) {
			return errorsx.InvalidArgument("请先完成数据源表结构和语义模型配置")
		}
		item.Status = req.GetStatus()
		item.Version++
		item.UpdatedBy = authInfo.UserId
		return c.sourceRepo.UpdateByID(txCtx, item)
	})
	if err != nil {
		return nil, err
	}
	return c.sourceResponse(ctx, item)
}

// OptionBiSourceDatabase 仅向默认租户返回服务端已经装配的数据库客户端。
func (c *BiSourceCase) OptionBiSourceDatabase(ctx context.Context, _ *adminv1.OptionBiSourceDatabaseRequest) (*adminv1.OptionBiSourceDatabaseResponse, error) {
	err := c.requireHostClientAccess(ctx, "")
	if err != nil {
		return nil, err
	}
	items := make([]*adminv1.BiSourceDatabase, 0, len(c.GormClients))
	for name, client := range c.GormClients {
		if client == nil {
			continue
		}
		items = append(items, &adminv1.BiSourceDatabase{Name: name, Driver: client.Driver()})
	}
	slices.SortFunc(items, func(left, right *adminv1.BiSourceDatabase) int { return cmp.Compare(left.Name, right.Name) })
	return &adminv1.OptionBiSourceDatabaseResponse{Databases: items}, nil
}

// ConnectionTestPassword 仅为当前租户且原连接参数不变的数据源还原测试凭据。
func (c *BiSourceCase) ConnectionTestPassword(ctx context.Context, id int64, config dbconn.Config) (string, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return "", err
	}
	var item *models.BiSource
	item, err = c.findSource(ctx, authInfo.TenantId, id)
	if err != nil {
		return "", err
	}
	if item.Host == "" || config != (dbconn.Config{Driver: item.Driver, Host: item.Host, Port: item.Port, DatabaseName: item.DatabaseName, Username: item.Username, SSLMode: item.SslMode}) {
		return "", errorsx.InvalidArgument("连接参数已变更，请重新输入数据库密码")
	}
	return c.sourcePassword(ctx, item)
}

// ListBiSourceTables 查询当前租户数据源中的表和字段结构。
func (c *BiSourceCase) ListBiSourceTables(ctx context.Context, req *adminv1.ListBiSourceTablesRequest) (*adminv1.ListBiSourceTablesResponse, error) {
	err := c.requireModelPermission(ctx)
	if err != nil {
		return nil, err
	}
	var authInfo *authData.UserTokenPayload
	authInfo, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var item *models.BiSource
	item, err = c.findSource(ctx, authInfo.TenantId, req.GetId())
	if err != nil {
		return nil, err
	}
	var database *configuredDatabase
	database, err = c.openSource(ctx, item)
	if err != nil {
		return nil, err
	}
	defer database.Close()
	var tables []*adminv1.BiSourceSchemaTable
	tables, err = discoverSourceTables(ctx, database, item)
	if err != nil {
		return nil, err
	}
	return &adminv1.ListBiSourceTablesResponse{Tables: tables}, nil
}

// PageBiSourceTableData 分页查询当前租户数据源中指定表的数据。
func (c *BiSourceCase) PageBiSourceTableData(ctx context.Context, req *adminv1.PageBiSourceTableDataRequest) (*adminv1.PageBiSourceTableDataResponse, error) {
	err := c.requireModelPermission(ctx)
	if err != nil {
		return nil, err
	}
	var authInfo *authData.UserTokenPayload
	authInfo, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	var item *models.BiSource
	item, err = c.findSource(ctx, authInfo.TenantId, req.GetId())
	if err != nil {
		return nil, err
	}
	var database *configuredDatabase
	database, err = c.openSource(ctx, item)
	if err != nil {
		return nil, err
	}
	defer database.Close()
	var tables []*adminv1.BiSourceSchemaTable
	tables, err = discoverSourceTables(ctx, database, item)
	if err != nil {
		return nil, err
	}
	var table *adminv1.BiSourceSchemaTable
	table, err = findSourceTableDataTarget(tables, req.GetTableKey(), req.GetTenantColumn())
	if err != nil {
		return nil, err
	}
	return pageSourceTableData(ctx, database, table, req.GetTenantColumn(), authInfo.TenantId, req.GetPageNum(), req.GetPageSize())
}

// SaveBiSourceModel 在同一元数据事务中保存公共模型并同步所有引用卡片。
func (c *BiSourceCase) SaveBiSourceModel(ctx context.Context, req *adminv1.SaveBiSourceModelRequest) (*adminv1.BiSource, error) {
	prepared, candidate, err := c.prepareModel(ctx, req)
	if err != nil {
		return nil, err
	}
	var item *models.BiSource
	var impact *adminv1.BiModelImpact
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		item, err = c.lockSource(txCtx, prepared.TenantID, prepared.Code)
		if err != nil {
			return err
		}
		if item.Version != req.GetExpectedSourceVersion() {
			return errorsx.Conflict("数据源版本已变化，请刷新后重新预览")
		}
		impact, err = c.synchronizeModel(txCtx, item, candidate, 0, true)
		if err != nil {
			return err
		}
		var payload []byte
		payload, err = marshalConfiguredSourceModel(candidate)
		if err != nil {
			return err
		}
		base := candidate.Tables[findModelTable(candidate.Tables, candidate.BaseTable)]
		item.SchemaName, item.TableName_, item.TenantColumn = base.SchemaName, base.Name, base.TenantColumn
		item.SchemaJSON = string(payload)
		item.Version++
		item.Status = _const.STATUS_STATUS_ENABLE
		var authInfo *authData.UserTokenPayload
		authInfo, err = c.GetAuthInfo(txCtx)
		if err != nil {
			return err
		}
		item.UpdatedBy = authInfo.UserId
		return c.sourceRepo.UpdateByID(txCtx, item)
	})
	if err != nil {
		return nil, err
	}
	result := toBiSource(item)
	result.SyncSummary = impact
	return result, nil
}

// findEnabledSource 查询当前租户已启用且已配置模型的数据源。
func (c *BiSourceCase) findEnabledSource(ctx context.Context, tenantID int64, code string) (*models.BiSource, dto.ConfiguredSourceSchema, error) {
	query := c.sourceRepo.Query(ctx).BiSource
	item, err := c.sourceRepo.Find(ctx,
		repository.Where(query.TenantID.Eq(tenantID)),
		repository.Where(query.Code.Eq(code)),
		repository.Where(query.Status.Eq(_const.STATUS_STATUS_ENABLE)),
		repository.Clauses(clause.Locking{Strength: "SHARE"}),
	)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, dto.ConfiguredSourceSchema{}, errorsx.ResourceNotFound("BI 数据源不存在或未启用")
		}
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	var schema dto.ConfiguredSourceSchema
	err = json.Unmarshal([]byte(item.SchemaJSON), &schema)
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, errorsx.Internal("解析 BI 数据源语义配置失败").WithCause(err)
	}
	if !hasConfiguredSourceModel(item.SchemaJSON) {
		return nil, dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("BI 数据源语义模型未配置")
	}
	return item, schema, nil
}

// findSource 按租户和编号查找数据源记录，记录不存在时返回资源未找到错误。
func (c *BiSourceCase) findSource(ctx context.Context, tenantID, id int64) (*models.BiSource, error) {
	query := c.sourceRepo.Query(ctx).BiSource
	item, err := c.sourceRepo.Find(ctx, repository.Where(query.ID.Eq(id)), repository.Where(query.TenantID.Eq(tenantID)))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errorsx.ResourceNotFound("BI 数据源不存在")
		}
		return nil, err
	}
	return item, nil
}

// validateForm 校验连接配置及宿主数据库客户端访问权限。
func (c *BiSourceCase) validateForm(ctx context.Context, form *adminv1.BiSourceForm) error {
	err := c.requireHostClientAccess(ctx, form.GetHost())
	if err != nil {
		return err
	}
	if form.GetSourceName() == "" && form.GetHost() == "" {
		return errorsx.InvalidArgument("请选择服务端数据库客户端或填写独立数据库连接")
	}
	if form.GetSourceName() != "" && c.GormClients[form.GetSourceName()] == nil && form.GetHost() == "" {
		return errorsx.InvalidArgument("服务端数据库客户端不存在")
	}
	if form.GetHost() != "" && !supportedSourceDriver(form.GetDriver()) {
		return errorsx.InvalidArgument("数据库驱动不支持")
	}
	if form.GetHost() != "" && (form.GetPort() <= 0 || form.GetDatabaseName() == "" || form.GetUsername() == "") {
		return errorsx.InvalidArgument("独立数据库连接的主机、端口、数据库名和用户名不能为空")
	}
	if form.GetHost() != "" && form.GetPassword().GetText() == "" && form.GetId() == 0 {
		return errorsx.InvalidArgument("新建独立数据库连接时密码不能为空")
	}
	if form.GetSchemaName() != "" && !biSourceIdentifierPattern.MatchString(form.GetSchemaName()) {
		return errorsx.InvalidArgument("数据库 Schema 不合法")
	}
	return nil
}

// sourcePassword 从脱敏存储还原独立连接的密码，并确认它仍对应调用方持有的连接配置版本。
func (c *BiSourceCase) sourcePassword(ctx context.Context, item *models.BiSource) (string, error) {
	if item.Password == "" || item.Host == "" {
		return "", nil
	}
	if c.redactResolver == nil {
		return "", errorsx.Internal("BI 数据源密码解密服务未初始化")
	}
	password, err := c.redactResolver.RevealStorageField(ctx, "bi_source", "password", item.ID)
	if err != nil {
		return "", errorsx.Internal("读取 BI 数据源密码失败").WithCause(err)
	}
	// 原文读取会重新查询存储，返回密码前须确认期间没有提交新的连接版本。
	query := c.sourceRepo.Query(ctx).BiSource
	var count int64
	count, err = c.sourceRepo.Count(ctx, repository.Where(query.ID.Eq(item.ID), query.TenantID.Eq(item.TenantID), query.Version.Eq(item.Version)))
	if err != nil {
		return "", errorsx.Internal("校验 BI 数据源版本失败").WithCause(err)
	}
	if count == 0 {
		return "", errorsx.Conflict("BI 数据源已变更，请刷新后重试")
	}
	return password, nil
}

// sourceResponse 统一限制连接管理出口中的物理模型信息，普通读权限仅得到配置元数据。
func (c *BiSourceCase) sourceResponse(ctx context.Context, item *models.BiSource) (*adminv1.BiSource, error) {
	result := toBiSource(item)
	err := c.requireModelPermission(ctx)
	if kratosErrors.Code(err) == 403 {
		result.SchemaJson = ""
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// compile 冻结当前源模型的执行定义，配置源始终保留项目和宿主连接边界。
func (c *BiSourceCase) compile(ctx context.Context, scope bi.Scope, spec bi.QuerySpec) (*dto.CardExecution, error) {
	var err error
	if c.registry.Has(spec.SourceCode) {
		if len(scope.ProjectIDs) > 0 {
			return nil, errorsx.PermissionDenied("BI 数据源未配置完整项目范围")
		}
		var descriptors []bi.SourceDescriptor
		descriptors, err = c.registry.List(ctx, scope)
		if err != nil {
			return nil, err
		}
		for _, descriptor := range descriptors {
			if descriptor.Code == spec.SourceCode {
				var execution *dto.CardExecution
				execution, err = queryCompiler.AdapterExecution(descriptor, spec)
				if err != nil {
					return nil, err
				}
				execution.AllTenants = scope.AllTenants
				return execution, nil
			}
		}
		return nil, errorsx.ResourceNotFound("BI 数据源不存在")
	}
	var item *models.BiSource
	var model dto.ConfiguredSourceSchema
	item, model, err = c.findEnabledSource(ctx, scope.TenantID, spec.SourceCode)
	if err != nil {
		return nil, err
	}
	if err = c.requireHostClientAccess(ctx, item.Host); err != nil {
		return nil, err
	}
	var driver string
	driver, err = c.driverForSource(item)
	if err != nil {
		return nil, err
	}
	return queryCompiler.CompileScoped(driver, item.MaxRows, model, spec, scope)
}

// driverForSource 使用当前连接的实际方言，宿主客户端不能由表单伪造驱动。
func (c *BiSourceCase) driverForSource(item *models.BiSource) (string, error) {
	if item.Host != "" {
		return item.Driver, nil
	}
	client := c.GormClients[item.SourceName]
	if client == nil {
		return "", errorsx.InvalidArgument("BI 数据源绑定的数据库客户端不存在")
	}
	return client.Driver(), nil
}

// checkExecution 在执行前后核对定义完整性和当前修订，不在每次取数时重新拼 SQL。
func (c *BiSourceCase) checkExecution(ctx context.Context, scope bi.Scope, spec bi.QuerySpec, execution *dto.CardExecution) error {
	if execution.Version != 1 || execution.QueryHash != queryCompiler.SpecHash(spec) {
		return errorsx.Conflict("卡片执行定义已变化，请刷新")
	}
	scope.AllTenants = execution.AllTenants
	copyExecution := *execution
	err := queryCompiler.Seal(&copyExecution)
	if err != nil {
		return err
	}
	if copyExecution.Hash != execution.Hash {
		return errorsx.Conflict("卡片执行定义校验失败")
	}
	if execution.Kind == "adapter" {
		var current *dto.CardExecution
		current, err = c.compile(ctx, scope, spec)
		if err != nil {
			return err
		}
		if current.Hash != execution.Hash {
			return errorsx.Conflict("公共指标已更新，请重新发布或刷新")
		}
		return nil
	}
	if execution.Kind != "configured_sql" || execution.ProjectCount != scope.ProjectCount() || c.registry.Has(spec.SourceCode) {
		return errorsx.PermissionDenied("卡片执行范围无效")
	}
	var item *models.BiSource
	var model dto.ConfiguredSourceSchema
	item, model, err = c.findEnabledSource(ctx, scope.TenantID, spec.SourceCode)
	if err != nil {
		return err
	}
	if err = c.requireHostClientAccess(ctx, item.Host); err != nil {
		return err
	}
	var driver string
	driver, err = c.driverForSource(item)
	if err != nil {
		return err
	}
	if execution.ProjectCount > 0 && !model.SupportsProjectScope() {
		return errorsx.PermissionDenied("BI 数据源未配置完整项目范围")
	}
	if driver != execution.Driver || model.ModelRevision != execution.ModelRevision || len(execution.Metrics) != len(spec.Measures) {
		return errorsx.Conflict("公共指标或模型已更新，请重新发布或刷新")
	}
	for _, selected := range execution.Metrics {
		found := false
		for _, metric := range model.Measures {
			if metric.Code == selected.Code && metric.Revision == selected.Revision {
				found = true
				break
			}
		}
		if !found {
			return errorsx.Conflict("公共指标已更新，请重新发布或刷新")
		}
	}
	return nil
}

// executeDefinition 使用保存的 SQL 和执行时绑定参数，候选模型预览不走当前版本校验。
func (c *BiSourceCase) executeDefinition(ctx context.Context, scope bi.Scope, spec bi.QuerySpec, execution *dto.CardExecution, days int32, now time.Time) (bi.QueryResult, error) {
	scope.AllTenants = execution.AllTenants
	err := c.requireLiveScope(ctx, scope)
	if err != nil {
		return bi.QueryResult{}, err
	}
	if execution.Kind == "adapter" {
		if len(scope.ProjectIDs) > 0 {
			return bi.QueryResult{}, errorsx.PermissionDenied("BI 数据源未配置完整项目范围")
		}
		executionSpec := spec
		var descriptors []bi.SourceDescriptor
		descriptors, err = c.registry.List(ctx, scope)
		if err != nil {
			return bi.QueryResult{}, err
		}
		for _, descriptor := range descriptors {
			if descriptor.Code == spec.SourceCode {
				executionSpec = applyBiCardPeriod(spec, descriptor, days, now)
				break
			}
		}
		executionSpec.Limit = execution.Limit
		if executionSpec.TimeRange != nil {
			var start, end string
			start, end, err = executionTimeRange(executionSpec, 0, now, false)
			if err != nil {
				return bi.QueryResult{}, err
			}
			executionSpec.Filters = append(append([]bi.FilterSpec{}, executionSpec.Filters...), bi.FilterSpec{Field: executionSpec.TimeRange.Field, Operator: "between", Values: []string{start, end}})
			executionSpec.TimeRange = nil
		}
		var result bi.QueryResult
		result, err = c.registry.Execute(ctx, scope, executionSpec)
		if err != nil {
			return bi.QueryResult{}, err
		}
		if err = c.requireLiveScope(ctx, scope); err != nil {
			return bi.QueryResult{}, err
		}
		return result, nil
	}
	var item *models.BiSource
	item, _, err = c.findEnabledSource(ctx, scope.TenantID, spec.SourceCode)
	if err != nil {
		return bi.QueryResult{}, err
	}
	var database *configuredDatabase
	database, err = c.openSource(ctx, item)
	if err != nil {
		return bi.QueryResult{}, err
	}
	defer database.Close()
	var args []any
	args, err = bindExecutionParameters(execution, spec, scope, days, now)
	if err != nil {
		return bi.QueryResult{}, err
	}
	var result bi.QueryResult
	result, err = executeConfiguredDefinition(ctx, database, execution, args, execution.Limit)
	if err != nil {
		return bi.QueryResult{}, err
	}
	if err = c.requireLiveScope(ctx, scope); err != nil {
		return bi.QueryResult{}, err
	}
	return result, nil
}

// requireLiveScope 在执行前后按实际调用者的当前授权校验租户与项目范围。
func (c *BiSourceCase) requireLiveScope(ctx context.Context, scope bi.Scope) error {
	if c.projectScopeLoader == nil && !scope.AllTenants {
		return nil
	}
	authInfo, err := currentProjectAuth(ctx, c.BaseCase, c.projectScopeLoader)
	if err != nil {
		return err
	}
	if scope.TenantID != authInfo.TenantId {
		return errorsx.PermissionDenied("BI 执行项目范围不匹配")
	}
	if scope.AllTenants && (authInfo.TenantCode != databaseGorm.DefaultTenantCode || scope.ProjectCount() != 0 || !hasAllProjectsScope(authInfo)) {
		return errorsx.PermissionDenied("BI 跨租户查询需要默认租户的全部项目授权")
	}
	if hasAllProjectsScope(authInfo) {
		return nil
	}
	if scope.ProjectID > 0 && len(scope.ProjectIDs) == 0 && projectAllowed(authInfo, scope.ProjectID) {
		return nil
	}
	if len(scope.ProjectIDs) > 0 && scope.ProjectID == 0 {
		allowed := allowedProjectIDs(authInfo)
		for _, id := range scope.ProjectIDs {
			if !slices.Contains(allowed, id) {
				return errorsx.PermissionDenied("BI 执行项目范围不匹配")
			}
		}
		return nil
	}
	return errorsx.PermissionDenied("BI 执行项目范围不匹配")
}

// requireModelPermission 在业务层检查公共模型管理权，覆盖所有传输及进程内调用。
func (c *BiSourceCase) requireModelPermission(ctx context.Context) error {
	authInfo, err := currentProjectAuth(ctx, c.BaseCase, c.projectScopeLoader)
	if err != nil {
		return err
	}
	if !hasAllProjectsScope(authInfo) || c.authorizer == nil {
		return errorsx.PermissionDenied("无权修改数据源公共指标")
	}
	tenant := engine.Tenant(authInfo.TenantCode)
	authzCtx := engine.ContextWithAuthClaims(ctx, &engine.AuthClaims{Tenant: &tenant})
	var allowed bool
	allowed, err = c.authorizer.IsAuthorized(authzCtx, engine.Subject(authInfo.RoleCode), engine.Action("PUT"), engine.Resource("/bi.admin.v1.BiSourceService/SaveBiSourceModel"), "")
	if err != nil {
		return errorsx.Internal("校验数据源模型权限失败").WithCause(err)
	}
	if !allowed {
		return errorsx.PermissionDenied("无权修改数据源公共指标")
	}
	return nil
}

// PreviewBiSourceModel 发现并校验候选模型，静态分析全部引用而不提前更新公共定义。
func (c *BiSourceCase) PreviewBiSourceModel(ctx context.Context, req *adminv1.SaveBiSourceModelRequest) (*adminv1.BiModelImpact, error) {
	item, model, err := c.prepareModel(ctx, req)
	if err != nil {
		return nil, err
	}
	return c.synchronizeModel(ctx, item, model, 0, false)
}

// prepareModel 在元数据事务外发现业务表结构，校验模型管理权限和预期版本。
func (c *BiSourceCase) prepareModel(ctx context.Context, req *adminv1.SaveBiSourceModelRequest) (*models.BiSource, dto.ConfiguredSourceSchema, error) {
	err := c.requireModelPermission(ctx)
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	var authInfo *authData.UserTokenPayload
	authInfo, err = c.GetAuthInfo(ctx)
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	var item *models.BiSource
	item, err = c.findSource(ctx, authInfo.TenantId, req.GetId())
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	if item.Version != req.GetExpectedSourceVersion() {
		return nil, dto.ConfiguredSourceSchema{}, errorsx.Conflict("数据源版本已变化，请刷新后重新预览")
	}
	var database *configuredDatabase
	database, err = c.openSource(ctx, item)
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	defer database.Close()
	var tables []*adminv1.BiSourceSchemaTable
	tables, err = discoverSourceTables(ctx, database, item)
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	var candidate dto.ConfiguredSourceSchema
	candidate, err = configuredSourceModel(req.GetModel(), tables, database.driver)
	if err != nil {
		return nil, dto.ConfiguredSourceSchema{}, err
	}
	if database.driver != "mysql" && database.driver != "postgres" && database.driver != "tidb" && slices.ContainsFunc(candidate.Dimensions, func(d dto.ConfiguredSourceDimension) bool { return d.Hierarchy != nil }) {
		return nil, dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("当前 BI 数据源不支持层级维度")
	}
	if candidate.ReportTimezone != "" {
		var restore func()
		_, restore, err = database.reportConnection(ctx, candidate.ReportTimezone)
		if err != nil {
			return nil, dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("BI 数据库不支持此报表时区").WithCause(err)
		}
		restore()
	}
	var old dto.ConfiguredSourceSchema
	if err = json.Unmarshal([]byte(item.SchemaJSON), &old); err != nil {
		return nil, dto.ConfiguredSourceSchema{}, errorsx.Internal("读取数据源模型失败").WithCause(err)
	}
	return item, reviseSourceModel(old, candidate, item.Version+1), nil
}

// lockSource 按稳定源标识取得行锁，防止卡片、模型和发布并发覆盖。
func (c *BiSourceCase) lockSource(ctx context.Context, tenantID int64, code string) (*models.BiSource, error) {
	query := c.sourceRepo.Query(ctx).BiSource
	opts := []repository.QueryOption{repository.Where(query.TenantID.Eq(tenantID), query.Code.Eq(code)), repository.Clauses(clause.Locking{Strength: "UPDATE"})}
	item, err := c.sourceRepo.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("BI 数据源不存在")
	}
	return item, err
}

// synchronizeModel 用同一编译路径分析或事务内同步同源全部卡片，只修改受信派生字段。
func (c *BiSourceCase) synchronizeModel(ctx context.Context, source *models.BiSource, candidate dto.ConfiguredSourceSchema, editingCardID int64, write bool) (*adminv1.BiModelImpact, error) {
	var old dto.ConfiguredSourceSchema
	err := json.Unmarshal([]byte(source.SchemaJSON), &old)
	if err != nil {
		return nil, errorsx.Internal("读取公共指标失败").WithCause(err)
	}
	impact := modelImpact(old, candidate, source.Version+1)
	var driver string
	driver, err = c.driverForSource(source)
	if err != nil {
		return nil, err
	}
	query := c.cardRepo.Query(ctx).BiCard
	opts := []repository.QueryOption{repository.Where(query.TenantID.Eq(source.TenantID), query.SourceCode.Eq(source.Code)), repository.Order(query.ID.Asc())}
	if write {
		opts = append(opts, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
	}
	var cards []*models.BiCard
	cards, err = c.cardRepo.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	updates := make([]*models.BiCard, 0, len(cards))
	for _, card := range cards {
		var spec bi.QuerySpec
		if err = json.Unmarshal([]byte(card.QueryJSON), &spec); err != nil {
			return nil, errorsx.Conflict("关联卡片查询配置无效，不能保存公共模型")
		}
		var current *dto.CardExecution
		current, err = decodeExecution(card.ExecutionJSON)
		if err != nil {
			return nil, errorsx.Conflict("关联卡片执行定义无效").WithCause(err)
		}
		var execution *dto.CardExecution
		execution, err = queryCompiler.CompileScoped(driver, source.MaxRows, candidate, spec, bi.Scope{ProjectID: card.ProjectID, AllTenants: current.AllTenants})
		if err != nil {
			return nil, errorsx.Conflict("公共模型无法满足关联卡片，请先解除引用").WithCause(err)
		}
		if _, err = validateCardChart(card.ChartType, card.ChartJSON, spec, bi.QueryResult{Columns: execution.Columns}); err != nil {
			return nil, errorsx.Conflict("公共模型与关联卡片图表字段不兼容").WithCause(err)
		}
		if current.Hash == execution.Hash {
			continue
		}
		impact.AffectedCards++
		if card.ID == editingCardID {
			continue
		}
		var payload []byte
		payload, err = json.Marshal(execution)
		if err != nil {
			return nil, err
		}
		card.ExecutionJSON = string(payload)
		card.Version++
		updates = append(updates, card)
	}
	impact.AffectedDashboards, err = c.affectedPublishedDashboards(ctx, source, candidate)
	if err != nil {
		return nil, err
	}
	if write {
		for _, card := range updates {
			err = c.cardRepo.Update(ctx, card, repository.Where(query.ID.Eq(card.ID), query.TenantID.Eq(source.TenantID)), repository.Select(query.ExecutionJSON, query.Version))
			if err != nil {
				return nil, err
			}
		}
	}
	return impact, nil
}

// affectedPublishedDashboards 检查当前发布指针的指标引用，只返回总数，不暴露私人卡片内容。
func (c *BiSourceCase) affectedPublishedDashboards(ctx context.Context, source *models.BiSource, candidate dto.ConfiguredSourceSchema) (int32, error) {
	query := c.dashboardRepo.Query(ctx).BiDashboard
	opts := []repository.QueryOption{repository.Where(query.TenantID.Eq(source.TenantID), query.PublishedVersion.Gt(0)), repository.Order(query.ID.Asc())}
	items, err := c.dashboardRepo.List(ctx, opts...)
	if err != nil {
		return 0, err
	}
	var count int32
	for _, item := range items {
		versionQuery := c.versionRepo.Query(ctx).BiDashboardVersion
		var version *models.BiDashboardVersion
		version, err = c.versionRepo.Find(ctx, repository.Where(versionQuery.TenantID.Eq(source.TenantID), versionQuery.DashboardID.Eq(item.ID), versionQuery.Version.Eq(item.PublishedVersion)))
		if err != nil {
			return 0, err
		}
		var layout dto.DashboardSchema
		if err = json.Unmarshal([]byte(version.SchemaJSON), &layout); err != nil {
			return 0, errorsx.Conflict("当前发布快照无效，不能保存公共模型")
		}
		changed := false
		for _, placed := range layout.Cards {
			if placed.Query == nil || placed.Query.SourceCode != source.Code {
				continue
			}
			for _, selected := range placed.Query.Measures {
				if !slices.ContainsFunc(candidate.Measures, func(metric dto.ConfiguredSourceMeasure) bool { return metric.Code == selected.Code }) {
					return 0, errorsx.Conflict("公共指标仍被当前发布版本引用，请先解除引用")
				}
			}
			if !executionMatchesModel(placed.Execution, candidate) {
				changed = true
			}
		}
		if changed {
			count++
		}
	}
	return count, nil
}

// requireUnusedSource 防止删除或更换连接使现存卡片和当前发布快照失去依赖。
func (c *BiSourceCase) requireUnusedSource(ctx context.Context, source *models.BiSource) error {
	query := c.cardRepo.Query(ctx).BiCard
	count, err := c.cardRepo.Count(ctx, repository.Where(query.TenantID.Eq(source.TenantID), query.SourceCode.Eq(source.Code)))
	if err != nil {
		return err
	}
	if count > 0 {
		return errorsx.Conflict("数据源仍被卡片引用，请先解除引用")
	}
	_, err = c.affectedPublishedDashboards(ctx, source, dto.ConfiguredSourceSchema{})
	return err
}

// configuredDatabase 表示一个可执行 BI 查询的数据库连接。
type configuredDatabase struct {
	db     *sql.DB
	driver string
	close  func()
}

// Close 释放独立数据源连接，宿主复用连接不执行关闭。
func (d *configuredDatabase) Close() {
	if d != nil && d.close != nil {
		d.close()
	}
}

// reportConnection 为报表借用单条连接，确保时间分组和筛选使用同一时区，归还前恢复宿主设置。
func (d *configuredDatabase) reportConnection(ctx context.Context, zone string) (*sql.Conn, func(), error) {
	read, set := "SELECT @@session.time_zone", "SET SESSION time_zone = ?"
	if d.driver == "postgres" {
		read, set = "SHOW TimeZone", "SELECT set_config('TimeZone', $1, false)"
	} else if zone == "UTC" {
		zone = "+00:00"
	}
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	var previous string
	if err = conn.QueryRowContext(ctx, read).Scan(&previous); err != nil { //nolint:forbidigo // 读取当前会话设置以便归还连接时恢复。
		_ = conn.Close()
		return nil, nil, err
	}
	if previous == zone {
		return conn, func() { _ = conn.Close() }, nil
	}
	restore := func() {
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if _, restoreErr := conn.ExecContext(restoreCtx, set, previous); restoreErr != nil { //nolint:forbidigo // 恢复固定会话设置，无法恢复时丢弃物理连接。
			_ = conn.Raw(func(any) error { return driver.ErrBadConn }) //nolint:forbidigo // database/sql 的 Raw 通过 ErrBadConn 丢弃连接，不执行 SQL。
		}
		_ = conn.Close()
	}
	if _, err = conn.ExecContext(ctx, set, zone); err != nil { //nolint:forbidigo // 只设置当前连接、时区值通过参数绑定。
		restore()
		return nil, nil, err
	}
	return conn, restore, nil
}

// configuredSourceModel 将请求模型解析为数据库已发现且可执行的语义定义。
func configuredSourceModel(input *adminv1.BiSourceModel, discovered []*adminv1.BiSourceSchemaTable, driver string) (dto.ConfiguredSourceSchema, error) {
	if input.GetBaseTable() == "" || len(input.GetTables()) == 0 || len(input.GetTables()) > 8 {
		return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("请选择1到8张数据表并指定事实表")
	}
	discoveredByKey := make(map[string]*adminv1.BiSourceSchemaTable, len(discovered))
	for _, table := range discovered {
		discoveredByKey[table.GetKey()] = table
	}
	model := dto.ConfiguredSourceSchema{BaseTable: input.GetBaseTable(), ReportTimezone: input.GetReportTimezone()}
	if model.ReportTimezone != "" {
		if _, err := time.LoadLocation(model.ReportTimezone); err != nil || model.ReportTimezone == "Local" {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("请选择有效的 IANA 报表时区")
		}
	}
	selected := make(map[string]*adminv1.BiSourceSchemaTable, len(input.GetTables()))
	columns := make(map[string]map[string]*adminv1.BiSourceSchemaColumn, len(input.GetTables()))
	for _, table := range input.GetTables() {
		metadata := discoveredByKey[table.GetKey()]
		if metadata == nil {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("选中的数据表已不存在，请重新发现表结构")
		}
		if _, exists := selected[table.GetKey()]; exists {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("数据表不能重复选择")
		}
		if table.GetTenantColumn() != "" && findSchemaColumn(metadata, table.GetTenantColumn()) == nil {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("租户隔离字段不属于选中的数据表")
		}
		selected[table.GetKey()] = metadata
		columns[table.GetKey()] = make(map[string]*adminv1.BiSourceSchemaColumn, len(metadata.GetColumns()))
		for _, column := range metadata.GetColumns() {
			columns[table.GetKey()][column.GetName()] = column
		}
		fields := make(map[string]bi.FieldType, len(metadata.GetColumns()))
		for _, column := range metadata.GetColumns() {
			fields[column.GetName()] = sourceFieldType(column.GetDataType())
		}
		if table.GetProjectColumn() != "" && (table.GetProjectColumn() == table.GetTenantColumn() || fields[table.GetTenantColumn()] != bi.FieldTypeNumber || fields[table.GetProjectColumn()] != bi.FieldTypeNumber) {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("项目隔离需要不同的数字型租户和项目字段")
		}
		model.Tables = append(model.Tables, dto.ConfiguredSourceTable{Fields: fields, Key: table.GetKey(), SchemaName: metadata.GetSchemaName(), Name: metadata.GetName(), TenantColumn: table.GetTenantColumn(), ProjectColumn: table.GetProjectColumn(), X: table.GetX(), Y: table.GetY()})
	}
	if selected[model.BaseTable] == nil {
		return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("事实表必须包含在选中的数据表中")
	}
	if len(input.GetRelations()) != len(model.Tables)-1 {
		return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("每张维度表都必须与事实表建立一条关系")
	}
	parents := make(map[string]int, len(model.Tables))
	children := make(map[string][]string, len(model.Tables))
	for _, relation := range input.GetRelations() {
		leftTable := selected[relation.GetLeftTable()]
		rightTable := selected[relation.GetRightTable()]
		leftColumn := columns[relation.GetLeftTable()][relation.GetLeftColumn()]
		rightColumn := columns[relation.GetRightTable()][relation.GetRightColumn()]
		if leftTable == nil || rightTable == nil || relation.GetLeftTable() == relation.GetRightTable() || leftColumn == nil || rightColumn == nil {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("表关联必须引用已选表中的有效字段")
		}
		// Doris 元数据不返回唯一索引标记，project_id / user_id 等语义唯一键无法标记，
		// 对 Doris 驱动跳过唯一性校验，仅保留类型兼容检查。
		uniqueOK := rightColumn.GetUnique() || driver == "doris"
		if !uniqueOK || !compatibleSourceTypes(leftColumn.GetDataType(), rightColumn.GetDataType()) {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("维度表关联字段必须唯一且与事实表字段类型兼容")
		}
		joinType := strings.ToLower(relation.GetJoinType())
		if joinType != "inner" && joinType != "left" {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("只支持 inner 和 left 关联")
		}
		parents[relation.GetRightTable()]++
		if parents[relation.GetRightTable()] > 1 || relation.GetRightTable() == model.BaseTable {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("关系图必须是以事实表为根的树")
		}
		children[relation.GetLeftTable()] = append(children[relation.GetLeftTable()], relation.GetRightTable())
		model.Relations = append(model.Relations, dto.ConfiguredSourceRelation{LeftTable: relation.GetLeftTable(), LeftColumn: relation.GetLeftColumn(), RightTable: relation.GetRightTable(), RightColumn: relation.GetRightColumn(), JoinType: joinType})
	}
	reachable := map[string]bool{model.BaseTable: true}
	for changed := true; changed; {
		changed = false
		for parent, targets := range children {
			if !reachable[parent] {
				continue
			}
			for _, target := range targets {
				if !reachable[target] {
					reachable[target] = true
					changed = true
				}
			}
		}
	}
	if len(reachable) != len(selected) {
		return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("所有维度表都必须从事实表连通")
	}
	fieldCodes := make(map[string]struct{}, len(input.GetDimensions())+len(input.GetMeasures()))
	for _, dimension := range input.GetDimensions() {
		field := columns[dimension.GetTable()][dimension.GetColumn()]
		fieldType := bi.FieldType(strings.ToLower(dimension.GetType()))
		databaseType := strings.ToLower(field.GetDataType())
		// 重新保存旧模型时，将曾归为日期的纯时刻字段修正为文本维度。
		if fieldType == bi.FieldTypeDate && isSourceClockType(databaseType) {
			fieldType = bi.FieldTypeString
		}
		physicalType := sourceFieldType(databaseType)
		if fieldType == bi.FieldTypeUnixMillis && (strings.HasPrefix(databaseType, "bigint") || databaseType == "int8") {
			physicalType = bi.FieldTypeUnixMillis
		}
		if selected[dimension.GetTable()] == nil || field == nil || validateSourceField(dimension.GetCode(), dimension.GetName(), dimension.GetColumn(), fieldType) != nil || physicalType != fieldType {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("语义维度必须映射到已选表中的同类型字段")
		}
		if _, exists := fieldCodes[dimension.GetCode()]; exists {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("语义字段编码不能重复")
		}
		fieldCodes[dimension.GetCode()] = struct{}{}
		mapped := dto.ConfiguredSourceDimension{Code: dimension.GetCode(), Name: dimension.GetName(), Type: fieldType, Filterable: dimension.GetFilterable(), Table: dimension.GetTable(), Column: dimension.GetColumn()}
		if fieldType == bi.FieldTypeDate {
			mapped.DatabaseType = databaseType
		}
		if hierarchy := dimension.GetHierarchy(); hierarchy != nil {
			var relation dto.ConfiguredSourceRelation
			for _, item := range model.Relations {
				if item.RightTable == mapped.Table {
					relation = item
					break
				}
			}
			parent := columns[mapped.Table][hierarchy.GetParentColumn()]
			id := columns[mapped.Table][relation.RightColumn]
			if fieldType != bi.FieldTypeString || relation.LeftTable != model.BaseTable || relation.JoinType != "left" || parent == nil || id == nil ||
				parent.GetName() == id.GetName() || !strings.Contains(strings.ToLower(id.GetDataType()), "int") || !strings.EqualFold(parent.GetDataType(), id.GetDataType()) {
				return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("层级维度需要左连接事实表、字符串名称和相同类型的整数父子编号")
			}
			root := hierarchy.GetRootId()
			if root != "" {
				id, err := strconv.ParseInt(root, 10, 64)
				if err != nil || id < 0 {
					return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("BI 层级根编号必须为非负整数")
				}
				root = strconv.FormatInt(id, 10)
			}
			mapped.Hierarchy = &dto.ConfiguredSourceHierarchy{ParentColumn: parent.GetName(), RootID: root}
		}
		model.Dimensions = append(model.Dimensions, mapped)
	}
	if len(input.GetMeasures()) == 0 {
		return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("至少配置一个语义指标")
	}
	metricNames := make(map[string]bool, len(input.GetMeasures()))
	fields := model.Tables[findModelTable(model.Tables, model.BaseTable)].Fields
	for _, measure := range input.GetMeasures() {
		if !biSourceIdentifierPattern.MatchString(measure.GetCode()) || measure.GetName() == "" || strings.TrimSpace(measure.GetName()) != measure.GetName() || len([]rune(measure.GetName())) > 128 || len([]rune(measure.GetUnit())) > 32 || measure.GetType() != "number" {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("公共指标编码、名称、单位或类型无效")
		}
		if _, exists := fieldCodes[measure.GetCode()]; exists || metricNames[measure.GetName()] {
			return dto.ConfiguredSourceSchema{}, errorsx.InvalidArgument("同一数据源的指标编码和名称不能重复")
		}
		expression, err := queryCompiler.Parse(measure.GetExpression(), fields)
		if err != nil {
			return dto.ConfiguredSourceSchema{}, errorsx.WithMessageKey(errorsx.InvalidArgument("公共指标公式无效: "+measure.GetCode()), "bi.source.error.measure_formula_invalid", map[string]string{"Code": measure.GetCode()}).WithCause(err)
		}
		fieldCodes[measure.GetCode()] = struct{}{}
		metricNames[measure.GetName()] = true
		model.Measures = append(model.Measures, dto.ConfiguredSourceMeasure{Code: measure.GetCode(), Name: measure.GetName(), Type: bi.FieldTypeNumber, Expression: expression.Canonical(), Unit: measure.GetUnit()})
	}
	return model, nil
}

// hasConfiguredSourceModel 判断数据源是否包含可执行的模型定义。
func hasConfiguredSourceModel(schemaJSON string) bool {
	var model dto.ConfiguredSourceSchema
	if json.Unmarshal([]byte(schemaJSON), &model) != nil {
		return false
	}
	return model.BaseTable != "" && len(model.Tables) > 0 && len(model.Measures) > 0
}

// marshalConfiguredSourceModel 序列化语义模型并限制数据库文本字段大小。
func marshalConfiguredSourceModel(model dto.ConfiguredSourceSchema) ([]byte, error) {
	encoded, err := json.Marshal(model)
	if err != nil {
		return nil, errorsx.Internal("生成数据源语义模型失败").WithCause(err)
	}
	if len(encoded) > 4<<20 {
		return nil, errorsx.InvalidArgument("数据源语义模型超过大小限制")
	}
	return encoded, nil
}

// findSchemaTable 按发现接口返回的结构标识查询表结构。
func findSchemaTable(tables []*adminv1.BiSourceSchemaTable, key string) *adminv1.BiSourceSchemaTable {
	for _, table := range tables {
		if table.GetKey() == key {
			return table
		}
	}
	return nil
}

// findModelTable 查询语义模型中指定表的位置。
func findModelTable(tables []dto.ConfiguredSourceTable, key string) int {
	for index, table := range tables {
		if table.Key == key {
			return index
		}
	}
	return -1
}

// findSchemaColumn 按字段名查询数据库列元数据。
func findSchemaColumn(table *adminv1.BiSourceSchemaTable, name string) *adminv1.BiSourceSchemaColumn {
	for _, column := range table.GetColumns() {
		if column.GetName() == name {
			return column
		}
	}
	return nil
}

// sourceFieldType 将数据库类型映射为 BI 字段类型。
func sourceFieldType(value string) bi.FieldType {
	value = strings.ToLower(value)
	switch {
	case strings.Contains(value, "int"), strings.Contains(value, "decimal"), strings.Contains(value, "numeric"), strings.Contains(value, "real"), strings.Contains(value, "double"), strings.Contains(value, "float"):
		return bi.FieldTypeNumber
	case isSourceClockType(value):
		return bi.FieldTypeString
	case strings.Contains(value, "date"), strings.Contains(value, "time"):
		return bi.FieldTypeDate
	default:
		return bi.FieldTypeString
	}
}

// isSourceClockType 识别发现与结果元数据中的纯时刻类型。
func isSourceClockType(value string) bool {
	return value == "time" || value == "timetz" || strings.HasPrefix(value, "time ")
}

// compatibleSourceTypes 判断关联字段是否属于相同的数据库类型类别。
func compatibleSourceTypes(left, right string) bool {
	if isSourceClockType(strings.ToLower(left)) != isSourceClockType(strings.ToLower(right)) {
		return false
	}
	return sourceFieldType(left) == sourceFieldType(right)
}

// validateSourceField 校验语义模型中单个字段定义：编码、名称、物理列必填且标识符合法，类型限定在支持的取值内。
func validateSourceField(code, name, column string, fieldType bi.FieldType) error {
	if code == "" || name == "" || column == "" {
		return errorsx.InvalidArgument("字段编码、名称和物理列不能为空")
	}
	if !biSourceIdentifierPattern.MatchString(code) || !biSourceIdentifierPattern.MatchString(column) {
		return errorsx.InvalidArgument("字段编码或物理列名不合法")
	}
	if fieldType != bi.FieldTypeString && fieldType != bi.FieldTypeNumber && fieldType != bi.FieldTypeDate && fieldType != bi.FieldTypeUnixMillis {
		return errorsx.InvalidArgument("字段类型不支持")
	}
	return nil
}

// normalizeMaxRows 将数据源单次查询的返回行数收敛到安全区间，缺省 100 行、上限 1000 行，避免误配导致全表拉取。
func normalizeMaxRows(maxRows int32) int32 {
	if maxRows <= 0 {
		return 100
	}
	if maxRows > 1000 {
		return 1000
	}
	return maxRows
}

// sourceName 返回服务端命名客户端编码，独立连接不绑定服务端客户端。
func sourceName(form *adminv1.BiSourceForm) string {
	if form.GetSourceName() != "" {
		return form.GetSourceName()
	}
	if form.GetHost() == "" {
		return form.GetCode()
	}
	return ""
}

// supportedSourceDriver 判断独立数据库连接的驱动类型是否在支持范围内（MySQL、Doris、TiDB、PostgreSQL）。
func supportedSourceDriver(value string) bool {
	switch strings.ToLower(value) {
	case "mysql", "doris", "tidb", "postgres":
		return true
	default:
		return false
	}
}

// toBiSource 将数据源模型转换为管理接口响应。
func toBiSource(item *models.BiSource) *adminv1.BiSource {
	return &adminv1.BiSource{
		Id: item.ID, TenantId: item.TenantID, Code: item.Code, Name: item.Name, Description: item.Description,
		SourceName: item.SourceName, Driver: item.Driver, Host: item.Host, Port: item.Port, DatabaseName: item.DatabaseName, Username: item.Username, PasswordConfigured: item.Password != "", SslMode: item.SslMode, SchemaName: item.SchemaName, TableName: item.TableName_, TenantColumn: item.TenantColumn,
		SchemaJson: item.SchemaJSON, Status: item.Status, Version: item.Version, MaxRows: item.MaxRows, ModelConfigured: hasConfiguredSourceModel(item.SchemaJSON), TableCount: configuredSourceTableCount(item.SchemaJSON),
		CreatedAt: item.CreatedAt.Format(time.RFC3339), UpdatedAt: item.UpdatedAt.Format(time.RFC3339),
	}
}

// configuredSourceTableCount 返回语义模型选中的表数量。
func configuredSourceTableCount(schemaJSON string) int32 {
	var model dto.ConfiguredSourceSchema
	if json.Unmarshal([]byte(schemaJSON), &model) != nil {
		return 0
	}
	return int32(len(model.Tables))
}

// findSourceTableDataTarget 从重新发现的表结构中校验预览目标和租户字段。
func findSourceTableDataTarget(tables []*adminv1.BiSourceSchemaTable, tableKey, tenantColumn string) (*adminv1.BiSourceSchemaTable, error) {
	var table *adminv1.BiSourceSchemaTable
	for _, item := range tables {
		if item.GetKey() == tableKey {
			table = item
			break
		}
	}
	if table == nil {
		return nil, errorsx.InvalidArgument("表结构不存在或已变化")
	}
	if tenantColumn == "" {
		return table, nil
	}
	for _, column := range table.GetColumns() {
		if column.GetName() == tenantColumn {
			return table, nil
		}
	}
	return nil, errorsx.InvalidArgument("租户字段不存在或已变化")
}

// pageSourceTableData 执行白名单表字段上的只读计数和分页查询。
func pageSourceTableData(ctx context.Context, database *configuredDatabase, table *adminv1.BiSourceSchemaTable, tenantColumn string, tenantID, pageNum, pageSize int64) (*adminv1.PageBiSourceTableDataResponse, error) {
	if pageNum < 1 || pageNum > 1000000 || pageSize < 1 || pageSize > 100 {
		return nil, errorsx.InvalidArgument("分页参数无效")
	}
	columns := table.GetColumns()
	if len(columns) == 0 {
		return nil, errorsx.InvalidArgument("表结构没有可预览字段")
	}
	for _, column := range columns {
		if !biSourceIdentifierPattern.MatchString(column.GetName()) {
			return nil, errorsx.InvalidArgument("表字段标识不合法")
		}
	}
	tableName := queryCompiler.QuoteSourceTable(database.driver, table.GetSchemaName(), table.GetName())
	whereSQL := ""
	args := make([]any, 0, 3)
	if tenantColumn != "" {
		whereSQL = " WHERE " + queryCompiler.QuoteSourceIdentifier(database.driver, tenantColumn) + " = " + queryCompiler.Placeholder(database.driver, 1)
		args = append(args, tenantID)
	}
	var total int64
	err := database.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tableName+whereSQL, args...).Scan(&total) //nolint:forbidigo // 表和字段来自重新发现白名单，租户值使用参数绑定。
	if err != nil {
		return nil, errorsx.Internal("统计 BI 表数据失败").WithCause(err)
	}
	if total > math.MaxInt32 {
		return nil, errorsx.InvalidArgument("数据总数超过接口支持范围")
	}
	orderColumn := columns[0].GetName()
	for _, column := range columns {
		if column.GetPrimaryKey() {
			orderColumn = column.GetName()
			break
		}
	}
	selectParts := make([]string, 0, len(columns))
	for _, column := range columns {
		selectParts = append(selectParts, queryCompiler.QuoteSourceIdentifier(database.driver, column.GetName()))
	}
	limitIndex := len(args) + 1
	offsetIndex := limitIndex + 1
	args = append(args, pageSize, (pageNum-1)*pageSize)
	queryText := "SELECT " + strings.Join(selectParts, ", ") + " FROM " + tableName + whereSQL + " ORDER BY " + queryCompiler.QuoteSourceIdentifier(database.driver, orderColumn) + " LIMIT " + queryCompiler.Placeholder(database.driver, limitIndex) + " OFFSET " + queryCompiler.Placeholder(database.driver, offsetIndex)
	var rows *sql.Rows
	rows, err = database.db.QueryContext(ctx, queryText, args...) //nolint:forbidigo // 表和字段来自重新发现白名单，分页值使用参数绑定。
	if err != nil {
		return nil, errorsx.Internal("查询 BI 表数据失败").WithCause(err)
	}
	defer func() { _ = rows.Close() }()
	result := &adminv1.PageBiSourceTableDataResponse{Columns: columns, Total: int32(total)}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(values))
		for index := range values {
			pointers[index] = &values[index]
		}
		if err = rows.Scan(pointers...); err != nil {
			return nil, errorsx.Internal("读取 BI 表数据失败").WithCause(err)
		}
		row := &adminv1.BiSourceTableDataRow{Values: make([]string, 0, len(values))}
		for _, value := range values {
			row.Values = append(row.Values, formatConfiguredValue(value))
		}
		result.Rows = append(result.Rows, row)
	}
	if err = rows.Err(); err != nil {
		return nil, errorsx.Internal("遍历 BI 表数据失败").WithCause(err)
	}
	return result, nil
}

// decodeExecution 读取当前闭合执行定义，不解释旧版本契约。
func decodeExecution(value string) (*dto.CardExecution, error) {
	var execution dto.CardExecution
	err := json.Unmarshal([]byte(value), &execution)
	if err != nil || execution.Version != 1 {
		return nil, errorsx.Conflict("卡片执行定义尚未生成，请重新问数保存")
	}
	return &execution, nil
}

// bindExecutionParameters 只从受信身份、保存的过滤配置和当前时间取得参数。
func bindExecutionParameters(execution *dto.CardExecution, spec bi.QuerySpec, scope bi.Scope, days int32, now time.Time) ([]any, error) {
	if execution.Kind == "configured_sql" && (execution.ProjectCount != scope.ProjectCount() || execution.AllTenants != scope.AllTenants || scope.ProjectID < 0 || scope.ProjectID > 0 && len(scope.ProjectIDs) > 0) {
		return nil, errorsx.PermissionDenied("BI 执行项目范围不匹配")
	}
	var err error
	if execution.ReportTimezone != "" {
		var location *time.Location
		location, err = time.LoadLocation(execution.ReportTimezone)
		if err != nil {
			return nil, errorsx.Conflict("BI 报表时区无效").WithCause(err)
		}
		now = now.In(location)
	}
	var start, end string
	start, end, err = executionTimeRange(spec, days, now, execution.TimeRangeInstant)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, len(execution.Parameters))
	for index, parameter := range execution.Parameters {
		if parameter.Position != index+1 {
			return nil, errorsx.Internal("执行参数顺序无效")
		}
		switch parameter.Kind {
		case "scope":
			switch parameter.Field {
			case "tenant_id":
				args = append(args, scope.TenantID)
			case "project_id":
				projectID := scope.ProjectID
				if len(scope.ProjectIDs) > 0 && parameter.ValueIndex >= 0 && parameter.ValueIndex < len(scope.ProjectIDs) {
					projectID = scope.ProjectIDs[parameter.ValueIndex]
				}
				if execution.ProjectCount <= 0 || parameter.ValueIndex < 0 || parameter.ValueIndex >= execution.ProjectCount || projectID <= 0 {
					return nil, errorsx.PermissionDenied("BI 执行项目范围无效")
				}
				args = append(args, projectID)
			default:
				return nil, errorsx.Internal("执行身份参数无效")
			}
		case "hierarchy_root":
			args = append(args, parameter.RootID)
		case "filter":
			if parameter.FilterIndex < 0 || parameter.FilterIndex >= len(spec.Filters) || parameter.ValueIndex < 0 || parameter.ValueIndex >= len(spec.Filters[parameter.FilterIndex].Values) {
				return nil, errorsx.Internal("执行过滤参数无效")
			}
			value := spec.Filters[parameter.FilterIndex].Values[parameter.ValueIndex]
			if parameter.Contains {
				value = "%" + value + "%"
			}
			args = append(args, value)
		case "time_enabled":
			value := 0
			if start != "" && end != "" {
				value = 1
			}
			args = append(args, value)
		case "time_start", "time_end":
			var value any
			if start != "" && end != "" {
				bound := start
				if parameter.Kind == "time_end" {
					bound = end
				}
				if execution.TimeRangeUnixMillis {
					var point time.Time
					point, err = time.Parse(time.DateTime+".999999", bound)
					if err != nil {
						return nil, err
					}
					millis := point.UnixMilli()
					// 左闭右开区间将非整毫秒的边界向上取整，闭区间结束向下取整。
					if (parameter.Kind == "time_start" || spec.TimeRange != nil && spec.TimeRange.EndExclusive) && point.Nanosecond()%int(time.Millisecond) != 0 {
						millis++
					}
					value = millis
				} else {
					if execution.TimeRangeInstant && execution.Driver == "postgres" {
						bound += "+00:00"
					}
					value = bound
				}
			}
			args = append(args, value)
		case "time_override":
			value := 0
			if days != 0 {
				value = 1
			}
			args = append(args, value)
		default:
			return nil, errorsx.Internal("执行参数来源无效")
		}
	}
	return args, nil
}

// executionTimeRange 使用报表日历计算边界，实际时刻在绑定前才转换为 UTC。
func executionTimeRange(spec bi.QuerySpec, days int32, now time.Time, instant bool) (string, string, error) {
	const preciseLayout = time.DateTime + ".999999"
	format := func(value time.Time) string {
		if instant {
			value = value.UTC()
		}
		return value.Format(preciseLayout)
	}
	if days != 0 {
		if days != 7 && days != 30 {
			return "", "", errorsx.InvalidArgument("仅支持卡片配置、近7日或近30日")
		}
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		end := today.AddDate(0, 0, 1)
		if spec.TimeRange == nil || !spec.TimeRange.EndExclusive {
			end = end.Add(-time.Microsecond)
		}
		return format(today.AddDate(0, 0, 1-int(days))), format(end), nil
	}
	if spec.TimeRange == nil {
		return "", "", nil
	}
	resolve := func(value string) (string, error) {
		value = strings.TrimSpace(value)
		point, relative, err := resolveRelativeTime(value, now)
		if err != nil {
			return "", err
		}
		if !instant && !spec.TimeRange.EndExclusive {
			if relative {
				return point.Format(time.DateTime), nil
			}
			return value, nil
		}
		if !relative {
			point, err = parseBICalendarTime(value, now.Location(), instant)
			if err != nil {
				return "", err
			}
		}
		return format(point), nil
	}
	start, err := resolve(spec.TimeRange.Start)
	if err != nil {
		return "", "", err
	}
	var end string
	end, err = resolve(spec.TimeRange.End)
	if err != nil {
		return "", "", err
	}
	// 归一化后的边界按 UTC 或无时区日历排序，保留数据库支持的微秒精度。
	if spec.TimeRange.EndExclusive && end <= start {
		return "", "", errorsx.InvalidArgument("BI 时间范围结束必须晚于开始")
	}
	return start, end, nil
}

// parseBICalendarTime 校验日历边界，实际时刻允许显式偏移以区分回拨时的同名时刻。
func parseBICalendarTime(value string, location *time.Location, instant bool) (time.Time, error) {
	if instant {
		for _, layout := range []string{time.RFC3339Nano, time.DateTime + "Z07:00"} {
			if parsed, err := time.Parse(layout, value); err == nil {
				return parsed, nil
			}
		}
	} else {
		location = time.UTC
	}
	for _, layout := range []string{time.DateOnly, time.DateTime, "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, value, location); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, errorsx.InvalidArgument("BI 时间范围请使用日期或日期时间")
}

// reviseSourceModel 使指标身份沿用单调源版本，画布坐标不影响查询结构修订。
func reviseSourceModel(old, candidate dto.ConfiguredSourceSchema, version int32) dto.ConfiguredSourceSchema {
	candidate.Measures = slices.Clone(candidate.Measures)
	for index, metric := range candidate.Measures {
		metric.Revision = int64(version)
		for _, previous := range old.Measures {
			if previous.Code == metric.Code && previous.Name == metric.Name && previous.Type == metric.Type && previous.Expression == metric.Expression && previous.Unit == metric.Unit {
				metric.Revision = previous.Revision
				break
			}
		}
		candidate.Measures[index] = metric
	}
	candidate.ModelRevision = old.ModelRevision
	if sourceStructureHash(old) != sourceStructureHash(candidate) {
		candidate.ModelRevision++
	}
	return candidate
}

// sourceStructureHash 排除指标、修订和画布位置，只比较影响查询结构与元数据的内容。
func sourceStructureHash(model dto.ConfiguredSourceSchema) string {
	model.ModelRevision = 0
	model.Measures = nil
	model.Tables = slices.Clone(model.Tables)
	for index := range model.Tables {
		model.Tables[index].X, model.Tables[index].Y = 0, 0
	}
	payload, _ := json.Marshal(model) // 结构只包含 JSON 原生值，不存在无法序列化的字段。
	return hashSchema(string(payload))
}

// modelImpact 计算公共定义差异，影响资源数量由仓储分析补充。
func modelImpact(old, candidate dto.ConfiguredSourceSchema, version int32) *adminv1.BiModelImpact {
	impact := &adminv1.BiModelImpact{SourceVersion: version}
	for _, metric := range candidate.Measures {
		var previous *adminv1.BiSourceMeasure
		for _, before := range old.Measures {
			if before.Code == metric.Code {
				previous = toProtoSourceMeasure(before)
				break
			}
		}
		if previous == nil || previous.Revision != metric.Revision {
			impact.Changes = append(impact.Changes, &adminv1.BiMetricDifference{Before: previous, After: toProtoSourceMeasure(metric)})
		}
	}
	for _, metric := range old.Measures {
		if !slices.ContainsFunc(candidate.Measures, func(item dto.ConfiguredSourceMeasure) bool { return item.Code == metric.Code }) {
			impact.Changes = append(impact.Changes, &adminv1.BiMetricDifference{Before: toProtoSourceMeasure(metric)})
		}
	}
	return impact
}

// executionMatchesModel 比较实际查询结构及所选指标身份，不用连接密码版本判断过期。
func executionMatchesModel(execution *dto.CardExecution, model dto.ConfiguredSourceSchema) bool {
	if execution == nil || execution.ModelRevision != model.ModelRevision {
		return false
	}
	for _, selected := range execution.Metrics {
		if !slices.ContainsFunc(model.Measures, func(metric dto.ConfiguredSourceMeasure) bool {
			return metric.Code == selected.Code && metric.Revision == selected.Revision
		}) {
			return false
		}
	}
	return true
}

// toProtoSourceMeasure 转换有权管理源模型的指标定义。
func toProtoSourceMeasure(metric dto.ConfiguredSourceMeasure) *adminv1.BiSourceMeasure {
	return &adminv1.BiSourceMeasure{Code: metric.Code, Name: metric.Name, Type: string(metric.Type), Expression: metric.Expression, Unit: metric.Unit, Revision: metric.Revision}
}

// openConfiguredSource 打开配置数据源；绑定宿主客户端时复用现有连接。
func openConfiguredSource(ctx context.Context, clients map[string]*databaseGorm.Client, item *models.BiSource, password string) (*configuredDatabase, error) {
	var err error
	if item.Host == "" {
		client := clients[item.SourceName]
		if client == nil || client.DB == nil {
			return nil, errorsx.WithMessageKey(errorsx.InvalidArgument(fmt.Sprintf("BI 数据源绑定的数据库客户端不存在: %s", item.SourceName)), "bi.source.error.client_missing", map[string]string{"Name": item.SourceName})
		}
		var db *sql.DB
		db, err = client.DB.DB()
		if err != nil {
			return nil, errorsx.Internal("获取 BI 数据库连接失败").WithCause(err)
		}
		return &configuredDatabase{db: db, driver: client.Driver(), close: func() {}}, nil
	}
	var db *sql.DB
	db, err = dbconn.Open(dbconn.Config{Driver: item.Driver, Host: item.Host, Port: item.Port, DatabaseName: item.DatabaseName, Username: item.Username, SSLMode: item.SslMode}, password)
	if err != nil {
		return nil, errorsx.InvalidArgument("打开 BI 数据源失败").WithCause(err)
	}
	closeDB := func() { _ = db.Close() }
	if err = dbconn.Ping(ctx, db); err != nil {
		closeDB()
		return nil, errorsx.InvalidArgument("连接 BI 数据源失败").WithCause(err)
	}
	return &configuredDatabase{db: db, driver: strings.ToLower(item.Driver), close: closeDB}, nil
}

// discoverSourceTables 读取已连接数据库中可用于建模的表、字段及其注释。
func discoverSourceTables(ctx context.Context, database *configuredDatabase, item *models.BiSource) ([]*adminv1.BiSourceSchemaTable, error) {
	schemaName := item.SchemaName
	var err error
	if schemaName == "" {
		if strings.EqualFold(database.driver, "postgres") {
			err = database.db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schemaName) //nolint:forbidigo // 读取当前连接的默认 Schema，不接收用户 SQL。
			if err != nil {
				return nil, errorsx.Internal("读取当前数据库 Schema 失败").WithCause(err)
			}
		} else {
			schemaName = item.DatabaseName
			if schemaName == "" {
				err = database.db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schemaName) //nolint:forbidigo // 读取当前连接的默认数据库，不接收用户 SQL。
				if err != nil {
					return nil, errorsx.Internal("读取当前数据库名称失败").WithCause(err)
				}
			}
		}
	}
	if schemaName == "" {
		return nil, errorsx.InvalidArgument("无法确定数据库 Schema，请在连接配置中填写")
	}
	var db *gorm.DB
	db, err = dbmeta.Bind(database.db, database.driver)
	if err != nil {
		return nil, errorsx.Internal("初始化数据库元数据查询失败").WithCause(err)
	}
	var physicalTables []dbmeta.Table
	physicalTables, err = dbmeta.ListTables(ctx, db, database.driver, dbmeta.TableScope{Schema: schemaName, IncludeViews: true, Limit: 500})
	if err != nil {
		return nil, errorsx.Internal("读取数据库表结构失败").WithCause(err)
	}
	tables := make([]*adminv1.BiSourceSchemaTable, 0, len(physicalTables))
	byName := make(map[string]*adminv1.BiSourceSchemaTable, len(physicalTables))
	tableNames := make([]string, 0, len(physicalTables))
	for _, physical := range physicalTables {
		if !biSourceIdentifierPattern.MatchString(physical.SchemaName) || !biSourceIdentifierPattern.MatchString(physical.TableName) {
			continue
		}
		table := &adminv1.BiSourceSchemaTable{Key: sourceTableKey(physical.SchemaName, physical.TableName), SchemaName: physical.SchemaName, Name: physical.TableName, TableType: physical.Type, Comment: physical.TableComment}
		tables = append(tables, table)
		byName[physical.TableName] = table
		tableNames = append(tableNames, physical.TableName)
	}
	var physicalColumns []dbmeta.Column
	physicalColumns, err = dbmeta.ListColumns(ctx, db, database.driver, schemaName, tableNames, false)
	if err != nil {
		return nil, errorsx.Internal("读取数据库字段结构失败").WithCause(err)
	}
	columnsByName := make(map[string]map[string]*adminv1.BiSourceSchemaColumn)
	for _, physical := range physicalColumns {
		if !biSourceIdentifierPattern.MatchString(physical.Name) {
			continue
		}
		table := byName[physical.TableName]
		column := &adminv1.BiSourceSchemaColumn{Name: physical.Name, DataType: physical.DataType, Nullable: strings.EqualFold(physical.IsNullable, "YES"), Comment: physical.Comment}
		table.Columns = append(table.Columns, column)
		if columnsByName[physical.TableName] == nil {
			columnsByName[physical.TableName] = make(map[string]*adminv1.BiSourceSchemaColumn)
		}
		columnsByName[physical.TableName][physical.Name] = column
	}
	var constraints []dbmeta.ConstraintColumn
	constraints, err = dbmeta.ListConstraintColumns(ctx, db, schemaName, tableNames)
	if err != nil {
		return nil, errorsx.Internal("读取数据库唯一键失败").WithCause(err)
	}
	type constraintKey struct{ table, name, kind string }
	grouped := make(map[constraintKey][]string)
	for _, column := range constraints {
		key := constraintKey{column.TableName, column.ConstraintName, column.ConstraintType}
		grouped[key] = append(grouped[key], column.ColumnName)
	}
	for key, names := range grouped {
		if len(names) != 1 {
			continue
		}
		if column := columnsByName[key.table][names[0]]; column != nil {
			column.Unique = true
			column.PrimaryKey = column.PrimaryKey || key.kind == "PRIMARY KEY"
		}
	}
	return tables, nil
}

// sourceTableKey 返回数据库 Schema 与表名组成的稳定标识。
func sourceTableKey(schemaName, tableName string) string {
	return schemaName + "." + tableName
}

// executeConfiguredDefinition 执行由封闭编译器生成的参数化只读 SQL，结果保持十进制字符串与空值约定。
func executeConfiguredDefinition(ctx context.Context, database *configuredDatabase, execution *dto.CardExecution, args []any, limit int32) (bi.QueryResult, error) {
	queryText, columns := execution.SQL, execution.Columns
	var err error
	queryRows := database.db.QueryContext
	zone := execution.ReportTimezone
	if execution.TimeRangeInstant && (database.driver == "mysql" || database.driver == "tidb") {
		zone = "UTC"
	}
	if zone != "" {
		var conn *sql.Conn
		var restore func()
		conn, restore, err = database.reportConnection(ctx, zone)
		if err != nil {
			return bi.QueryResult{}, errorsx.InvalidArgument("BI 数据库不支持此报表时区").WithCause(err)
		}
		defer restore()
		queryRows = conn.QueryContext
	}
	var rows *sql.Rows
	rows, err = queryRows(ctx, queryText, args...) // 查询由白名单字段、固定聚合和参数占位符构造。
	if err != nil {
		return bi.QueryResult{}, errorsx.Internal("执行配置数据源查询失败").WithCause(err)
	}
	defer func() { _ = rows.Close() }()
	var names []string
	names, err = rows.Columns()
	if err != nil {
		return bi.QueryResult{}, errorsx.Internal("读取结果字段失败").WithCause(err)
	}
	if len(names) != len(columns) {
		return bi.QueryResult{}, errorsx.InvalidArgument("查询结果字段与指标定义不一致")
	}
	for index, name := range names {
		if name != columns[index].Code {
			return bi.QueryResult{}, errorsx.InvalidArgument("查询结果字段与指标定义不一致")
		}
	}

	var types []*sql.ColumnType
	types, err = rows.ColumnTypes()
	if err != nil {
		return bi.QueryResult{}, errorsx.Internal("读取结果类型失败").WithCause(err)
	}
	for index, column := range columns {
		actual := types[index].DatabaseTypeName()
		// 已保存执行定义可能仍把纯时刻的原始结果标为日期。
		if actual != "" && sourceFieldType(actual) != column.Type && !(column.Type == bi.FieldTypeDate && isSourceClockType(strings.ToLower(actual))) {
			return bi.QueryResult{}, errorsx.InvalidArgument("查询结果类型与公共模型不一致")
		}
	}
	values := make([][]string, 0, limit)
	for rows.Next() {
		cells := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for index := range cells {
			pointers[index] = &cells[index]
		}
		if err = rows.Scan(pointers...); err != nil {
			return bi.QueryResult{}, errorsx.Internal("读取配置数据源结果失败").WithCause(err)
		}
		row := make([]string, 0, len(cells))
		for index, value := range cells {
			if columns[index].Type == bi.FieldTypeNumber && value != nil {
				if _, ok := new(big.Rat).SetString(formatConfiguredValue(value)); !ok {
					return bi.QueryResult{}, errorsx.InvalidArgument("查询结果不是有效数值")
				}
			}
			if date, ok := value.(time.Time); ok && types[index].DatabaseTypeName() == "DATE" {
				row = append(row, date.Format(time.DateOnly))
				continue
			}
			row = append(row, formatConfiguredValue(value))
		}
		values = append(values, row)
	}
	if err = rows.Err(); err != nil {
		return bi.QueryResult{}, errorsx.Internal("遍历配置数据源结果失败").WithCause(err)
	}
	truncated := int32(len(values)) > limit
	if truncated {
		values = values[:limit]
	}
	return bi.QueryResult{Columns: columns, Rows: values, Truncated: truncated}, nil
}

// formatConfiguredValue 将数据库扫描出的任意单元格值格式化为结果字符串，统一时间与二进制类型的展示形式。
func formatConfiguredValue(value any) string {
	switch item := value.(type) {
	case nil:
		return ""
	case []byte:
		return string(item)
	case time.Time:
		return item.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(item)
	}
}
