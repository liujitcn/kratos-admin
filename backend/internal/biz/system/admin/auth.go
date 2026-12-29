package biz

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/data"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	baseBiz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/useridentity"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"

	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"

	"github.com/go-kratos/kratos/v3/log"
	"github.com/liujitcn/go-utils/mapper"
	_string "github.com/liujitcn/go-utils/string"
	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/gen/field"
	"gorm.io/gorm"
)

// UPDATE_PHONE_CODE_CACHE_PREFIX 表示修改手机号验证码缓存前缀。
const UPDATE_PHONE_CODE_CACHE_PREFIX = "admin:auth:phone:update:code:"

// AuthCase 认证业务实例
type AuthCase struct {
	*biz.BaseCase
	baseUserCase   *BaseUserCase
	baseRoleCase   *BaseRoleCase
	baseDeptCase   *BaseDeptCase
	baseTenantCase *BaseTenantCase
	baseMenuCase   *BaseMenuCase
	fileCase       *baseBiz.FileCase
	userInfoMapper *mapper.CopierMapper[
		adminv1.UserInfoForm,
		models.BaseUser,
	]
	profileMapper *mapper.CopierMapper[
		adminv1.UserProfileForm,
		models.BaseUser,
	]
}

// NewAuthCase 创建认证业务实例
func NewAuthCase(
	baseCase *biz.BaseCase,
	baseUserCase *BaseUserCase,
	baseRoleCase *BaseRoleCase,
	baseDeptCase *BaseDeptCase,
	baseTenantCase *BaseTenantCase,
	baseMenuCase *BaseMenuCase,
	fileCase *baseBiz.FileCase,
) *AuthCase {
	return &AuthCase{
		BaseCase:       baseCase,
		baseUserCase:   baseUserCase,
		baseRoleCase:   baseRoleCase,
		baseDeptCase:   baseDeptCase,
		baseTenantCase: baseTenantCase,
		baseMenuCase:   baseMenuCase,
		fileCase:       fileCase,
		userInfoMapper: mapper.NewCopierMapper[
			adminv1.UserInfoForm,
			models.BaseUser,
		](),
		profileMapper: mapper.NewCopierMapper[
			adminv1.UserProfileForm,
			models.BaseUser,
		](),
	}
}

// TreeUserMenu 获取用户菜单
func (c *AuthCase) TreeUserMenu(ctx context.Context) (*adminv1.TreeRouteResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	ctx = selfServiceContext(ctx, authInfo)

	roleQuery := c.baseRoleCase.Query(ctx).BaseRole
	var baseRole *models.BaseRole
	baseRole, err = c.baseRoleCase.Find(ctx,
		repository.Select(roleQuery.TenantID, roleQuery.Code, roleQuery.Menus, roleQuery.Status),
		repository.Where(roleQuery.ID.Eq(authInfo.RoleId)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取用户菜单失败").WithCause(err)
	}
	// 角色被停用时，不允许继续获取菜单。
	if baseRole.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("角色已被禁用")
	}

	query := c.baseMenuCase.Query(ctx).BaseMenu
	var appMenuIDs []int64
	appMenuIDs, err = c.baseMenuCase.listSubtreeIDs(ctx, _const.BASE_MENU_APP_ROOT_ID)
	if err != nil {
		return nil, errorsx.Internal("获取用户菜单失败").WithCause(err)
	}

	opts := make([]repository.QueryOption, 0, 5)
	opts = append(opts, repository.Order(query.Sort.Asc()), repository.Order(query.ID.Asc()))
	opts = append(opts, repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)))
	opts = append(opts, repository.Where(query.Type.In(
		_const.BASE_MENU_TYPE_FOLDER,
		_const.BASE_MENU_TYPE_MENU,
		_const.BASE_MENU_TYPE_EXT_LINK,
	)))
	// 移动端菜单树只承载应用端页面和接口权限，不参与管理后台动态路由。
	opts = append(opts, repository.Where(query.ID.NotIn(appMenuIDs...)))
	// 非超级管理员仅允许查看角色菜单里配置过的菜单。
	if baseRole.Code != coreconst.BASE_ROLE_CODE_SUPER {
		ids := _string.ConvertJsonStringToInt64Array(baseRole.Menus)
		// 角色未配置任何菜单时，直接返回空菜单树。
		if len(ids) == 0 {
			return &adminv1.TreeRouteResponse{Routes: []*adminv1.RouteItem{}}, nil
		}
		opts = append(opts, repository.Where(query.ID.In(ids...)))
	}

	var menuList []*models.BaseMenu
	menuList, err = c.baseMenuCase.List(ctx, opts...)
	if err != nil {
		return nil, errorsx.Internal("获取用户菜单失败").WithCause(err)
	}
	var localizedTitles map[int64]string
	localizedTitles, err = c.baseMenuCase.localizedMenuTitles(ctx, menuList)
	if err != nil {
		return nil, errorsx.Internal("获取用户菜单翻译失败").WithCause(err)
	}

	list := c.baseMenuCase.buildRouteTree(menuList, 0, localizedTitles)
	return &adminv1.TreeRouteResponse{Routes: list}, nil
}

