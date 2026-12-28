package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gen"
	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	aiMemoryJobTypeExtract   = int32(basev1.AiMemoryJobType_AI_MEMORY_JOB_TYPE_EXTRACT)
	aiMemoryJobStatusPending = int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_PENDING)
	aiMemoryScopeUser        = int32(basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_USER)
	aiMemoryScopeProject     = int32(basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_PROJECT)
	aiMemoryScopeTenant      = int32(basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_TENANT)
	aiMemoryStatusCandidate  = int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_CANDIDATE)
	aiMemoryStatusActive     = int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_ACTIVE)
	aiMemoryStatusRejected   = int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_REJECTED)
	aiMemoryStatusSuperseded = int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_SUPERSEDED)
	aiMemoryStatusExpired    = int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_EXPIRED)
	aiMemoryContextMaxChars  = 4000
)

// AiMemoryCase 管理当前用户可见的 AI 长期记忆及其生命周期。
type AiMemoryCase struct {
	*biz.BaseCase
	tx                data.Transaction
	aiMemoryRepo      *data.AiMemoryRepository
	aiMemoryAuditRepo *data.AiMemoryAuditRepository
	aiMessageRepo     *data.AiMessageRepository
	aiMemoryJobRepo   *data.AiMemoryJobRepository
}

// NewAiMemoryCase 创建 AI 长期记忆业务实例。
func NewAiMemoryCase(baseCase *biz.BaseCase, tx data.Transaction, aiMemoryRepo *data.AiMemoryRepository, aiMemoryAuditRepo *data.AiMemoryAuditRepository, aiMessageRepo *data.AiMessageRepository, aiMemoryJobRepo *data.AiMemoryJobRepository) *AiMemoryCase {
	return &AiMemoryCase{BaseCase: baseCase, tx: tx, aiMemoryRepo: aiMemoryRepo, aiMemoryAuditRepo: aiMemoryAuditRepo, aiMessageRepo: aiMessageRepo, aiMemoryJobRepo: aiMemoryJobRepo}
}

// PageAiMemory 分页查询当前用户可见的 AI 长期记忆。
func (c *AiMemoryCase) PageAiMemory(ctx context.Context, req *basev1.PageAiMemoryRequest) (*basev1.PageAiMemoryResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	query := c.aiMemoryRepo.Query(ctx).AiMemory
	opts := make([]repository.QueryOption, 0, 7)
	opts = append(opts, repository.Where(query.TenantID.Eq(authInfo.TenantId)), repository.Where(aiMemoryAccessCondition(ctx, query.ScopeType, query.ScopeID, authInfo)))
	opts = append(opts, repository.Where(field.Or(query.Status.Neq(aiMemoryStatusActive), field.Or(query.ExpiresAt.IsNull(), query.ExpiresAt.Gt(time.Now())))))
	if req.GetStatus() != basev1.AiMemoryStatus_AI_MEMORY_STATUS_UNSPECIFIED {
		opts = append(opts, repository.Where(query.Status.Eq(int32(req.GetStatus()))))
	} else {
		opts = append(opts, repository.Where(query.Status.In(aiMemoryStatusCandidate, aiMemoryStatusActive)))
	}
	if req.GetScopeType() != basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_UNSPECIFIED {
		opts = append(opts, repository.Where(query.ScopeType.Eq(int32(req.GetScopeType()))))
	}
	if req.GetMemoryType() != basev1.AiMemoryType_AI_MEMORY_TYPE_UNSPECIFIED {
		opts = append(opts, repository.Where(query.MemoryType.Eq(int32(req.GetMemoryType()))))
	}
	if keyword := strings.TrimSpace(req.GetKeyword()); keyword != "" {
		pattern := "%" + keyword + "%"
		opts = append(opts, repository.Where(field.Or(query.MemoryKey.Like(pattern), query.DisplayContent.Like(pattern), query.ContentJSON.Like(pattern))))
	}
	opts = append(opts, repository.Order(query.UpdatedAt.Desc()), repository.Order(query.ID.Desc()))
	rows, total, err := c.aiMemoryRepo.Page(ctx, req.GetPageNum(), req.GetPageSize(), opts...)
	if err != nil {
		return nil, err
	}
	memories := make([]*basev1.AiMemory, 0, len(rows))
	for _, row := range rows {
		memories = append(memories, aiMemoryDTO(row))
	}
	return &basev1.PageAiMemoryResponse{Memories: memories, Total: int32(total)}, nil
}

