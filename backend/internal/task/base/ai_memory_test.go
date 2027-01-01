package base

import (
	"errors"
	"testing"
	"time"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"gorm.io/gorm"
)

func TestMemoryRetryDelay(t *testing.T) {
	cases := []struct {
		attempt int32
		want    time.Duration
	}{
		{attempt: 1, want: time.Minute},
		{attempt: 2, want: 5 * time.Minute},
		{attempt: 3, want: 30 * time.Minute},
		{attempt: 4, want: 2 * time.Hour},
	}
	for _, item := range cases {
		if got := memoryRetryDelay(item.attempt); got != item.want {
			t.Fatalf("attempt %d: got %s, want %s", item.attempt, got, item.want)
		}
	}
}

// TestAiMemoryTaskOptionsFromArgs 验证任务参数可以覆盖默认重试策略。
func TestAiMemoryTaskOptionsFromArgs(t *testing.T) {
	options := aiMemoryTaskOptionsFromArgs(map[string]string{"max_attempts": "6", "lease": "10m", "retry_1": "2m"})
	if options.maxAttempts != 6 || options.lease != 10*time.Minute || options.retryDelay(1) != 2*time.Minute {
		t.Fatalf("unexpected task options: %+v", options)
	}
}

// TestClaimExpiredLease 验证回收最后一条超时任务后即使无任务可领取，重试与终止状态仍会提交。
func TestClaimExpiredLease(t *testing.T) {
	for _, tc := range []struct {
		attempts int32
		want     basev1.AiMemoryJobStatus
	}{
		{0, basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_FAILED},
		{3, basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_DEAD},
	} {
		t.Run(tc.want.String(), func(t *testing.T) {
			client, store := datatest.NewScopedData(t, new(models.AiMemoryJob))
			task := NewAiMemoryTask(store, data.NewAiMemoryJobRepository(store), nil, nil, nil, nil)
			past := time.Now().Add(-time.Hour)
			job := &models.AiMemoryJob{ID: 1, TenantID: 1, JobType: int32(basev1.AiMemoryJobType_AI_MEMORY_JOB_TYPE_EXTRACT), Status: int32(basev1.AiMemoryJobStatus_AI_MEMORY_JOB_STATUS_RUNNING), Attempts: tc.attempts, NextAttemptAt: past, LockedUntil: &past, LockToken: "expired"}
			err := client.Create(job).Error
			if err != nil {
				t.Fatal(err)
			}
			var claimed *models.AiMemoryJob
			claimed, err = task.claim(t.Context(), defaultAiMemoryTaskOptions())
			if claimed != nil || !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("不应领取任务: %+v %v", claimed, err)
			}
			var got models.AiMemoryJob
			if err = client.First(&got, 1).Error; err != nil {
				t.Fatal(err)
			}
			if got.Status != int32(tc.want) || got.Attempts != tc.attempts+1 || got.LockedUntil != nil || got.LockToken != "" || !got.NextAttemptAt.After(time.Now()) {
				t.Fatalf("回收结果错误：%+v", got)
			}
		})
	}
}
