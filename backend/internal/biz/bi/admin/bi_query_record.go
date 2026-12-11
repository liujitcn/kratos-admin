package admin

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/liujitcn/go-utils/mapper"
	"github.com/liujitcn/gorm-kit/repository"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/bi/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	"gorm.io/gorm"
)

// BiQueryRecordCase 管理当前租户和项目范围内的 BI 查询记录。
type BiQueryRecordCase struct {
	*biz.BaseCase
	biQueryRepo        *data.BiQueryRepository
	biCardRepo         *data.BiCardRepository
	baseUserRepo       *data.BaseUserRepository
	recordMapper       *mapper.CopierMapper[adminv1.BiQueryRecord, models.BiQuery]
	projectScopeLoader func(context.Context) (map[int64][]int64, error)
}

// NewBiQueryRecordCase 创建智能问数记录管理业务实例。
func NewBiQueryRecordCase(baseCase *biz.BaseCase, biQueryRepo *data.BiQueryRepository, biCardRepo *data.BiCardRepository, baseUserRepo *data.BaseUserRepository) *BiQueryRecordCase {
	return &BiQueryRecordCase{
		BaseCase:     baseCase,
		biQueryRepo:  biQueryRepo,
		biCardRepo:   biCardRepo,
		baseUserRepo: baseUserRepo,
		recordMapper: mapper.NewCopierMapper[adminv1.BiQueryRecord, models.BiQuery](),
	}
}

// PageBiQuery 分页查询当前访问范围内的 BI 查询记录。
func (c *BiQueryRecordCase) PageBiQuery(ctx context.Context, req *adminv1.PageBiQueryRequest) (*adminv1.PageBiQueryResponse, error) {
	opts, err := c.scopeOptions(ctx)
	if err != nil {
		return nil, err
	}
	query := c.biQueryRepo.Query(ctx).BiQuery
	opts = append(opts, repository.Where(query.Question.Neq("")), repository.Order(query.CreatedAt.Desc()), repository.Order(query.ID.Desc()))
	if question := strings.TrimSpace(req.GetQuestion()); question != "" {
		opts = append(opts, repository.Where(query.Question.Like("%"+question+"%")))
	}
	if req.Status != nil {
		opts = append(opts, repository.Where(query.Status.Eq(int32(req.GetStatus()))))
	}
	if req.GetSourceCode() != "" {
		opts = append(opts, repository.Where(query.SourceCode.Eq(req.GetSourceCode())))
	}
	var queries []*models.BiQuery
	var total int64
	queries, total, err = c.biQueryRepo.Page(ctx, req.GetPageNum(), req.GetPageSize(), opts...)
	if err != nil {
		return nil, err
	}
	users := c.queryUsers(ctx, queries)
	records := make([]*adminv1.BiQueryRecord, 0, len(queries))
	for _, item := range queries {
		records = append(records, c.toBiQueryRecord(item, users[item.UserID]))
	}
	return &adminv1.PageBiQueryResponse{Queries: records, Total: int32(total)}, nil
}

// GetBiQuery 查询当前访问范围内的 BI 查询记录详情。
func (c *BiQueryRecordCase) GetBiQuery(ctx context.Context, req *adminv1.GetBiQueryRequest) (*adminv1.BiQueryRecord, error) {
	opts, err := c.scopeOptions(ctx)
	if err != nil {
		return nil, err
	}
	query := c.biQueryRepo.Query(ctx).BiQuery
	opts = append(opts, repository.Where(query.ID.Eq(req.GetId())))
	var record *models.BiQuery
	record, err = c.biQueryRepo.Find(ctx, opts...)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errorsx.ResourceNotFound("智能问数记录不存在")
		}
		return nil, err
	}
	result := c.toBiQueryRecord(record, c.queryUserNames(ctx, []int64{record.UserID})[record.UserID])
	var snapshot bi.QueryResult
	if record.Status == int32(adminv1.BiQueryStatus_BI_QUERY_STATUS_SUCCESS) {
		if err = json.Unmarshal([]byte(record.ResultSnapshot), &snapshot); err != nil {
			return nil, errorsx.Internal("读取查询结果快照失败").WithCause(err)
		}
		snapshot.QueryRecordID = record.ID
		result.Result = toProtoQueryResult(snapshot)
	}
	return result, nil
}

