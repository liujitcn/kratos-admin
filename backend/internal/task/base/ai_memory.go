package base

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/internal/i18n"
	"gorm.io/gen"
	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AiMemoryTaskName 是 AI 记忆提取任务的调用目标。
const AiMemoryTaskName = "base.AiMemoryExtract"

const aiMemoryTaskMaxAttempts = 4

type aiMemoryTaskOptions struct {
	maxAttempts int32
	lease       time.Duration
	retryDelays [4]time.Duration
}

// AiMemoryTask 扫描成功消息并提取当前用户的候选长期记忆。
type AiMemoryTask struct {
	transaction   data.Transaction
	jobRepo       *data.AiMemoryJobRepository
	memoryRepo    *data.AiMemoryRepository
	auditRepo     *data.AiMemoryAuditRepository
	messageRepo   *data.AiMessageRepository
	modelRegistry *model.Registry
}

// NewAiMemoryTask 创建 AI 记忆提取任务执行器。
func NewAiMemoryTask(transaction data.Transaction, jobRepo *data.AiMemoryJobRepository, memoryRepo *data.AiMemoryRepository, auditRepo *data.AiMemoryAuditRepository, messageRepo *data.AiMessageRepository, modelRegistry *model.Registry) *AiMemoryTask {
	return &AiMemoryTask{transaction: transaction, jobRepo: jobRepo, memoryRepo: memoryRepo, auditRepo: auditRepo, messageRepo: messageRepo, modelRegistry: modelRegistry}
}

// Exec 领取并处理一批待提取消息，失败任务由持久化状态控制后续重试。
func (t *AiMemoryTask) Exec(ctx context.Context, args map[string]string) ([]string, error) {
	options := aiMemoryTaskOptionsFromArgs(args)
	processed := 0
	_, err := t.expire(ctx)
	if err != nil {
		return nil, err
	}
	for processed < 20 {
		var jobItem *models.AiMemoryJob
		jobItem, err = t.claim(ctx, options)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			break
		}
		if err != nil {
			return nil, err
		}
		if err = t.process(ctx, jobItem); err != nil {
			if updateErr := t.fail(ctx, jobItem, err, options); updateErr != nil {
				return nil, errors.Join(err, updateErr)
			}
		} else if err = t.succeed(ctx, jobItem); err != nil {
			return nil, err
		}
		processed++
	}
	return []string{i18n.EncodeMessage("system.base.job.result.ai_memory_completed", map[string]string{"Count": strconv.Itoa(processed)})}, nil
}

// claim 原子领取待处理任务，无新任务时也要提交已回收的过期租约。
func (t *AiMemoryTask) claim(ctx context.Context, options aiMemoryTaskOptions) (*models.AiMemoryJob, error) {
	var item *models.AiMemoryJob
	var err error
	err = t.transaction.Transaction(ctx, func(txCtx context.Context) error {
		for {
			now := time.Now()
			query := t.jobRepo.Query(txCtx).AiMemoryJob
			item, err = query.WithContext(txCtx).
				Where(query.JobType.Eq(int32(basev1.AiMemoryJobType_AI_MEMORY_JOB_TYPE_EXTRACT))).
				Where(query.Status.In(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_PENDING), int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_FAILED), int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING))).
				Where(field.Or(query.LockedUntil.IsNull(), query.LockedUntil.Lte(now))).
				Where(query.NextAttemptAt.Lte(now)).
				Order(query.NextAttemptAt.Asc(), query.ID.Asc()).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First()
			if errors.Is(err, gorm.ErrRecordNotFound) {
				item = nil
				return nil
			}
			if err != nil {
				return err
			}
			var result gen.ResultInfo
			if item.Status == int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING) {
				attempts := item.Attempts + 1
				status := int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_FAILED)
				if attempts >= options.maxAttempts {
					status = int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_DEAD)
				}
				result, err = query.WithContext(txCtx).
					Where(query.ID.Eq(item.ID), query.Status.Eq(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING))).
					Updates(map[string]any{"status": status, "attempts": attempts, "next_attempt_at": now.Add(options.retryDelay(attempts)), "lock_token": "", "locked_until": nil, "last_error": "AI记忆任务租约超时", "updated_at": now})
				if err != nil {
					return err
				}
				if result.RowsAffected != 1 {
					return gorm.ErrRecordNotFound
				}
				continue
			}
			lease := now.Add(options.lease)
			lockToken := fmt.Sprintf("%d:%d", item.ID, id.GenSnowflakeID())
			result, err = query.WithContext(txCtx).
				Where(query.ID.Eq(item.ID), query.Status.In(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_PENDING), int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_FAILED))).
				UpdateSimple(query.Status.Value(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING)), query.LockToken.Value(lockToken), query.LockedUntil.Value(lease), query.UpdatedAt.Value(now))
			if err != nil {
				return err
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
			item.Status = int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING)
			item.LockToken = lockToken
			item.LockedUntil = &lease
			item.UpdatedAt = now
			return nil
		}
	})
	if err == nil && item == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return item, err
}

