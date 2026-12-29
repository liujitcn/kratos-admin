package biz

import (
	"context"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"

	"gorm.io/gorm"
)

// BaseUserCase 处理基础用户业务。
type BaseUserCase struct {
	*biz.BaseCase
	*data.BaseUserRepository
}

// NewBaseUserCase 创建基础用户业务实例。
func NewBaseUserCase(baseCase *biz.BaseCase, baseUserRepo *data.BaseUserRepository) *BaseUserCase {
	return &BaseUserCase{
		BaseCase:           baseCase,
		BaseUserRepository: baseUserRepo,
	}
}

// FindUserNameByID 按用户编号查询展示名称。
func (c *BaseUserCase) FindUserNameByID(ctx context.Context, userID int64) (string, error) {
	query := c.Query(ctx).BaseUser
	user, err := c.Find(ctx,
		repository.Select(query.ID, query.TenantID, query.UserName, query.NickName),
		repository.Where(query.ID.Eq(userID)),
	)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", errorsx.ResourceNotFound("用户不存在")
		}
		return "", err
	}
	if user.NickName != "" {
		return user.NickName, nil
	}
	return user.UserName, nil
}

// UserIdentityConflict 按数据库命中的约束区分用户资料重复的字段。
func UserIdentityConflict(err error) error {
	constraint := ""
	if mysqlErr, ok := errors.AsType[*mysql.MySQLError](err); ok {
		constraint = strings.ToLower(mysqlErr.Message)
	}
	if postgresErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		constraint = strings.ToLower(postgresErr.ConstraintName)
	}
	switch {
	case strings.Contains(constraint, "user_code"):
		return errorsx.WithMessageKey(errorsx.UniqueConflict("同一租户下用户编号已存在", "base_user", "user_code", "unique_base_user_ user_code"), "system.base.user.error.duplicate_user_code", nil).WithCause(err)
	case strings.Contains(constraint, "user_name"):
		return errorsx.WithMessageKey(errorsx.UniqueConflict("同一租户下用户账号已存在", "base_user", "user_name", "unique_base_user_ user_name"), "system.base.user.error.duplicate_user_name", nil).WithCause(err)
	default:
		return errorsx.WithMessageKey(errorsx.UniqueConflict("同一租户下用户账号或用户编号已存在", "base_user", "user_name,user_code", ""), "system.base.user.error.duplicate_identity", nil).WithCause(err)
	}
}