// BuildMemoryContext 按当前用户权限、项目上下文和问题关键词构造长期记忆模型上下文。
func (c *AiMemoryCase) BuildMemoryContext(ctx context.Context, keyword string, projectID int64) (string, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return "", err
	}
	query := c.aiMemoryRepo.Query(ctx).AiMemory
	now := time.Now()
	accessCondition := field.And(query.ScopeType.Eq(aiMemoryScopeUser), query.ScopeID.Eq(authInfo.UserId))
	if projectID > 0 {
		if !aiMemoryProjectAllowed(authInfo, projectID) {
			return "", errorsx.PermissionDenied("当前用户无权访问项目记忆")
		}
		accessCondition = field.Or(accessCondition, field.And(query.ScopeType.Eq(aiMemoryScopeProject), query.ScopeID.Eq(projectID)))
	}
	if isAiMemoryTenantManager(ctx, authInfo) {
		accessCondition = field.Or(accessCondition, field.And(query.ScopeType.Eq(aiMemoryScopeTenant), query.ScopeID.Eq(authInfo.TenantId)))
	}
	opts := []repository.QueryOption{
		repository.Where(query.TenantID.Eq(authInfo.TenantId)),
		repository.Where(accessCondition),
		repository.Where(query.Status.Eq(aiMemoryStatusActive)),
		repository.Where(field.Or(query.ExpiresAt.IsNull(), query.ExpiresAt.Gt(now))),
		repository.Order(query.Importance.Desc()),
		repository.Order(query.Confidence.Desc()),
		repository.Order(query.UpdatedAt.Desc()),
		repository.Limit(8),
	}
	if terms := aiMemoryKeywordTerms(keyword); len(terms) > 0 {
		conditions := make([]field.Expr, 0, len(terms)*3)
		for _, term := range terms {
			pattern := "%" + term + "%"
			conditions = append(conditions, query.MemoryKey.Like(pattern), query.DisplayContent.Like(pattern), query.ContentJSON.Like(pattern))
		}
		opts = append(opts, repository.Where(field.Or(conditions...)))
	}
	rows, err := c.aiMemoryRepo.List(ctx, opts...)
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	contextRunes := 0
	for _, row := range rows {
		if row.DisplayContent == "" {
			continue
		}
		line := fmt.Sprintf("[%s] %s", row.MemoryKey, row.DisplayContent)
		lineRunes := []rune(line)
		if contextRunes > 0 && contextRunes+len(lineRunes)+1 > aiMemoryContextMaxChars {
			break
		}
		if contextRunes == 0 && len(lineRunes) > aiMemoryContextMaxChars {
			line = string(lineRunes[:aiMemoryContextMaxChars])
			lineRunes = lineRunes[:aiMemoryContextMaxChars]
		}
		if builder.Len() > 0 {
			builder.WriteByte('\n')
		}
		builder.WriteString(line)
		contextRunes += len(lineRunes)
	}
	return builder.String(), nil
}

// GetAiMemory 查询当前用户可见的单条 AI 长期记忆。
func (c *AiMemoryCase) GetAiMemory(ctx context.Context, req *basev1.GetAiMemoryRequest) (*basev1.GetAiMemoryResponse, error) {
	row, err := c.findOwnedAiMemory(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return &basev1.GetAiMemoryResponse{Memory: aiMemoryDTO(row)}, nil
}

// CreateAiMemory 创建用户明确要求记住的 AI 长期记忆。
func (c *AiMemoryCase) CreateAiMemory(ctx context.Context, req *basev1.CreateAiMemoryRequest) (*basev1.CreateAiMemoryResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	if err = validateAiMemoryContent(req.GetContentJson()); err != nil {
		return nil, err
	}
	if req.GetMemoryType() == basev1.AiMemoryType_AI_MEMORY_TYPE_UNSPECIFIED {
		return nil, errorsx.InvalidArgument("记忆类型不能为空")
	}
	scopeID, err := c.validateMemoryScope(ctx, authInfo, req.GetScopeType(), req.GetScopeId())
	if err != nil {
		return nil, err
	}
	sourceSessionID, sourceMessageID, sourceHash, err := c.resolveMemorySource(ctx, authInfo, req.GetSourceSessionId(), req.GetSourceMessageId(), req.GetMemoryKey(), req.GetContentJson())
	if err != nil {
		return nil, err
	}
	now := time.Now()
	row := &models.AiMemory{
		ID:              id.GenSnowflakeID(),
		TenantID:        authInfo.TenantId,
		UserID:          authInfo.UserId,
		ScopeType:       int32(req.GetScopeType()),
		ScopeID:         scopeID,
		MemoryType:      int32(req.GetMemoryType()),
		MemoryKey:       req.GetMemoryKey(),
		ContentJSON:     req.GetContentJson(),
		DisplayContent:  req.GetDisplayContent(),
		Status:          aiMemoryStatusActive,
		Confidence:      1,
		Importance:      req.GetImportance(),
		SourceSessionID: sourceSessionID,
		SourceMessageID: sourceMessageID,
		SourceHash:      sourceHash,
		Embedding:       "",
		Version:         1,
		ConfirmedBy:     authInfo.UserId,
		ConfirmedAt:     &now,
		CreatedBy:       authInfo.UserId,
		UpdatedBy:       authInfo.UserId,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if req.GetExpiresAt() != nil {
		expiresAt := req.GetExpiresAt().AsTime()
		row.ExpiresAt = &expiresAt
	}
	if err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err := c.supersedeActiveAiMemories(txCtx, row, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, "用户明确要求记住"); err != nil {
			return err
		}
		if err := c.aiMemoryRepo.Create(txCtx, row); err != nil {
			return err
		}
		return c.createAiMemoryAudit(txCtx, row, basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_CONFIRM, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, "", row.ContentJSON, "用户明确要求记住")
	}); err != nil {
		return nil, err
	}
	return &basev1.CreateAiMemoryResponse{Memory: aiMemoryDTO(row)}, nil
}

