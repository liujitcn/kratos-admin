package useridentity

import (
	"context"
	"errors"

	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/errorsx"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/gen"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CheckUnique 在保存事务内锁定租户，检查非空联系方式及证件组合是否被其他账号占用。
func CheckUnique(ctx context.Context, users *data.BaseUserRepository, candidate *models.BaseUser) error {
	if candidate.Phone == "" && candidate.Email == "" && candidate.IDCode == "" {
		return nil
	}
	// 判重覆盖同一租户的全部用户，避免编辑人的角色数据范围遗漏其他部门的账号。
	queries := users.Query(ctx)
	tenantQuery := queries.BaseTenant
	tenant := tenantQuery.WithContext(ctx)
	tenant.ReplaceDB(kitgorm.SkipDataIsolation(tenant.UnderlyingDB())) //nolint:forbidigo // 保留事务并仅对此处显式限定租户的查询解除数据范围。
	_, err := tenant.Select(tenantQuery.ID).Where(tenantQuery.ID.Eq(candidate.TenantID)).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errorsx.ResourceNotFound("租户不存在")
		}
		return errorsx.Internal("锁定用户所属租户失败").WithCause(err)
	}

	query := queries.BaseUser
	usersInTenant := query.WithContext(ctx)
	usersInTenant.ReplaceDB(kitgorm.SkipDataIsolation(usersInTenant.UnderlyingDB())) //nolint:forbidigo // 仅查询指定租户的账号主键，不改变写入权限。
	for _, check := range []struct {
		value   string
		field   string
		message string
		where   []gen.Condition
	}{
		{candidate.Phone, "phone", "该手机号已被使用", []gen.Condition{query.Phone.Eq(candidate.Phone)}},
		{candidate.Email, "email", "该邮箱已被使用", []gen.Condition{query.Email.Eq(candidate.Email)}},
		{candidate.IDCode, "id_type,id_code", "该证件号已被使用", []gen.Condition{query.IDType.Eq(candidate.IDType), query.IDCode.Eq(candidate.IDCode)}},
	} {
		if check.value == "" {
			continue
		}
		_, err = usersInTenant.Select(query.ID).Where(query.TenantID.Eq(candidate.TenantID), query.ID.Neq(candidate.ID)).
			Where(check.where...).Take()
		if err == nil {
			return errorsx.UniqueConflict(check.message, "base_user", check.field, "")
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return errorsx.Internal("检查用户资料是否重复失败").WithCause(err)
		}
	}
	return nil
}

// UpdatePhone 在同一事务内检查并更新账号的手机号。
func UpdatePhone(ctx context.Context, tx data.Transaction, users *data.BaseUserRepository, userID, tenantID int64, phone string) error {
	user := &models.BaseUser{ID: userID, TenantID: tenantID, Phone: phone}
	return tx.Transaction(ctx, func(txCtx context.Context) error {
		err := CheckUnique(txCtx, users, user)
		if err != nil {
			return err
		}
		query := users.Query(txCtx).BaseUser
		return users.Update(txCtx, user, repository.Select(query.Phone), repository.Where(query.ID.Eq(userID), query.TenantID.Eq(tenantID)))
	})
}
