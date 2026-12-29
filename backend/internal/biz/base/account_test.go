package biz

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/liujitcn/go-utils/crypto"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
	databasegorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestUpdateUserPasswordPostgres 验证自助改密的 PostgreSQL 语句只更新一次 updated_at。
func TestUpdateUserPasswordPostgres(t *testing.T) {
	db, err := gorm.Open(postgres.Open("host=127.0.0.1 port=1 user=test dbname=test sslmode=disable"), &gorm.Config{
		DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	var sqlDB *sql.DB
	sqlDB, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := sqlDB.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	const oldPassword = "Old-Passw0rd!"
	var oldHash string
	oldHash, err = crypto.Encrypt(oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Callback().Query().After("gorm:query").Register("account_test:user", func(tx *gorm.DB) {
		*tx.Statement.Dest.(*models.BaseUser) = models.BaseUser{ID: 1, TenantID: 1, Password: oldHash, PasswordHistory: "[]"}
	}); err != nil {
		t.Fatal(err)
	}
	var updateSQL string
	if err = db.Callback().Update().After("gorm:update").Register("account_test:update", func(tx *gorm.DB) {
		updateSQL = tx.Statement.SQL.String()
	}); err != nil {
		t.Fatal(err)
	}
	var provider *data.Data
	provider, err = data.NewData(map[string]*databasegorm.Client{databasegorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}
	var cache *memory.Memory
	var cleanup func()
	cache, cleanup, err = memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	claims := (&authdata.UserTokenPayload{UserId: 1, TenantId: 1}).MakeAuthClaims()
	ctx := engine.ContextWithAuthClaims(t.Context(), claims)
	account := NewAccountCase(&biz.BaseCase{Cache: cache}, data.NewBaseUserRepository(provider), nil)
	if err = account.UpdateUserPassword(ctx, &basev1.UserPasswordForm{
		OldPwd: &commonv1.SecretCrypto{Text: oldPassword},
		NewPwd: &commonv1.SecretCrypto{Text: "New-Passw0rd!"},
	}); err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(updateSQL, `"updated_at"=`); count != 1 {
		t.Fatalf("updated_at 赋值次数为 %d，期望 1", count)
	}
}

// TestGetCurrentPasswordPolicy 验证本人查询不依赖创建人，并拒绝跨租户读取。
func TestGetCurrentPasswordPolicy(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseUser))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	for _, user := range []*models.BaseUser{
		{ID: 7, TenantID: 1, UserName: "wechat-user", UserCode: "wechat-user", PasswordHistory: "[]"},
		{ID: 8, TenantID: 1, UserName: "managed-user", UserCode: "managed-user", CreatedBy: 2, PasswordHistory: "[]"},
	} {
		if err = client.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	account := NewAccountCase(&biz.BaseCase{Cache: cache}, data.NewBaseUserRepository(store), nil)
	for _, userID := range []int64{7, 8} {
		identity := &authdata.UserTokenPayload{TenantId: 1, TenantCode: "test", UserId: userID, DataScope: databasegorm.DataScopeSelfUser}
		ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
		var policy *basev1.CurrentPasswordPolicy
		policy, err = account.GetCurrentPasswordPolicy(ctx)
		if err != nil || policy.GetMinLength() <= 0 {
			t.Fatalf("用户 %d 应能查询自己的密码策略，返回 %+v，错误 %v", userID, policy, err)
		}
	}
	identity := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "other", UserId: 7, DataScope: databasegorm.DataScopeSelfUser}
	ctx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	if _, err = account.GetCurrentPasswordPolicy(ctx); errors.Code(err) != http.StatusNotFound {
		t.Fatalf("租户与账号不匹配时不能查询密码策略，错误 %v", err)
	}
	if _, err = account.GetCurrentPasswordPolicy(t.Context()); errors.Code(err) != http.StatusUnauthorized {
		t.Fatalf("未认证请求不能查询密码策略，错误 %v", err)
	}
}