// UpdateAiMemory 更新当前用户可见的 AI 长期记忆。
func (c *AiMemoryCase) UpdateAiMemory(ctx context.Context, req *basev1.UpdateAiMemoryRequest) (*basev1.UpdateAiMemoryResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	if err = validateAiMemoryContent(req.GetContentJson()); err != nil {
		return nil, err
	}
	current, err := c.findOwnedAiMemory(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if current.Status != aiMemoryStatusActive {
		return nil, errorsx.Conflict("只有已生效的记忆可以修改")
	}
	if current.Version != req.GetVersion() {
		return nil, errorsx.Conflict("记忆已被其他操作更新，请刷新后重试")
	}
	now := time.Now()
	row := &models.AiMemory{
		ID:              id.GenSnowflakeID(),
		TenantID:        current.TenantID,
		UserID:          current.UserID,
		ScopeType:       current.ScopeType,
		ScopeID:         current.ScopeID,
		MemoryType:      current.MemoryType,
		MemoryKey:       current.MemoryKey,
		ContentJSON:     req.GetContentJson(),
		DisplayContent:  req.GetDisplayContent(),
		Status:          aiMemoryStatusActive,
		Confidence:      current.Confidence,
		Importance:      req.GetImportance(),
		SourceSessionID: current.SourceSessionID,
		SourceMessageID: current.SourceMessageID,
		SourceHash:      current.SourceHash,
		SupersedesID:    current.ID,
		Embedding:       current.Embedding,
		Version:         1,
		ConfirmedBy:     authInfo.UserId,
		ConfirmedAt:     &now,
		CreatedBy:       current.CreatedBy,
		UpdatedBy:       authInfo.UserId,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if req.GetExpiresAt() != nil {
		expiresAt := req.GetExpiresAt().AsTime()
		row.ExpiresAt = &expiresAt
	}
	if err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err = c.supersedeActiveAiMemories(txCtx, row, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, "用户更新记忆"); err != nil {
			return err
		}
		if err = c.aiMemoryRepo.Create(txCtx, row); err != nil {
			return err
		}
		return c.createAiMemoryAudit(txCtx, row, basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_UPDATE, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, current.ContentJSON, row.ContentJSON, "用户更新记忆")
	}); err != nil {
		return nil, err
	}
	return &basev1.UpdateAiMemoryResponse{Memory: aiMemoryDTO(row)}, nil
}

// DecideAiMemory 确认或拒绝当前用户的候选记忆。
func (c *AiMemoryCase) DecideAiMemory(ctx context.Context, req *basev1.DecideAiMemoryRequest) (*basev1.DecideAiMemoryResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	row, err := c.findOwnedAiMemory(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if row.Status != aiMemoryStatusCandidate || row.Version != req.GetVersion() {
		return nil, errorsx.Conflict("候选记忆状态已变化，请刷新后重试")
	}
	if req.GetDecision() == basev1.AiMemoryDecision_AI_MEMORY_DECISION_UNSPECIFIED {
		return nil, errorsx.InvalidArgument("记忆决策不能为空")
	}
	status := aiMemoryStatusRejected
	action := basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_REJECT
	if req.GetDecision() == basev1.AiMemoryDecision_AI_MEMORY_DECISION_CONFIRM {
		status = aiMemoryStatusActive
		action = basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_CONFIRM
	}
	beforeContent := row.ContentJSON
	row.Status = status
	row.Version++
	row.ConfirmedBy = authInfo.UserId
	row.ConfirmedAt = new(time.Time)
	*row.ConfirmedAt = time.Now()
	row.UpdatedBy = authInfo.UserId
	row.UpdatedAt = *row.ConfirmedAt
	if err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if status == aiMemoryStatusActive {
			if err := c.supersedeActiveAiMemories(txCtx, row, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, "候选记忆替换旧记忆"); err != nil {
				return err
			}
		}
		query := c.aiMemoryRepo.Query(txCtx).AiMemory
		result, updateErr := query.WithContext(txCtx).Where(query.ID.Eq(row.ID), query.Version.Eq(req.GetVersion()), query.Status.Eq(aiMemoryStatusCandidate)).Updates(map[string]any{
			"status":        row.Status,
			"version":       row.Version,
			"supersedes_id": row.SupersedesID,
			"confirmed_by":  row.ConfirmedBy,
			"confirmed_at":  row.ConfirmedAt,
			"updated_by":    row.UpdatedBy,
			"updated_at":    row.UpdatedAt,
		})
		if updateErr != nil {
			return updateErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("候选记忆已被其他操作更新，请刷新后重试")
		}
		return c.createAiMemoryAudit(txCtx, row, action, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, beforeContent, row.ContentJSON, req.GetReason())
	}); err != nil {
		return nil, err
	}
	return &basev1.DecideAiMemoryResponse{Memory: aiMemoryDTO(row)}, nil
}