// ListUserButton 获取用户按钮
func (c *AuthCase) ListUserButton(ctx context.Context) (*commonv1.StringValues, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	ctx = selfServiceContext(ctx, authInfo)

	userQuery := c.baseUserCase.Query(ctx).BaseUser
	userOpts := []repository.QueryOption{
		repository.Select(userQuery.TenantID, userQuery.RoleID, userQuery.Status),
		repository.Where(userQuery.ID.Eq(authInfo.UserId)),
	}
	var baseUser *models.BaseUser
	baseUser, err = c.baseUserCase.Find(ctx, userOpts...)
	if err != nil {
		return nil, errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}
	// 用户被停用时，不允许继续获取按钮权限。
	if baseUser.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("账号已被禁用")
	}

	// 查询角色信息
	roleQuery := c.baseRoleCase.Query(ctx).BaseRole
	var baseRole *models.BaseRole
	baseRole, err = c.baseRoleCase.Find(ctx,
		repository.Select(roleQuery.TenantID, roleQuery.Code, roleQuery.Menus),
		repository.Where(roleQuery.ID.Eq(baseUser.RoleID)),
	)
	if err != nil {
		return nil, errorsx.Internal("查询用户按钮权限失败").WithCause(err)
	}

	query := c.baseMenuCase.Query(ctx).BaseMenu

	opts := make([]repository.QueryOption, 0, 4)
	opts = append(opts, repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)))
	opts = append(opts, repository.Where(query.Type.In(_const.BASE_MENU_TYPE_BUTTON)))
	// 非超级管理员仅允许查看角色菜单里配置过的按钮。
	if baseRole.Code != coreconst.BASE_ROLE_CODE_SUPER {
		ids := _string.ConvertJsonStringToInt64Array(baseRole.Menus)
		// 角色未配置任何按钮时，直接返回空按钮集。
		if len(ids) == 0 {
			return &commonv1.StringValues{}, nil
		}
		opts = append(opts, repository.Where(query.ID.In(ids...)))
	}

	var baseMenus []*models.BaseMenu
	baseMenus, err = c.baseMenuCase.List(ctx, opts...)
	if err != nil {
		return nil, errorsx.Internal("查询用户按钮权限失败").WithCause(err)
	}

	permission := make([]string, 0, len(baseMenus))
	for _, item := range baseMenus {
		permission = append(permission, item.Path)
	}

	return &commonv1.StringValues{
		Value: permission,
	}, nil
}