// process 读取来源消息、调用结构化模型并保存候选记忆。
func (t *AiMemoryTask) process(ctx context.Context, item *models.AiMemoryJob) error {
	if t.modelRegistry == nil {
		return errors.New("AI模型注册表未初始化")
	}
	messageQuery := t.messageRepo.Query(ctx).AiMessage
	message, err := t.messageRepo.Find(ctx, repository.Where(messageQuery.ID.Eq(item.MessageID)), repository.Where(messageQuery.TenantID.Eq(item.TenantID)), repository.Where(messageQuery.UserID.Eq(item.UserID)))
	if err != nil {
		return err
	}
	input := ai.ParseInputContent(message.InputContent)
	output := ai.ParseOutputContent(message.OutputContent)
	client, err := t.modelRegistry.ResolveAssistantClient(input.ProviderID, input.ModelName)
	if err != nil {
		return err
	}
	candidates, err := ai.ExtractMemoryCandidates(ctx, client, input.Content, output.Content)
	if err != nil {
		return err
	}
	return t.saveCandidates(ctx, item, candidates)
}

// saveCandidates 将模型候选以当前用户作用域写入，并保留来源审计。
func (t *AiMemoryTask) saveCandidates(ctx context.Context, item *models.AiMemoryJob, candidates []dto.MemoryCandidate) error {
	return t.transaction.Transaction(ctx, func(txCtx context.Context) error {
		var err error
		messageQuery := t.messageRepo.Query(txCtx).AiMessage
		_, err = t.messageRepo.Find(txCtx,
			repository.Where(messageQuery.ID.Eq(item.MessageID)),
			repository.Where(messageQuery.TenantID.Eq(item.TenantID)),
			repository.Where(messageQuery.UserID.Eq(item.UserID)),
			repository.Where(messageQuery.SessionID.Eq(item.SessionID)),
		)
		if err != nil {
			return err
		}
		jobQuery := t.jobRepo.Query(txCtx).AiMemoryJob
		_, err = jobQuery.WithContext(txCtx).
			Where(jobQuery.ID.Eq(item.ID), jobQuery.Status.Eq(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING)), jobQuery.LockToken.Eq(item.LockToken), jobQuery.LockedUntil.Gt(time.Now())).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First()
		if err != nil {
			return errors.New("AI记忆任务租约已失效")
		}
		query := t.memoryRepo.Query(txCtx).AiMemory
		for _, candidate := range candidates {
			if candidate.ScopeType != "USER" {
				continue
			}
			content := candidate.Content
			if !json.Valid([]byte(content)) {
				continue
			}
			hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s", item.MessageID, candidate.MemoryKey, content)))
			sourceHash := hex.EncodeToString(hash[:])
			_, err = query.WithContext(txCtx).Unscoped().Where(query.TenantID.Eq(item.TenantID), query.UserID.Eq(item.UserID), query.SourceMessageID.Eq(item.MessageID)).First()
			if err == nil {
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			_, err = query.WithContext(txCtx).Unscoped().Where(query.TenantID.Eq(item.TenantID), query.UserID.Eq(item.UserID), query.SourceHash.Eq(sourceHash)).First()
			if err == nil || !errors.Is(err, gorm.ErrRecordNotFound) {
				if err != nil {
					return err
				}
				continue
			}
			var supersedesID int64
			activeRow, findErr := query.WithContext(txCtx).
				Where(query.TenantID.Eq(item.TenantID), query.UserID.Eq(item.UserID), query.ScopeType.Eq(int32(basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_USER)), query.ScopeID.Eq(item.UserID), query.MemoryKey.Eq(candidate.MemoryKey), query.Status.Eq(int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_ACTIVE))).
				Order(query.UpdatedAt.Desc(), query.ID.Desc()).
				First()
			if findErr == nil {
				supersedesID = activeRow.ID
			} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return findErr
			}
			now := time.Now()
			row := &models.AiMemory{ID: id.GenSnowflakeID(), TenantID: item.TenantID, UserID: item.UserID, ScopeType: int32(basev1.AiMemoryScopeType_AI_MEMORY_SCOPE_TYPE_USER), ScopeID: item.UserID, MemoryType: memoryType(candidate.MemoryType), MemoryKey: candidate.MemoryKey, ContentJSON: content, DisplayContent: candidate.DisplayContent, Status: int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_CANDIDATE), Confidence: candidate.Confidence, Importance: candidate.Importance, SourceSessionID: item.SessionID, SourceMessageID: item.MessageID, SourceHash: sourceHash, SupersedesID: supersedesID, Embedding: "", Version: 1, CreatedBy: item.UserID, UpdatedBy: item.UserID, CreatedAt: now, UpdatedAt: now}
			if candidate.ExpiresInDays > 0 {
				expiresAt := now.AddDate(0, 0, int(candidate.ExpiresInDays))
				row.ExpiresAt = &expiresAt
			}
			if err = t.memoryRepo.Create(txCtx, row); err != nil {
				return err
			}
			if err = t.auditRepo.Create(txCtx, &models.AiMemoryAudit{ID: id.GenSnowflakeID(), TenantID: row.TenantID, UserID: row.UserID, MemoryID: row.ID, Action: int32(basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_CANDIDATE), ActorType: int32(basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_SYSTEM), ActorID: 0, BeforeJSON: "", AfterJSON: row.ContentJSON, SourceSessionID: row.SourceSessionID, SourceMessageID: row.SourceMessageID, Reason: "自动提取候选记忆", CreatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	})
}