// DeleteAiMemory 删除当前用户可见的 AI 长期记忆。
func (c *AiMemoryCase) DeleteAiMemory(ctx context.Context, req *basev1.DeleteAiMemoryRequest) (*basev1.DeleteAiMemoryResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	row, err := c.findOwnedAiMemory(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if row.Version != req.GetVersion() {
		return nil, errorsx.Conflict("记忆已被其他操作更新，请刷新后重试")
	}
	if err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err := c.createAiMemoryAudit(txCtx, row, basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_DELETE, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, row.ContentJSON, "", req.GetReason()); err != nil {
			return err
		}
		query := c.aiMemoryRepo.Query(txCtx).AiMemory
		result, deleteErr := query.WithContext(txCtx).Where(query.ID.Eq(row.ID), query.Version.Eq(req.GetVersion())).Delete()
		if deleteErr != nil {
			return deleteErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("记忆已被其他操作更新，请刷新后重试")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return &basev1.DeleteAiMemoryResponse{}, nil
}

// ClearAiMemory 清空当前用户指定作用域下的 AI 长期记忆。
func (c *AiMemoryCase) ClearAiMemory(ctx context.Context, req *basev1.ClearAiMemoryRequest) (*basev1.ClearAiMemoryResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	scopeID, err := c.validateMemoryScope(ctx, authInfo, req.GetScopeType(), req.GetScopeId())
	if err != nil {
		return nil, err
	}
	query := c.aiMemoryRepo.Query(ctx).AiMemory
	accessCondition := aiMemoryAccessCondition(ctx, query.ScopeType, query.ScopeID, authInfo)
	rows, err := c.aiMemoryRepo.List(ctx, repository.Where(query.TenantID.Eq(authInfo.TenantId)), repository.Where(accessCondition), repository.Where(query.ScopeType.Eq(int32(req.GetScopeType()))), repository.Where(query.ScopeID.Eq(scopeID)), repository.Where(query.Status.In(aiMemoryStatusCandidate, aiMemoryStatusActive)))
	if err != nil {
		return nil, err
	}
	if err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		for _, row := range rows {
			if err := c.createAiMemoryAudit(txCtx, row, basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_CLEAR, basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_USER, authInfo.UserId, row.ContentJSON, "", req.GetReason()); err != nil {
				return err
			}
		}
		if len(rows) == 0 {
			return nil
		}
		query = c.aiMemoryRepo.Query(txCtx).AiMemory
		_, err = query.WithContext(txCtx).Where(query.TenantID.Eq(authInfo.TenantId), aiMemoryAccessCondition(txCtx, query.ScopeType, query.ScopeID, authInfo), query.ScopeType.Eq(int32(req.GetScopeType())), query.ScopeID.Eq(scopeID), query.Status.In(aiMemoryStatusCandidate, aiMemoryStatusActive)).Delete()
		return err
	}); err != nil {
		return nil, err
	}
	return &basev1.ClearAiMemoryResponse{Count: int32(len(rows))}, nil
}