// GetUserInfo 获取用户信息
func (c *AuthCase) GetUserInfo(ctx context.Context) (*adminv1.UserInfoForm, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	ctx = selfServiceContext(ctx, authInfo)

	userQuery := c.baseUserCase.Query(ctx).BaseUser
	userOpts := []repository.QueryOption{
		repository.Select(
			userQuery.ID,
			userQuery.TenantID,
			userQuery.UserName,
			userQuery.NickName,
			userQuery.Phone,
			userQuery.Email,
			userQuery.IDType,
			userQuery.IDCode,
			userQuery.Avatar,
			userQuery.RoleID,
			userQuery.DeptID,
			userQuery.Status,
		),
		repository.Where(userQuery.ID.Eq(authInfo.UserId)),
	}
	var baseUser *models.BaseUser
	baseUser, err = c.baseUserCase.Find(ctx, userOpts...)
	if err != nil {
		return nil, errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}
	// 用户被停用时，不允许继续访问后台信息。
	if baseUser.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("账号已被禁用")
	}

	// 查询角色信息
	roleQuery := c.baseRoleCase.Query(ctx).BaseRole
	var baseRole *models.BaseRole
	baseRole, err = c.baseRoleCase.Find(ctx,
		repository.Select(roleQuery.TenantID, roleQuery.Code, roleQuery.Name),
		repository.Where(roleQuery.ID.Eq(baseUser.RoleID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取用户信息失败").WithCause(err)
	}

	// 查询部门信息
	deptQuery := c.baseDeptCase.Query(ctx).BaseDept
	var baseDept *models.BaseDept
	baseDept, err = c.baseDeptCase.Find(ctx,
		repository.Select(deptQuery.TenantID, deptQuery.Name),
		repository.Where(deptQuery.ID.Eq(baseUser.DeptID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取用户信息失败").WithCause(err)
	}

	// 查询租户信息，用于前端区分默认租户与普通租户展示范围。
	tenantQuery := c.baseTenantCase.Query(ctx).BaseTenant
	var baseTenant *models.BaseTenant
	baseTenant, err = c.baseTenantCase.Find(ctx,
		repository.Select(tenantQuery.Code, tenantQuery.Name),
		repository.Where(tenantQuery.ID.Eq(baseUser.TenantID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取用户信息失败").WithCause(err)
	}

	res := c.userInfoMapper.ToDTO(baseUser)
	res.RoleCode = baseRole.Code
	res.RoleName = baseRole.Name
	res.DeptName = baseDept.Name
	res.TenantId = baseUser.TenantID
	res.TenantCode = baseTenant.Code
	res.TenantName = baseTenant.Name
	return res, nil
}

// GetUserProfile 获取用户资料
func (c *AuthCase) GetUserProfile(ctx context.Context) (*adminv1.UserProfileForm, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	ctx = selfServiceContext(ctx, authInfo)

	userQuery := c.baseUserCase.Query(ctx).BaseUser
	userOpts := []repository.QueryOption{
		repository.Select(
			userQuery.ID,
			userQuery.TenantID,
			userQuery.UserName,
			userQuery.NickName,
			userQuery.Avatar,
			userQuery.Gender,
			userQuery.Phone,
			userQuery.Email,
			userQuery.IDType,
			userQuery.IDCode,
			userQuery.RoleID,
			userQuery.DeptID,
			userQuery.CreatedAt,
			userQuery.Status,
		),
		repository.Where(userQuery.ID.Eq(authInfo.UserId)),
	}
	var baseUser *models.BaseUser
	baseUser, err = c.baseUserCase.Find(ctx, userOpts...)
	if err != nil {
		return nil, errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}
	// 用户被停用时，不允许继续获取个人资料。
	if baseUser.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("账号已被禁用")
	}

	roleQuery := c.baseRoleCase.Query(ctx).BaseRole
	var baseRole *models.BaseRole
	baseRole, err = c.baseRoleCase.Find(ctx,
		repository.Select(roleQuery.TenantID, roleQuery.Name),
		repository.Where(roleQuery.ID.Eq(baseUser.RoleID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取个人资料失败").WithCause(err)
	}

	deptQuery := c.baseDeptCase.Query(ctx).BaseDept
	var baseDept *models.BaseDept
	baseDept, err = c.baseDeptCase.Find(ctx,
		repository.Select(deptQuery.TenantID, deptQuery.Name),
		repository.Where(deptQuery.ID.Eq(baseUser.DeptID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取个人资料失败").WithCause(err)
	}

	res := c.profileMapper.ToDTO(baseUser)
	res.RoleName = baseRole.Name
	res.DeptName = baseDept.Name
	return res, nil
}

// UpdateUserPhone 更新用户手机号
func (c *AuthCase) UpdateUserPhone(ctx context.Context, req *adminv1.UserPhoneForm) error {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	ctx = selfServiceContext(ctx, authInfo)
	cacheKey := c.makeUpdatePhoneCodeCacheKey(authInfo.UserId, req.GetPhone())
	var cacheCode string
	cacheCode, err = c.Cache.Get(cacheKey)
	// 验证码不存在或已过期时，直接返回业务错误。
	if err != nil || cacheCode == "" {
		return errorsx.InvalidArgument("验证码已过期")
	}
	// 验证码不匹配时，直接返回业务错误。
	if cacheCode != req.GetCode() {
		return errorsx.InvalidArgument("验证码错误")
	}

	err = useridentity.UpdatePhone(ctx, c.baseUserCase.tx, c.baseUserCase.BaseUserRepository, authInfo.UserId, authInfo.TenantId, req.GetPhone())
	if err != nil {
		return errorsx.WrapInternal(err, "修改手机号失败")
	}

	err = c.Cache.Del(cacheKey)
	// 验证码缓存删除失败时，只记录日志不影响主流程。
	if err != nil {
		log.Error(fmt.Sprintf("删除修改手机号验证码缓存失败 %v", err))
	}
	return nil
}

// UpdateUserProfile 更新用户资料
func (c *AuthCase) UpdateUserProfile(ctx context.Context, req *adminv1.UserProfileForm) error {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	ctx = selfServiceContext(ctx, authInfo)

	userQuery := c.baseUserCase.Query(ctx).BaseUser
	userOpts := []repository.QueryOption{
		repository.Select(userQuery.TenantID, userQuery.UserName, userQuery.Avatar),
		repository.Where(userQuery.ID.Eq(authInfo.UserId)),
	}
	var oldBaseUser *models.BaseUser
	oldBaseUser, err = c.baseUserCase.Find(ctx, userOpts...)
	if err != nil {
		return errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}
	userName := req.GetUserName()
	if userName == "" {
		userName = oldBaseUser.UserName
	}
	if userName != oldBaseUser.UserName {
		err = c.baseUserCase.validateUserName(ctx, userName)
		if err != nil {
			return err
		}
	}
	baseUser := models.BaseUser{
		ID:       authInfo.UserId,
		TenantID: oldBaseUser.TenantID,
		UserName: userName,
		NickName: req.GetNickName(),
		Avatar:   req.GetAvatar(),
		Gender:   req.GetGender(),
		Email:    req.GetEmail(),
		IDType:   int32(req.GetIdType()),
		IDCode:   req.GetIdCode(),
	}
	err = c.baseUserCase.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err = useridentity.CheckUnique(txCtx, c.baseUserCase.BaseUserRepository, &baseUser); err != nil {
			return err
		}
		query := c.baseUserCase.Query(txCtx).BaseUser
		columns := []field.Expr{query.UserName, query.Email, query.IDType, query.IDCode}
		if baseUser.NickName != "" {
			columns = append(columns, query.NickName)
		}
		if baseUser.Avatar != "" {
			columns = append(columns, query.Avatar)
		}
		if baseUser.Gender != 0 {
			columns = append(columns, query.Gender)
		}
		return c.baseUserCase.Update(txCtx, &baseUser, repository.Select(columns...), repository.Where(query.ID.Eq(baseUser.ID), query.TenantID.Eq(baseUser.TenantID)))
	})
	if err != nil {
		if errorsx.IsDuplicateKey(err) {
			return baseUserUniqueConflict(err)
		}
		return errorsx.WrapInternal(err, "修改个人中心用户信息失败")
	}
	// 删除图片
	c.fileCase.DeleteFile(oldBaseUser.Avatar, baseUser.Avatar)

	return nil
}

// SendPhoneCode 发送更新手机号验证码
func (c *AuthCase) SendPhoneCode(ctx context.Context, req *adminv1.SendPhoneCodeRequest) error {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	ctx = selfServiceContext(ctx, authInfo)
	var userID int64
	userID, err = c.findUserIDByPhone(ctx, authInfo.TenantId, authInfo.UserId, req.GetPhone())
	// 手机号占用查询异常时，统一返回发送失败。
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return errorsx.Internal("发送验证码失败").WithCause(err)
	}
	// 手机号已绑定其他用户时，不允许继续发送验证码。
	if userID > 0 {
		return errorsx.Conflict("手机号已被占用").WithMetadata(map[string]string{
			errorsx.METADATA_KEY_CONFLICT_TYPE: errorsx.CONFLICT_TYPE_UNIQUE_VIOLATION,
			errorsx.METADATA_KEY_RESOURCE:      "base_user",
			errorsx.METADATA_KEY_FIELD:         "phone",
		})
	}

	code := fmt.Sprintf("%06d", rand.IntN(1000000))
	err = c.Cache.Set(c.makeUpdatePhoneCodeCacheKey(authInfo.UserId, req.GetPhone()), code, 5*time.Minute)
	if err != nil {
		return errorsx.Internal("发送验证码失败").WithCause(err)
	}

	// 验证码只保存在短期缓存中，不写入运行日志，避免敏感认证信息泄露。
	return nil
}

// findUserIDByPhone 在发验证码前检查同一租户的其他账号是否占用手机号。
func (c *AuthCase) findUserIDByPhone(ctx context.Context, tenantID, userID int64, phone string) (int64, error) {
	query := c.baseUserCase.Query(ctx).BaseUser
	opts := make([]repository.QueryOption, 0, 2)
	opts = append(opts, repository.Select(query.ID, query.TenantID))
	opts = append(opts, repository.Where(query.TenantID.Eq(tenantID), query.ID.Neq(userID), query.Phone.Eq(phone)))
	baseUser, err := c.baseUserCase.Find(ctx, opts...)
	if err != nil {
		return 0, err
	}
	return baseUser.ID, nil
}

// makeUpdatePhoneCodeCacheKey 生成更新手机号验证码缓存键
func (c *AuthCase) makeUpdatePhoneCodeCacheKey(userID int64, phone string) string {
	digest := sha256.Sum256([]byte(phone))
	return fmt.Sprintf("%s%d:%x", UPDATE_PHONE_CODE_CACHE_PREFIX, userID, digest[:])
}

// selfServiceContext 基于登录用户信息构建豁免角色数据范围的上下文。
// 登录引导与个人资料仅按令牌身份读写本人数据，"仅本人"范围会把这些查询错误过滤为资源不存在。
func selfServiceContext(ctx context.Context, authInfo *data.UserTokenPayload) context.Context {
	selfAuthInfo := *authInfo
	selfAuthInfo.DataScope = kitgorm.DataScopeAll
	return engine.ContextWithAuthClaims(ctx, selfAuthInfo.MakeAuthClaims())
}
