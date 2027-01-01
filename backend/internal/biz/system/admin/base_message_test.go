package biz

import (
	"context"
	"strings"
	"testing"
	"time"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestClaimDispatchUpdatesTimestampOnce 验证抢占投递任务时 PostgreSQL 更新语句只设置一次更新时间。
func TestClaimDispatchUpdatesTimestampOnce(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1"}), &gorm.Config{
		DryRun:                 true,
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var updateSQL string
	err = db.Callback().Update().After("gorm:update").Register("test:capture_dispatch_update", func(tx *gorm.DB) {
		updateSQL = tx.Statement.SQL.String()
	})
	if err != nil {
		t.Fatal(err)
	}
	var database *data.Data
	database, err = data.NewData(map[string]*kitgorm.Client{kitgorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}
	messageCase := &BaseMessageCase{dispatchRepo: data.NewBaseMessageDispatchRepository(database)}
	_, err = messageCase.claimDispatch(t.Context(), &models.BaseMessageDispatch{ID: 1, Version: 1}, time.Unix(1_700_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	set, _, _ := strings.Cut(updateSQL, " WHERE ")
	if count := strings.Count(set, `"updated_at"=`); count != 1 {
		t.Fatalf("抢占更新包含 %d 次 updated_at 赋值，期望 1 次: %s", count, updateSQL)
	}
}

type publishBeforeDelete struct{ store *data.Data }

// Transaction 模拟删除事务开始前，另一请求已完成草稿发布状态变更。
func (tx publishBeforeDelete) Transaction(ctx context.Context, fn func(context.Context) error) error {
	query := tx.store.Query(ctx).BaseMessage
	_, err := query.WithContext(ctx).Where(query.ID.Eq(1)).UpdateSimple(query.Status.Value(int32(basev1.MessageStatus_MESSAGE_STATUS_PUBLISHING)))
	if err != nil {
		return err
	}
	return tx.store.Transaction(ctx, fn)
}

// TestDeleteMessageAfterPublish 验证事务开始时已发布的消息及其投递任务不会被删除。
func TestDeleteMessageAfterPublish(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseMessage), new(models.BaseMessageDispatch))
	c := &BaseMessageCase{BaseCase: &biz.BaseCase{}, tx: publishBeforeDelete{store}, BaseMessageRepository: data.NewBaseMessageRepository(store), dispatchRepo: data.NewBaseMessageDispatchRepository(store)}
	ctx := engine.ContextWithAuthClaims(t.Context(), (&authdata.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: "0000", RoleCode: "super"}).MakeAuthClaims())
	err := client.Create(&models.BaseMessage{ID: 1, TenantID: 1, Status: int32(basev1.MessageStatus_MESSAGE_STATUS_DRAFT)}).Error
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Create(&models.BaseMessageDispatch{ID: 1, MessageID: 1, TenantID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err = c.DeleteBaseMessage(ctx, "1"); err == nil || !strings.Contains(err.Error(), "只有草稿消息可以删除") {
		t.Fatalf("并发发布后应拒绝删除: %v", err)
	}
	if err = client.First(&models.BaseMessage{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err = client.First(&models.BaseMessageDispatch{}, 1).Error; err != nil {
		t.Fatal(err)
	}
}