// expire 将已超过有效期的生效记忆转为过期状态并写入审计记录。
func (t *AiMemoryTask) expire(ctx context.Context) (int, error) {
	expired := 0
	err := t.transaction.Transaction(ctx, func(txCtx context.Context) error {
		query := t.memoryRepo.Query(txCtx).AiMemory
		rows, err := t.memoryRepo.List(txCtx,
			repository.Where(query.Status.Eq(int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_ACTIVE))),
			repository.Where(query.ExpiresAt.Lte(time.Now())),
			repository.Order(query.ExpiresAt.Asc()),
			repository.Order(query.ID.Asc()),
			repository.Limit(100),
		)
		if err != nil {
			return err
		}
		for _, row := range rows {
			beforeContent := row.ContentJSON
			updatedAt := time.Now()
			result, updateErr := query.WithContext(txCtx).
				Where(query.ID.Eq(row.ID), query.Status.Eq(int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_ACTIVE)), query.Version.Eq(row.Version)).
				Updates(map[string]any{"status": int32(basev1.AiMemoryStatus_AI_MEMORY_STATUS_EXPIRED), "version": row.Version + 1, "updated_at": updatedAt})
			if updateErr != nil {
				return updateErr
			}
			if result.RowsAffected != 1 {
				continue
			}
			expired++
			if err = t.auditRepo.Create(txCtx, &models.AiMemoryAudit{ID: id.GenSnowflakeID(), TenantID: row.TenantID, UserID: row.UserID, MemoryID: row.ID, Action: int32(basev1.AiMemoryAuditAction_AI_MEMORY_AUDIT_ACTION_EXPIRE), ActorType: int32(basev1.AiMemoryActorType_AI_MEMORY_ACTOR_TYPE_SYSTEM), ActorID: 0, BeforeJSON: beforeContent, AfterJSON: "", SourceSessionID: row.SourceSessionID, SourceMessageID: row.SourceMessageID, Reason: "记忆超过有效期", CreatedAt: updatedAt}); err != nil {
				return err
			}
		}
		return nil
	})
	return expired, err
}

