package biz

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	baseBiz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/useridentity"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	_const "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"

	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/system/app/utils"

	"github.com/go-kratos/kratos/v3/log"
	"github.com/liujitcn/go-utils/mapper"
	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/oauth"
	"github.com/liujitcn/kratos-kit/oauth/provider"
	"gorm.io/gen"
	"gorm.io/gen/field"
	"gorm.io/gorm"
)

// CACHE_KEY_WX_ACCESS_TOKEN 表示微信访问令牌缓存键。
const CACHE_KEY_WX_ACCESS_TOKEN = "app:auth:wx:access-token"

// AuthCase 处理应用端用户认证资料业务。
type AuthCase struct {
	*biz.BaseCase
	baseUserCase     *BaseUserCase
	oauthManager     *oauth.Manager
	configCase       *baseBiz.ConfigCase
	thirdAccountCase *baseBiz.BaseThirdAccountCase
	tx               data.Transaction
	profileMapper    *mapper.CopierMapper[
		appv1.UserProfileForm,
		models.BaseUser,
	]
}

// NewAuthCase 创建应用端用户认证资料业务实例。
func NewAuthCase(
	baseCase *biz.BaseCase,
	baseUserCase *BaseUserCase,
	oauthManager *oauth.Manager,
	configCase *baseBiz.ConfigCase,
	thirdAccountCase *baseBiz.BaseThirdAccountCase,
	tx data.Transaction,
) *AuthCase {
	return &AuthCase{
		BaseCase:         baseCase,
		baseUserCase:     baseUserCase,
		oauthManager:     oauthManager,
		configCase:       configCase,
		thirdAccountCase: thirdAccountCase,
		tx:               tx,
		profileMapper: mapper.NewCopierMapper[
			appv1.UserProfileForm,
			models.BaseUser,
		](),
	}
}

// GetUserProfile 获取当前登录用户信息
func (c *AuthCase) GetUserProfile(ctx context.Context) (*appv1.UserProfileForm, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	ctx = selfServiceContext(ctx, authInfo)

	var user *models.BaseUser
	query := c.baseUserCase.Query(ctx).BaseUser
	user, err = c.baseUserCase.Find(ctx,
		repository.Select(query.ID, query.TenantID, query.UserName, query.UserCode, query.Password, query.NickName, query.Gender, query.Phone, query.Email, query.IDType, query.IDCode, query.Avatar, query.Status),
		repository.Where(query.ID.Eq(authInfo.UserId)),
	)
	if err != nil {
		return nil, errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}
	// 用户被停用时，不允许继续获取个人信息。
	if user.Status != _const.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("账号已被禁用")
	}

	res := c.profileMapper.ToDTO(user)
	res.UserCode = new(user.UserCode)
	res.Phone = new(user.Phone)
	res.H5PasswordSet = new(user.Password != "")
	var editable bool
	editable, err = c.configCase.OauthAutoRegisterEnabled(ctx)
	if err != nil {
		return nil, err
	}
	res.UserNameEditable = new(editable)
	_, err = c.thirdAccountCase.FindByUserProvider(ctx, user.TenantID, user.ID, string(oauth.WechatMini))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.Internal("查询微信绑定失败").WithCause(err)
	}
	res.WechatMiniBound = new(err == nil)
	return res, nil
}

// UpdateUserProfile 修改个人中心用户信息
func (c *AuthCase) UpdateUserProfile(ctx context.Context, req *appv1.UserProfileForm) error {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	ctx = selfServiceContext(ctx, authInfo)

	var oldBaseUser *models.BaseUser
	query := c.baseUserCase.Query(ctx).BaseUser
	oldBaseUser, err = c.baseUserCase.Find(ctx,
		repository.Select(query.ID, query.TenantID, query.Avatar, query.UserName, query.UserCode, query.Status),
		repository.Where(query.ID.Eq(authInfo.UserId)),
	)
	if err != nil {
		return errorsx.ResourceNotFound("用户不存在").WithCause(err)
	}
	originalAvatar := oldBaseUser.Avatar

	if oldBaseUser.Status != _const.STATUS_STATUS_ENABLE {
		return errorsx.PermissionDenied("账号已被禁用")
	}
	profile := &models.BaseUser{
		ID: oldBaseUser.ID, TenantID: oldBaseUser.TenantID,
		NickName: req.GetNickName(), Gender: req.GetGender(), Avatar: req.GetAvatar(),
		Phone: req.GetPhone(), Email: req.GetEmail(), IDType: int32(req.GetIdType()), IDCode: req.GetIdCode(),
	}
	columns := []field.Expr{query.NickName, query.Gender, query.Avatar, query.Email, query.IDType, query.IDCode}
	if req.Phone != nil {
		columns = append(columns, query.Phone)
	}
	name := req.GetUserName()
	changeName := name != "" && name != oldBaseUser.UserName
	if changeName {
		var editable bool
		editable, err = c.configCase.OauthAutoRegisterEnabled(ctx)
		if err != nil {
			return err
		}
		if !editable {
			return errorsx.PermissionDenied("当前配置不允许修改用户名")
		}
		if err = c.configCase.ValidateProfileUserName(ctx, name); err != nil {
			return err
		}
		if oldBaseUser.UserCode == "" && utf8.RuneCountInString(name) > 30 {
			return errorsx.InvalidArgument("用户编号应为 1 至 30 个字符")
		}
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err = useridentity.CheckUnique(txCtx, c.baseUserCase.BaseUserRepository, profile); err != nil {
			return err
		}
		user := c.baseUserCase.Query(txCtx).BaseUser
		conditions := []gen.Condition{user.ID.Eq(authInfo.UserId), user.TenantID.Eq(oldBaseUser.TenantID), user.Status.Eq(_const.STATUS_STATUS_ENABLE)}
		if changeName {
			conditions = append(conditions, user.UserName.Eq(oldBaseUser.UserName))
			profile.UserName = name
			columns = append(columns, user.UserName)
			if oldBaseUser.UserCode == "" {
				conditions = append(conditions, field.Or(user.UserCode.Eq(""), user.UserCode.IsNull()))
				profile.UserCode = name
				columns = append(columns, user.UserCode)
			}
		}
		var result gen.ResultInfo
		result, err = user.WithContext(txCtx).Where(conditions...).Select(columns...).Updates(profile)
		if err != nil {
			return err
		}
		if result.RowsAffected == 0 && changeName {
			return errorsx.Conflict("账号资料已变更，请刷新后重试")
		}
		return nil
	})
	if err != nil {
		if errorsx.IsDuplicateKey(err) {
			return baseBiz.UserIdentityConflict(err)
		}
		return errorsx.WrapInternal(err, "修改个人中心用户信息失败")
	}
	// 删除被替换的旧头像文件
	oss := c.OSS
	// OSS 可用时，尝试清理被替换掉的历史头像文件。
	if oss != nil {
		// 新头像为空或发生变更时，旧头像文件需要尝试删除。
		if originalAvatar != "" && originalAvatar != req.GetAvatar() {
			// 头像字段保存浏览器访问路径，先转换为 OSS 对象路径再删除，避免根目录重复拼接。
			objectPath, pathErr := baseBiz.ObjectFilePath(originalAvatar)
			if pathErr != nil {
				log.Error(fmt.Sprintf("DeleteFile %v", pathErr))
			} else if objectPath != "" && !strings.HasPrefix(objectPath, "http://") && !strings.HasPrefix(objectPath, "https://") {
				// 外部地址文件不属于本地 OSS 管理范围，跳过删除；删除失败时只记录日志不影响主流程。
				if err = oss.DeleteFile(objectPath); err != nil {
					log.Error(fmt.Sprintf("DeleteFile %v", err))
				}
			}
		}
	}
	return nil
}

