package biz

import (
	"context"
	"time"

	"github.com/liujitcn/go-utils/crypto"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/password"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// AccountCase 处理当前用户账户安全业务。
type AccountCase struct {
	*biz.BaseCase
	baseUserRepo *data.BaseUserRepository
	userToken    *authData.UserToken
}

// NewAccountCase 创建当前用户账户安全业务实例。
func NewAccountCase(
	baseCase *biz.BaseCase,
	baseUserRepo *data.BaseUserRepository,
	userToken *authData.UserToken,
) *AccountCase {
	return &AccountCase{
		BaseCase:     baseCase,
		baseUserRepo: baseUserRepo,
		userToken:    userToken,
	}
}

// GetCurrentPasswordPolicy 按令牌中的用户和租户查询本人生效的密码策略。
func (c *AccountCase) GetCurrentPasswordPolicy(ctx context.Context) (*basev1.CurrentPasswordPolicy, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}

	// 本人查询由用户和租户限定，无需按账号记录的创建人过滤。
	selfAuthInfo := *authInfo
	selfAuthInfo.DataScope = gorm.DataScopeAll
	selfCtx := engine.ContextWithAuthClaims(ctx, selfAuthInfo.MakeAuthClaims())
	query := c.baseUserRepo.Query(selfCtx).BaseUser
	opts := []repository.QueryOption{
		repository.Select(query.ID, query.TenantID),
		repository.Where(query.ID.Eq(authInfo.UserId), query.TenantID.Eq(authInfo.TenantId)),
	}
	var baseUser *models.BaseUser
	baseUser, err = c.baseUserRepo.Find(selfCtx, opts...)
	if err != nil {
		return nil, errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}

	var config loginpolicy.PasswordConfig
	config, err = loginpolicy.LoadPasswordConfig(c.Cache, baseUser.TenantID, baseUser.ID)
	if err != nil {
		return nil, errorsx.Internal("读取密码策略失败").WithCause(err)
	}
	return &basev1.CurrentPasswordPolicy{
		MinLength:            config.MinLength,
		MinComplexityClasses: config.MinComplexityClasses,
		HistoryCount:         config.HistoryCount,
		MaxAgeDays:           config.MaxAgeDays,
	}, nil
}

// UpdateUserPassword 更新当前用户密码。
func (c *AccountCase) UpdateUserPassword(ctx context.Context, req *basev1.UserPasswordForm) error {
	if sessionregistry.IsWechatMini(ctx) {
		return errorsx.PermissionDenied("小程序仅支持首次设置密码")
	}
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}

	userQuery := c.baseUserRepo.Query(ctx).BaseUser
	userOpts := []repository.QueryOption{
		repository.Select(userQuery.ID, userQuery.TenantID, userQuery.Password, userQuery.PasswordHistory),
		repository.Where(userQuery.ID.Eq(authInfo.UserId)),
	}
	var baseUser *models.BaseUser
	baseUser, err = c.baseUserRepo.Find(ctx, userOpts...)
	if err != nil {
		return errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}

	var passwordConfig loginpolicy.PasswordConfig
	passwordConfig, err = loginpolicy.LoadPasswordConfig(c.Cache, baseUser.TenantID, baseUser.ID)
	if err != nil {
		return errorsx.Internal("读取密码策略失败").WithCause(err)
	}
	oldPwd := req.GetOldPwd().GetText()
	newPwd := req.GetNewPwd().GetText()
	if err = crypto.Verify(oldPwd, baseUser.Password); err != nil {
		return errorsx.InvalidArgument("原密码错误")
	}
	if err = crypto.Verify(newPwd, baseUser.Password); err == nil {
		return errorsx.InvalidArgument("新密码不能与当前密码相同")
	}
	if err = password.CheckHistoryJSON(baseUser.PasswordHistory, newPwd, passwordConfig.HistoryCount); err != nil {
		return errorsx.InvalidArgument("新密码不能重复使用近期历史密码").WithCause(err)
	}
	if err = password.ValidateComplexity(newPwd, passwordConfig); err != nil {
		return errorsx.InvalidArgument("密码长度或复杂度不符合安全策略").WithCause(err)
	}

	var encrypted string
	encrypted, err = crypto.Encrypt(newPwd)
	if err != nil {
		return errorsx.Internal("修改密码失败").WithCause(err)
	}
	if c.userToken != nil {
		if err = sessionregistry.RemoveAll(c.Cache, c.userToken, authInfo.UserId); err != nil {
			return errorsx.Internal("撤销用户登录令牌失败").WithCause(err)
		}
	}
	var history string
	history, err = password.AppendHistoryJSON(baseUser.PasswordHistory, baseUser.Password, passwordConfig.HistoryCount)
	if err != nil {
		return errorsx.Internal("记录历史密码失败").WithCause(err)
	}
	_, err = userQuery.WithContext(ctx).
		Where(userQuery.ID.Eq(authInfo.UserId)).
		UpdateSimple(
			userQuery.Password.Value(encrypted),
			userQuery.PasswordChangedAt.Value(time.Now()),
			userQuery.PasswordHistory.Value(history),
			userQuery.MustChangePassword.Value(_const.BASE_USER_PASSWORD_CHANGE_STATUS_NOT_REQUIRED),
		)
	return err
}