// succeed 将已处理任务标记为成功。
func (t *AiMemoryTask) succeed(ctx context.Context, item *models.AiMemoryJob) error {
	query := t.jobRepo.Query(ctx).AiMemoryJob
	result, err := query.WithContext(ctx).Where(query.ID.Eq(item.ID), query.Status.Eq(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING)), query.LockToken.Eq(item.LockToken)).Updates(map[string]any{"status": int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_SUCCEEDED), "lock_token": "", "locked_until": nil, "last_error": "", "updated_at": time.Now()})
	if err == nil && result.RowsAffected != 1 {
		return errors.New("AI记忆任务租约已失效")
	}
	return err
}

// fail 记录任务错误并按尝试次数决定重试或进入死信状态。
func (t *AiMemoryTask) fail(ctx context.Context, item *models.AiMemoryJob, cause error, options aiMemoryTaskOptions) error {
	status := int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_FAILED)
	attempts := item.Attempts + 1
	if attempts >= options.maxAttempts {
		status = int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_DEAD)
	}
	nextAttempt := time.Now().Add(options.retryDelay(attempts))
	query := t.jobRepo.Query(ctx).AiMemoryJob
	result, err := query.WithContext(ctx).Where(query.ID.Eq(item.ID), query.Status.Eq(int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING)), query.LockToken.Eq(item.LockToken)).Updates(map[string]any{"status": status, "attempts": attempts, "next_attempt_at": nextAttempt, "lock_token": "", "locked_until": nil, "last_error": cause.Error(), "updated_at": time.Now()})
	if err == nil && result.RowsAffected != 1 {
		return errors.New("AI记忆任务租约已失效")
	}
	return err
}

// memoryType 将结构化提取结果转换为 Proto 记忆类型。
func memoryType(value string) int32 {
	switch value {
	case "PREFERENCE":
		return int32(basev1.AiMemoryType_AI_MEMORY_TYPE_PREFERENCE)
	case "FACT":
		return int32(basev1.AiMemoryType_AI_MEMORY_TYPE_FACT)
	case "PROJECT_CONTEXT":
		return int32(basev1.AiMemoryType_AI_MEMORY_TYPE_PROJECT_CONTEXT)
	case "RULE":
		return int32(basev1.AiMemoryType_AI_MEMORY_TYPE_RULE)
	default:
		return int32(basev1.AiMemoryType_AI_MEMORY_TYPE_FACT)
	}
}

// memoryRetryDelay 计算记忆提取的退避时间。
func memoryRetryDelay(attempt int32) time.Duration {
	switch attempt {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 30 * time.Minute
	default:
		return 2 * time.Hour
	}
}

// defaultAiMemoryTaskOptions 返回 AI 记忆任务的默认执行参数。
func defaultAiMemoryTaskOptions() aiMemoryTaskOptions {
	return aiMemoryTaskOptions{maxAttempts: aiMemoryTaskMaxAttempts, lease: 5 * time.Minute, retryDelays: [4]time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}}
}

// aiMemoryTaskOptionsFromArgs 从定时任务参数读取可选的执行策略。
func aiMemoryTaskOptionsFromArgs(args map[string]string) aiMemoryTaskOptions {
	options := defaultAiMemoryTaskOptions()
	if value, ok := args["max_attempts"]; ok {
		if parsed, parseErr := strconv.ParseInt(value, 10, 32); parseErr == nil && parsed > 0 {
			options.maxAttempts = int32(parsed)
		}
	}
	if value, ok := args["lease"]; ok {
		if parsed, parseErr := time.ParseDuration(value); parseErr == nil && parsed > 0 {
			options.lease = parsed
		}
	}
	for index := range options.retryDelays {
		value, ok := args[fmt.Sprintf("retry_%d", index+1)]
		if !ok {
			continue
		}
		if parsed, parseErr := time.ParseDuration(value); parseErr == nil && parsed > 0 {
			options.retryDelays[index] = parsed
		}
	}
	return options
}

// retryDelay 返回指定尝试次数的退避时间。
func (o aiMemoryTaskOptions) retryDelay(attempt int32) time.Duration {
	if attempt >= 1 && attempt <= int32(len(o.retryDelays)) && o.retryDelays[attempt-1] > 0 {
		return o.retryDelays[attempt-1]
	}
	return memoryRetryDelay(attempt)
}
