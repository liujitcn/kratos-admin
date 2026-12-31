package sessionregistry

import (
	"context"
	"errors"
	"fmt"
	"time"

	configv1 "github.com/liujitcn/kratos-kit/api/gen/go/config/v1"
	"github.com/liujitcn/kratos-kit/locker"
)

// NewLoginLocker 根据 Redis 配置创建登录签发锁；未配置时使用进程内锁。
func NewLoginLocker(cfg *configv1.Bootstrap) (locker.Locker, func(), error) {
	manager, err := locker.NewLocker(cfg.GetData().GetRedis())
	if err != nil {
		return nil, nil, fmt.Errorf("初始化登录签发锁失败: %w", err)
	}
	return manager, func() { _ = manager.Close() }, nil
}

// WaitForMutation 等待当前令牌轮换结束，再取得与签发和轮换共用的用户锁。
func WaitForMutation(ctx context.Context, locks locker.Locker, userID int64) (locker.Lease, error) {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	retry := time.NewTicker(50 * time.Millisecond)
	defer retry.Stop()
	for {
		lease, err := AcquireMutation(ctx, locks, userID, time.Minute)
		if !errors.Is(err, locker.ErrNotObtained) {
			return lease, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, err
		case <-retry.C:
		}
	}
}
