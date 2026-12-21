package base

import (
	"testing"
	"time"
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