// PageAiMemoryAudit 分页查询当前用户可见的记忆审计记录。
func (c *AiMemoryCase) PageAiMemoryAudit(ctx context.Context, req *basev1.PageAiMemoryAuditRequest) (*basev1.PageAiMemoryAuditResponse, error) {
	row, err := c.findOwnedAiMemoryIncludingDeleted(ctx, req.GetMemoryId())
	if err != nil {
		return nil, err
	}
	auditQuery := c.aiMemoryAuditRepo.Query(ctx).AiMemoryAudit
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, err := c.aiMemoryAuditRepo.Page(ctx, req.GetPageNum(), req.GetPageSize(), repository.Where(auditQuery.TenantID.Eq(authInfo.TenantId)), repository.Where(auditQuery.MemoryID.Eq(row.ID)), repository.Order(auditQuery.CreatedAt.Desc()), repository.Order(auditQuery.ID.Desc()))
	if err != nil {
		return nil, err
	}
	audits := make([]*basev1.AiMemoryAudit, 0, len(rows))
	for _, row := range rows {
		audits = append(audits, aiMemoryAuditDTO(row))
	}
	return &basev1.PageAiMemoryAuditResponse{Audits: audits, Total: int32(total)}, nil
}

// PageAiMemoryJob 分页查询当前租户的 AI 记忆提取任务。
func (c *AiMemoryCase) PageAiMemoryJob(ctx context.Context, req *basev1.PageAiMemoryJobRequest) (*basev1.PageAiMemoryJobResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	if !isAiMemoryTenantManager(ctx, authInfo) {
		return nil, errorsx.PermissionDenied("当前用户无权查看AI记忆任务")
	}
	query := c.aiMemoryJobRepo.Query(ctx).AiMemoryJob
	opts := []repository.QueryOption{repository.Where(query.TenantID.Eq(authInfo.TenantId)), repository.Order(query.CreatedAt.Desc()), repository.Order(query.ID.Desc())}
	if req.GetStatus() != basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_UNSPECIFIED {
		opts = append(opts, repository.Where(query.Status.Eq(int32(req.GetStatus()))))
	}
	var rows []*models.AiMemoryJob
	var total int64
	rows, total, err = c.aiMemoryJobRepo.Page(ctx, req.GetPageNum(), req.GetPageSize(), opts...)
	if err != nil {
		return nil, err
	}
	jobs := make([]*basev1.AiMemoryJob, 0, len(rows))
	for _, row := range rows {
		jobs = append(jobs, aiMemoryJobDTO(row))
	}
	return &basev1.PageAiMemoryJobResponse{Jobs: jobs, Total: int32(total)}, nil
}

// RetryAiMemoryJob 将死信状态的 AI 记忆提取任务重新投递。
func (c *AiMemoryCase) RetryAiMemoryJob(ctx context.Context, req *basev1.RetryAiMemoryJobRequest) (*basev1.RetryAiMemoryJobResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	if !isAiMemoryTenantManager(ctx, authInfo) {
		return nil, errorsx.PermissionDenied("当前用户无权重试AI记忆任务")
	}
	jobID := parsePositiveID(req.GetId())
	if jobID == 0 {
		return nil, errorsx.InvalidArgument("任务编号不合法")
	}
	query := c.aiMemoryJobRepo.Query(ctx).AiMemoryJob
	job, err := c.aiMemoryJobRepo.Find(ctx, repository.Where(query.ID.Eq(jobID)), repository.Where(query.TenantID.Eq(authInfo.TenantId)))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("AI记忆任务不存在")
	}
	if err != nil {
		return nil, err
	}
	if job.Status != int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_DEAD) {
		return nil, errorsx.Conflict("只有死信状态的AI记忆任务可以重试")
	}
	now := time.Now()
	result, err := query.WithContext(ctx).
		Where(query.ID.Eq(job.ID), query.TenantID.Eq(authInfo.TenantId), query.Status.Eq(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_DEAD))).
		Updates(map[string]any{"status": aiMemoryJobStatusPending, "next_attempt_at": now, "lock_token": "", "locked_until": nil, "last_error": req.GetReason(), "updated_at": now})
	if err != nil {
		return nil, err
	}
	if result.RowsAffected != 1 {
		return nil, errorsx.Conflict("AI记忆任务状态已变化，请刷新后重试")
	}
	job.Status = aiMemoryJobStatusPending
	job.NextAttemptAt = now
	job.LockToken = ""
	job.LockedUntil = nil
	job.LastError = req.GetReason()
	job.UpdatedAt = now
	return &basev1.RetryAiMemoryJobResponse{Job: aiMemoryJobDTO(job)}, nil
}