// DeleteBiQuery 删除当前账号的智能问数记录，已保存为卡片的来源记录不允许删除。
func (c *BiQueryRecordCase) DeleteBiQuery(ctx context.Context, req *adminv1.DeleteBiQueryRequest) (*adminv1.DeleteBiQueryResponse, error) {
	opts, err := c.scopeOptions(ctx)
	if err != nil {
		return nil, err
	}
	query := c.biQueryRepo.Query(ctx).BiQuery
	opts = append(opts, repository.Where(query.ID.Eq(req.GetId())))
	if _, err = c.biQueryRepo.Find(ctx, opts...); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errorsx.ResourceNotFound("智能问数记录不存在")
		}
		return nil, err
	}
	cardQuery := c.biCardRepo.Query(ctx).BiCard
	var cards []*models.BiCard
	cards, err = c.biCardRepo.List(ctx, repository.Where(cardQuery.QueryRecordID.Eq(req.GetId())))
	if err != nil {
		return nil, err
	}
	if len(cards) > 0 {
		return nil, errorsx.InvalidArgument("该问数已保存为卡片，不可删除").WithMetadata(map[string]string{"card_id": strconv.FormatInt(cards[0].ID, 10), "card_name": cards[0].Name})
	}
	if err = c.biQueryRepo.Delete(ctx, opts...); err != nil {
		return nil, err
	}
	return &adminv1.DeleteBiQueryResponse{}, nil
}

// scopeOptions 限制查询记录的租户和项目范围，避免结果快照跨范围泄露。
func (c *BiQueryRecordCase) scopeOptions(ctx context.Context) ([]repository.QueryOption, error) {
	authInfo, err := currentProjectAuth(ctx, c.BaseCase, c.projectScopeLoader)
	if err != nil {
		return nil, err
	}
	var scope bi.Scope
	scope, err = queryScopeForAuth(authInfo)
	if err != nil {
		return nil, err
	}
	query := c.biQueryRepo.Query(ctx).BiQuery
	opts := []repository.QueryOption{repository.Where(query.TenantID.Eq(scope.TenantID), query.UserID.Eq(scope.UserID))}
	if key := projectScopeKey(scope); key != "" {
		opts = append(opts, repository.Where(query.ProjectID.Eq(0)), queryProjectScopeOption(key))
	} else if scope.ProjectID != 0 {
		opts = append(opts, repository.Where(query.ProjectID.Eq(scope.ProjectID)))
	}
	return opts, nil
}

// queryUsers 查询当前页记录所属用户的账号展示名。
func (c *BiQueryRecordCase) queryUsers(ctx context.Context, queries []*models.BiQuery) map[int64]string {
	userIDs := make([]int64, 0, len(queries))
	for _, item := range queries {
		userIDs = append(userIDs, item.UserID)
	}
	return c.queryUserNames(ctx, userIDs)
}

// queryUserNames 批量查询用户账号，去重后按用户 ID 返回。
func (c *BiQueryRecordCase) queryUserNames(ctx context.Context, userIDs []int64) map[int64]string {
	result := make(map[int64]string, len(userIDs))
	if len(userIDs) == 0 {
		return result
	}
	query := c.baseUserRepo.Query(ctx).BaseUser
	users, err := c.baseUserRepo.List(ctx, repository.Where(query.ID.In(userIDs...)))
	if err != nil {
		return result
	}
	for _, item := range users {
		result[item.ID] = item.UserName
	}
	return result
}

// toBiQueryRecord 将问数记录模型转换为管理端记录，账号展示名由调用方补充。
func (c *BiQueryRecordCase) toBiQueryRecord(item *models.BiQuery, userName string) *adminv1.BiQueryRecord {
	record := c.recordMapper.ToDTO(item)
	record.UserName = userName
	if item.ContextJSON != "" {
		var metadata dto.BiQueryRecordMetadata
		var err error
		err = json.Unmarshal([]byte(item.ContextJSON), &metadata)
		if err != nil {
			// 旧记录或其他查询类型的上下文没有图表元数据，交给前端按查询结构回退。
		} else {
			record.ChartType = metadata.ChartType
		}
	}
	return record
}