// BindUserPhone 手机号授权
func (c *AuthCase) BindUserPhone(ctx context.Context, req *appv1.BindUserPhoneRequest) (*appv1.BindUserPhoneResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	ctx = selfServiceContext(ctx, authInfo)

	var accessToken string
	accessToken, err = c.Cache.Get(CACHE_KEY_WX_ACCESS_TOKEN)
	// 本地缓存未命中 access token 时，回源微信重新获取。
	if err != nil {
		var oauthProvider provider.OAuth
		oauthProvider, err = c.oauthManager.Get(oauth.WechatMini)
		if err != nil {
			var providerNotFound *oauth.ProviderNotFoundError
			if errors.As(err, &providerNotFound) {
				return nil, errorsx.InvalidArgument("微信小程序手机号授权未配置").WithMetadata(map[string]string{
					"provider": "wechatmini",
				})
			}
			return nil, errorsx.Internal("微信登录配置信息错误").WithCause(err)
		}
		var token *provider.Token
		token, err = oauthProvider.GetToken(ctx, "", provider.WithGrantType(provider.GrantTypeClientCredentials))
		// 微信 access token 获取失败时，直接返回授权失败。
		if err != nil {
			return nil, errorsx.Internal("手机号授权失败").WithCause(err)
		}
		accessToken = token.AccessToken
		cacheTTL := time.Duration(token.ExpiresIn-300) * time.Second
		// 有效期不足 300 秒时不再预留刷新缓冲，避免生成非正缓存时长。
		if token.ExpiresIn <= 300 {
			cacheTTL = time.Duration(token.ExpiresIn) * time.Second
		}
		// 新 access token 缓存失败时，只记录日志不影响主流程。
		err = c.Cache.Set(CACHE_KEY_WX_ACCESS_TOKEN, accessToken, cacheTTL)
		if err != nil {
			log.Error(fmt.Sprintf("SetWxAccessTokenCache %v", err))
		}
	}

	var phone *utils.PhoneNumber
	phone, err = utils.GetPhoneNumber(accessToken, req.GetCode())
	if err != nil {
		return nil, errorsx.Internal("手机号授权失败").WithCause(err)
	}
	// 微信侧返回手机号授权错误时，直接返回授权失败。
	if phone.ErrCode != 0 {
		return nil, errorsx.InvalidArgument("手机号授权凭据无效").WithMetadata(map[string]string{
			"provider":      "wechat",
			"provider_code": fmt.Sprintf("%d", phone.ErrCode),
		})
	}

	phoneNumber := phone.PhoneInfo.PhoneNumber
	err = useridentity.UpdatePhone(ctx, c.tx, c.baseUserCase.BaseUserRepository, authInfo.UserId, authInfo.TenantId, phoneNumber)
	if err != nil {
		return nil, errorsx.WrapInternal(err, "手机号授权失败")
	}
	return &appv1.BindUserPhoneResponse{Phone: phoneNumber}, nil
}

// selfServiceContext 基于登录用户信息构建豁免角色数据范围的上下文。
// 个人资料仅按令牌身份读写本人数据，"仅本人"范围会把这些查询错误过滤为资源不存在。
func selfServiceContext(ctx context.Context, authInfo *authdata.UserTokenPayload) context.Context {
	selfAuthInfo := *authInfo
	selfAuthInfo.DataScope = kitgorm.DataScopeAll
	return engine.ContextWithAuthClaims(ctx, selfAuthInfo.MakeAuthClaims())
}