// findOwnedAiMemory 查询当前用户可见的记忆并校验作用域权限。
func (c *AiMemoryCase) findOwnedAiMemory(ctx context.Context, rawID string) (*models.AiMemory, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	memoryID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || memoryID <= 0 {
		return nil, errorsx.InvalidArgument("记忆编号不合法")
	}
	query := c.aiMemoryRepo.Query(ctx).AiMemory
	row, err := c.aiMemoryRepo.Find(ctx,
		repository.Where(query.ID.Eq(memoryID)),
		repository.Where(query.TenantID.Eq(authInfo.TenantId)),
		repository.Where(aiMemoryAccessCondition(ctx, query.ScopeType, query.ScopeID, authInfo)),
		repository.Where(field.Or(query.Status.Neq(aiMemoryStatusActive), field.Or(query.ExpiresAt.IsNull(), query.ExpiresAt.Gt(time.Now())))),
	)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("记忆不存在")
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

// findOwnedAiMemoryIncludingDeleted 查询当前用户有权查看的记忆，审计场景包含软删除记录。
func (c *AiMemoryCase) findOwnedAiMemoryIncludingDeleted(ctx context.Context, rawID string) (*models.AiMemory, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	memoryID := parsePositiveID(rawID)
	if memoryID == 0 {
		return nil, errorsx.InvalidArgument("记忆编号不合法")
	}
	query := c.aiMemoryRepo.Query(ctx).AiMemory
	row, err := query.WithContext(ctx).Unscoped().Where(query.ID.Eq(memoryID), query.TenantID.Eq(authInfo.TenantId), aiMemoryAccessCondition(ctx, query.ScopeType, query.ScopeID, authInfo)).First()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.ResourceNotFound("记忆不存在")
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

// validateMemoryScope 校验当前用户创建或清空记忆时的作用域。
func (c *AiMemoryCase) validateMemoryScope(ctx context.Context, authInfo *authdata.UserTokenPayload, scopeType basev1.AiMemoryScopeType, rawScopeID string) (int64, error) {
	if scopeType == basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_USER && (rawScopeID == "" || rawScopeID == "0") {
		return authInfo.UserId, nil
	}
	scopeID, err := strconv.ParseInt(rawScopeID, 10, 64)
	if err != nil || scopeID <= 0 {
		return 0, errorsx.InvalidArgument("记忆作用域编号不合法")
	}
	switch scopeType {
	case basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_USER:
		if scopeID != authInfo.UserId {
			return 0, errorsx.PermissionDenied("不能操作其他用户的记忆")
		}
	case basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_TENANT:
		if scopeID != authInfo.TenantId || !isAiMemoryTenantManager(ctx, authInfo) {
			return 0, errorsx.PermissionDenied("当前用户无权操作租户记忆")
		}
	case basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_PROJECT:
		if !aiMemoryProjectAllowed(authInfo, scopeID) {
			return 0, errorsx.PermissionDenied("当前用户无权操作项目记忆")
		}
	default:
		return 0, errorsx.InvalidArgument("记忆作用域类型不合法")
	}
	return scopeID, nil
}

// resolveMemorySource 校验手工记忆的来源消息并生成稳定指纹。
func (c *AiMemoryCase) resolveMemorySource(ctx context.Context, authInfo *authdata.UserTokenPayload, rawSessionID string, rawMessageID string, memoryKey string, content string) (int64, int64, string, error) {
	if rawSessionID == "" && rawMessageID == "" {
		return 0, 0, "", nil
	}
	sessionID := parsePositiveID(rawSessionID)
	messageID := parsePositiveID(rawMessageID)
	if sessionID == 0 || messageID == 0 || c.aiMessageRepo == nil {
		return 0, 0, "", errorsx.InvalidArgument("记忆来源消息不合法")
	}
	query := c.aiMessageRepo.Query(ctx).AiMessage
	message, err := c.aiMessageRepo.Find(ctx,
		repository.Where(query.ID.Eq(messageID)),
		repository.Where(query.TenantID.Eq(authInfo.TenantId)),
		repository.Where(query.UserID.Eq(authInfo.UserId)),
		repository.Where(query.SessionID.Eq(sessionID)),
	)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, 0, "", errorsx.ResourceNotFound("记忆来源消息不存在")
	}
	if err != nil {
		return 0, 0, "", err
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s", message.ID, memoryKey, content)))
	return sessionID, messageID, hex.EncodeToString(hash[:]), nil
}

// supersedeActiveAiMemories 将同一作用域和语义键下的旧生效记忆标记为历史版本。
func (c *AiMemoryCase) supersedeActiveAiMemories(ctx context.Context, row *models.AiMemory, actorType basev1.AiMemoryActorType, actorID int64, reason string) error {
	query := c.aiMemoryRepo.Query(ctx).AiMemory
	lockOpts := []repository.QueryOption{
		repository.Where(query.TenantID.Eq(row.TenantID)),
		repository.Where(query.ScopeType.Eq(row.ScopeType)),
		repository.Where(query.ScopeID.Eq(row.ScopeID)),
		repository.Where(query.MemoryKey.Eq(row.MemoryKey)),
		repository.Clauses(clause.Locking{Strength: "UPDATE"}),
		repository.Order(query.UpdatedAt.Desc()),
		repository.Order(query.ID.Desc()),
	}
	if row.ScopeType == aiMemoryScopeUser {
		lockOpts = append(lockOpts, repository.Where(query.UserID.Eq(row.UserID)))
	}
	if _, err := c.aiMemoryRepo.List(ctx, lockOpts...); err != nil {
		return err
	}
	activeOpts := append(lockOpts, repository.Where(query.Status.Eq(aiMemoryStatusActive)))
	activeRows, err := c.aiMemoryRepo.List(ctx, activeOpts...)
	if err != nil {
		return err
	}
	for _, active := range activeRows {
		if row.SupersedesID == 0 {
			row.SupersedesID = active.ID
		}
		beforeContent := active.ContentJSON
		active.Status = aiMemoryStatusSuperseded
		active.Version++
		active.UpdatedBy = actorID
		active.UpdatedAt = row.UpdatedAt
		result, updateErr := query.WithContext(ctx).
			Where(query.ID.Eq(active.ID), query.Status.Eq(aiMemoryStatusActive), query.Version.Eq(active.Version-1)).
			UpdateSimple(query.Status.Value(active.Status), query.Version.Value(active.Version), query.UpdatedBy.Value(active.UpdatedBy), query.UpdatedAt.Value(active.UpdatedAt))
		if updateErr != nil {
			return updateErr
		}
		if result.RowsAffected != 1 {
			return errorsx.Conflict("旧记忆已被其他操作更新，请刷新后重试")
		}
		if err = c.createAiMemoryAudit(ctx, active, basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_SUPERSEDE, actorType, actorID, beforeContent, active.ContentJSON, reason); err != nil {
			return err
		}
	}
	return nil
}

// createAiMemoryAudit 追加一条不可变的记忆审计记录。
func (c *AiMemoryCase) createAiMemoryAudit(ctx context.Context, row *models.AiMemory, action basev1.AiMemoryAuditAction, actorType basev1.AiMemoryActorType, actorID int64, beforeJSON string, afterJSON string, reason string) error {
	if c.aiMemoryAuditRepo == nil {
		return errorsx.Internal("AI记忆审计仓储未配置")
	}
	item := &models.AiMemoryAudit{ID: id.GenSnowflakeID(), TenantID: row.TenantID, UserID: row.UserID, MemoryID: row.ID, Action: int32(action), ActorType: int32(actorType), ActorID: actorID, BeforeJSON: beforeJSON, AfterJSON: afterJSON, SourceSessionID: row.SourceSessionID, SourceMessageID: row.SourceMessageID, Reason: reason, CreatedAt: time.Now()}
	return c.aiMemoryAuditRepo.Create(ctx, item)
}

// aiMemoryDTO 将数据库模型转换为公开接口对象。
func aiMemoryDTO(row *models.AiMemory) *basev1.AiMemory {
	if row == nil {
		return nil
	}
	result := &basev1.AiMemory{Id: strconv.FormatInt(row.ID, 10), TenantId: row.TenantID, UserId: row.UserID, ScopeType: basev1.AiMemoryScopeType(row.ScopeType), ScopeId: strconv.FormatInt(row.ScopeID, 10), MemoryType: basev1.AiMemoryType(row.MemoryType), MemoryKey: row.MemoryKey, ContentJson: row.ContentJSON, DisplayContent: row.DisplayContent, Status: basev1.AiMemoryStatus(row.Status), Confidence: float32(row.Confidence), Importance: row.Importance, SourceSessionId: strconv.FormatInt(row.SourceSessionID, 10), SourceMessageId: strconv.FormatInt(row.SourceMessageID, 10), SupersedesId: strconv.FormatInt(row.SupersedesID, 10), Version: row.Version, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if row.ExpiresAt != nil {
		result.ExpiresAt = timestamppb.New(*row.ExpiresAt)
	}
	return result
}

// aiMemoryAuditDTO 将数据库审计模型转换为公开接口对象。
func aiMemoryAuditDTO(row *models.AiMemoryAudit) *basev1.AiMemoryAudit {
	if row == nil {
		return nil
	}
	return &basev1.AiMemoryAudit{Id: strconv.FormatInt(row.ID, 10), MemoryId: strconv.FormatInt(row.MemoryID, 10), Action: basev1.AiMemoryAuditAction(row.Action), ActorType: basev1.AiMemoryActorType(row.ActorType), ActorId: row.ActorID, Reason: row.Reason, CreatedAt: timestamppb.New(row.CreatedAt), BeforeJson: row.BeforeJSON, AfterJson: row.AfterJSON, SourceSessionId: strconv.FormatInt(row.SourceSessionID, 10), SourceMessageId: strconv.FormatInt(row.SourceMessageID, 10)}
}

// aiMemoryJobDTO 将数据库任务模型转换为公开接口对象。
func aiMemoryJobDTO(row *models.AiMemoryJob) *basev1.AiMemoryJob {
	if row == nil {
		return nil
	}
	result := &basev1.AiMemoryJob{Id: strconv.FormatInt(row.ID, 10), TenantId: row.TenantID, UserId: row.UserID, SessionId: strconv.FormatInt(row.SessionID, 10), MessageId: strconv.FormatInt(row.MessageID, 10), JobType: basev1.AiMemoryJobType(row.JobType), Status: basev1.AiMemoryJobStatus(row.Status), Attempts: row.Attempts, LastError: row.LastError, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if !row.NextAttemptAt.IsZero() {
		result.NextAttemptAt = timestamppb.New(row.NextAttemptAt)
	}
	if row.LockedUntil != nil {
		result.LockedUntil = timestamppb.New(*row.LockedUntil)
	}
	return result
}

// parsePositiveID 解析接口中的正整数编号。
func parsePositiveID(rawID string) int64 {
	idValue, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || idValue <= 0 {
		return 0
	}
	return idValue
}

// aiMemoryKeywordTerms 从用户问题提取有限的关键词，避免用整句做无效的子串匹配。
func aiMemoryKeywordTerms(keyword string) []string {
	normalized := strings.ToLower(strings.TrimSpace(keyword))
	if normalized == "" {
		return nil
	}
	terms := make([]string, 0, 8)
	appendTerm := func(term string) {
		if term == "" || slices.Contains(terms, term) || len(terms) >= 8 {
			return
		}
		terms = append(terms, term)
	}
	for _, token := range strings.FieldsFunc(normalized, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	}) {
		runes := []rune(token)
		hasHan := false
		for _, value := range runes {
			if unicode.Is(unicode.Han, value) {
				hasHan = true
				break
			}
		}
		if !hasHan {
			if len(runes) >= 2 {
				appendTerm(token)
			}
			continue
		}
		for index := 0; index+1 < len(runes); index++ {
			if unicode.Is(unicode.Han, runes[index]) && unicode.Is(unicode.Han, runes[index+1]) {
				appendTerm(string(runes[index : index+2]))
			}
		}
	}
	return terms
}

// validateAiMemoryContent 校验记忆内容必须是 JSON 对象。
func validateAiMemoryContent(content string) error {
	var value map[string]any
	if err := json.Unmarshal([]byte(content), &value); err != nil || value == nil {
		return errorsx.InvalidArgument("记忆内容必须是JSON对象")
	}
	return nil
}

// isAiMemoryTenantManager 判断当前用户是否可以管理租户级记忆。
func isAiMemoryTenantManager(ctx context.Context, authInfo *authdata.UserTokenPayload) bool {
	return !sessionregistry.IsWechatMini(ctx) && (authInfo.RoleCode == "tenant" || authInfo.RoleCode == "mgr" ||
		authInfo.TenantId == 1 && (authInfo.RoleCode == "super" || authInfo.RoleCode == "admin"))
}

// aiMemoryProjectAllowed 判断当前用户是否拥有目标项目的授权范围。
func aiMemoryProjectAllowed(authInfo *authdata.UserTokenPayload, projectID int64) bool {
	for _, scope := range authInfo.TenantProjects {
		if scope.TenantId != authInfo.TenantId {
			continue
		}
		if slices.Contains(scope.ProjectId, int64(0)) || slices.Contains(scope.ProjectId, projectID) {
			return true
		}
	}
	return false
}

// aiMemoryAccessCondition 构建当前用户对用户、项目和租户记忆的可见条件。
func aiMemoryAccessCondition(ctx context.Context, scopeType field.Int32, scopeID field.Int64, authInfo *authdata.UserTokenPayload) gen.Condition {
	conditions := make([]field.Expr, 0, 3)
	conditions = append(conditions, field.And(scopeType.Eq(aiMemoryScopeUser), scopeID.Eq(authInfo.UserId)))
	projectIDs := make([]int64, 0)
	for _, scope := range authInfo.TenantProjects {
		if scope.TenantId != authInfo.TenantId {
			continue
		}
		if slices.Contains(scope.ProjectId, int64(0)) {
			conditions = append(conditions, scopeType.Eq(aiMemoryScopeProject))
			projectIDs = nil
			break
		}
		projectIDs = append(projectIDs, scope.ProjectId...)
	}
	if len(projectIDs) > 0 {
		conditions = append(conditions, field.And(scopeType.Eq(aiMemoryScopeProject), scopeID.In(projectIDs...)))
	}
	if isAiMemoryTenantManager(ctx, authInfo) {
		conditions = append(conditions, field.And(scopeType.Eq(aiMemoryScopeTenant), scopeID.Eq(authInfo.TenantId)))
	}
	return field.Or(conditions...)
}
