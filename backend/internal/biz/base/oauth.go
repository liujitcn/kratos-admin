package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginaudit"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/password"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-core/resource/i18n"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	kratosHTTP "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/liujitcn/go-utils/crypto"
	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-kit/locker"
	"github.com/liujitcn/kratos-kit/oauth"
	"github.com/liujitcn/kratos-kit/oauth/provider"
	"google.golang.org/protobuf/types/known/structpb"
	"gorm.io/gen"
	"gorm.io/gen/field"
	"gorm.io/gorm"
)

const oauthSceneAdminLogin = "admin_login"

const oauthSceneAdminBind = "admin_bind"
const oauthLoginTicketKeyPrefix = "admin:oauth:login:ticket"
const oauthLoginTicketExpire = 2 * time.Minute

type oauthProviders interface {
	Get(oauth.Type) (provider.OAuth, error)
	Providers() []oauth.Type
}

// OauthCase 处理三方登录授权业务。
type OauthCase struct {
	*biz.BaseCase
	tx                    data.Transaction
	baseThirdAccountCase  *BaseThirdAccountCase
	baseUserCase          *BaseUserCase
	baseRoleCase          *BaseRoleCase
	baseDeptCase          *BaseDeptCase
	loginCase             *LoginCase
	configCase            *ConfigCase
	baseOauthProviderRepo *data.BaseOauthProviderRepository
	baseI18nRepo          *data.BaseI18NRepository
	catalog               *i18n.I18n
	oauthManager          oauthProviders
}

// NewOauthCase 创建三方登录授权业务实例并注入错误本地化目录。
func NewOauthCase(
	baseCase *biz.BaseCase,
	tx data.Transaction,
	baseThirdAccountCase *BaseThirdAccountCase,
	baseUserCase *BaseUserCase,
	baseRoleCase *BaseRoleCase,
	baseDeptCase *BaseDeptCase,
	loginCase *LoginCase,
	configCase *ConfigCase,
	baseOauthProviderRepo *data.BaseOauthProviderRepository,
	baseI18nRepo *data.BaseI18NRepository,
	catalog *i18n.I18n,
	oauthManager *oauth.Manager,
) *OauthCase {
	return &OauthCase{
		BaseCase:              baseCase,
		tx:                    tx,
		baseThirdAccountCase:  baseThirdAccountCase,
		baseUserCase:          baseUserCase,
		baseRoleCase:          baseRoleCase,
		baseDeptCase:          baseDeptCase,
		loginCase:             loginCase,
		configCase:            configCase,
		baseOauthProviderRepo: baseOauthProviderRepo,
		baseI18nRepo:          baseI18nRepo,
		catalog:               catalog,
		oauthManager:          oauthManager,
	}
}

// RefreshTokenExpiresIn 返回 OAuth 登录签发的刷新令牌有效期。
func (c *OauthCase) RefreshTokenExpiresIn() int64 {
	if c == nil || c.loginCase == nil {
		return 0
	}
	return c.loginCase.RefreshTokenExpiresIn()
}

// ListOauthBinding 查询当前用户的三方账号绑定状态。
func (c *OauthCase) ListOauthBinding(ctx context.Context, req *basev1.ListOauthBindingRequest) (*basev1.ListOauthBindingResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}

	var providerRes *basev1.ListOauthProviderResponse
	providerRes, err = c.ListOauthProvider(ctx, nil)
	if err != nil {
		return nil, err
	}

	var thirdAccounts []*models.BaseThirdAccount
	thirdAccounts, err = c.baseThirdAccountCase.ListByUserID(ctx, authInfo.TenantId, authInfo.UserId)
	if err != nil {
		return nil, errorsx.Internal("查询三方账号绑定失败").WithCause(err)
	}
	boundProviderSet := make(map[string]struct{}, len(thirdAccounts))
	for _, item := range thirdAccounts {
		boundProviderSet[item.Provider] = struct{}{}
	}

	bindings := make([]*basev1.OauthBinding, 0, len(providerRes.GetProviders()))
	for _, item := range providerRes.GetProviders() {
		_, bound := boundProviderSet[item.GetProvider()]
		bindings = append(bindings, &basev1.OauthBinding{
			Provider:    item.GetProvider(),
			Name:        item.GetName(),
			Description: item.GetDescription(),
			Bound:       bound,
			Icon:        item.GetIcon(),
			Config:      item.GetConfig(),
		})
	}
	return &basev1.ListOauthBindingResponse{Bindings: bindings}, nil
}

// ListOauthProvider 查询可用于管理端展示的三方登录方式。
func (c *OauthCase) ListOauthProvider(ctx context.Context, req *basev1.ListOauthProviderRequest) (*basev1.ListOauthProviderResponse, error) {
	providerNames := c.oauthManager.Providers()
	if len(providerNames) == 0 {
		return &basev1.ListOauthProviderResponse{Providers: []*basev1.OauthProvider{}}, nil
	}
	names := make([]string, 0, len(providerNames))
	for _, providerName := range providerNames {
		names = append(names, string(providerName))
	}
	query := c.baseOauthProviderRepo.Query(ctx).BaseOauthProvider
	list, err := c.baseOauthProviderRepo.List(ctx, repository.Where(query.Provider.In(names...)), repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)), repository.Order(query.Sort.Asc()), repository.Order(query.ID.Asc()))
	if err != nil {
		return nil, errorsx.Internal("查询三方登录方式失败").WithCause(err)
	}
	targetIDs := make([]int64, 0, len(list))
	for _, item := range list {
		targetIDs = append(targetIDs, item.ID)
	}
	nameMap, err := c.oauthProviderI18nMap(ctx, _const.I18N_TARGET_KEY_BASE_OAUTH_PROVIDER_NAME, targetIDs)
	if err != nil {
		return nil, err
	}
	descriptionMap, err := c.oauthProviderI18nMap(ctx, _const.I18N_TARGET_KEY_BASE_OAUTH_PROVIDER_DESCRIPTION, targetIDs)
	if err != nil {
		return nil, err
	}
	providers := make([]*basev1.OauthProvider, 0, len(list))
	for _, item := range list {
		values := make(map[string]any)
		if err = json.Unmarshal([]byte(item.Config), &values); err != nil {
			return nil, errorsx.Internal("解析Provider个性化配置失败").WithCause(err)
		}
		config, configErr := structpb.NewStruct(values)
		if configErr != nil {
			return nil, errorsx.Internal("转换Provider个性化配置失败").WithCause(configErr)
		}
		name := item.Name
		if localized := nameMap[item.ID]; localized != "" {
			name = localized
		}
		description := item.Description
		if localized := descriptionMap[item.ID]; localized != "" {
			description = localized
		}
		providers = append(providers, &basev1.OauthProvider{Provider: item.Provider, Name: name, Description: description, Icon: item.Icon, Config: config})
	}
	return &basev1.ListOauthProviderResponse{Providers: providers}, nil
}

// oauthProviderI18nMap 查询当前请求语言的 OAuth 登录方式翻译。
func (c *OauthCase) oauthProviderI18nMap(ctx context.Context, targetKey string, targetIDs []int64) (map[int64]string, error) {
	result := make(map[int64]string, len(targetIDs))
	if len(targetIDs) == 0 {
		return result, nil
	}
	locale := biz.LocaleFromContext(ctx)
	query := c.baseI18nRepo.Query(ctx).BaseI18N
	list, err := c.baseI18nRepo.List(ctx, repository.Where(query.TargetKey.Eq(targetKey)), repository.Where(query.TargetID.In(targetIDs...)), repository.Where(query.Locale.Eq(locale)))
	if err != nil {
		return nil, errorsx.Internal("查询三方登录方式翻译失败").WithCause(err)
	}
	for _, item := range list {
		result[item.TargetID] = item.Name
	}
	return result, nil
}

// CreateOauthAuthorization 为两端创建一次性三方登录授权状态。
func (c *OauthCase) CreateOauthAuthorization(ctx context.Context, req *basev1.CreateOauthAuthorizationRequest) (*basev1.CreateOauthAuthorizationResponse, error) {
	var err error
	var redirectURL string
	redirectURL, err = normalizeOauthLoginURL(ctx, req.GetRedirectUrl())
	if err != nil {
		return nil, err
	}

	oauthType := oauth.Type(req.GetProvider())
	var oauthProvider provider.OAuth
	oauthProvider, err = c.oauthManager.Get(oauthType)
	if err != nil {
		return nil, errorsx.InvalidArgument("登录方式不支持").WithCause(err)
	}
	var state string
	var pkce provider.PKCEChallenge
	state, pkce, err = oauth.NewStateWithPKCE(c.Cache, oauth.StatePayload{
		Provider:    oauthType,
		Scene:       oauthSceneAdminLogin,
		RedirectURL: redirectURL,
	}, 0)
	if err != nil {
		return nil, errorsx.Internal("创建三方登录授权失败").WithCause(err)
	}
	authorizationURL := oauthProvider.AuthURL(state, provider.WithPKCE(pkce))
	if authorizationURL == "" {
		return nil, errorsx.InvalidArgument("登录方式不支持跳转授权")
	}
	return &basev1.CreateOauthAuthorizationResponse{AuthorizationUrl: authorizationURL}, nil
}

// CreateOauthBindingAuthorization 创建个人中心三方账号绑定授权地址。
func (c *OauthCase) CreateOauthBindingAuthorization(ctx context.Context, req *basev1.CreateOauthBindingAuthorizationRequest) (*basev1.CreateOauthBindingAuthorizationResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}

	if authInfo.UserId <= 0 {
		return nil, errorsx.Unauthenticated("用户认证失败")
	}
	var safeRedirectURL string
	safeRedirectURL, err = normalizeOauthReturnURL(ctx, req.GetRedirectUrl(), true)
	if err != nil {
		return nil, err
	}

	oauthType := oauth.Type(req.GetProvider())
	var oauthProvider provider.OAuth
	oauthProvider, err = c.oauthManager.Get(oauthType)
	if err != nil {
		return nil, errorsx.InvalidArgument("登录方式不支持").WithCause(err)
	}
	var state string
	var pkce provider.PKCEChallenge
	state, pkce, err = oauth.NewStateWithPKCE(c.Cache, oauth.StatePayload{
		Provider:    oauthType,
		Scene:       oauthSceneAdminBind,
		RedirectURL: safeRedirectURL,
		Extra: map[string]string{
			"tenant_id": strconv.FormatInt(authInfo.TenantId, 10),
			"user_id":   strconv.FormatInt(authInfo.UserId, 10),
		},
	}, 0)
	if err != nil {
		return nil, errorsx.Internal("创建三方账号绑定授权失败").WithCause(err)
	}
	authorizationURL := oauthProvider.AuthURL(state, provider.WithPKCE(pkce))
	if authorizationURL == "" {
		return nil, errorsx.InvalidArgument("登录方式不支持跳转授权")
	}
	return &basev1.CreateOauthBindingAuthorizationResponse{AuthorizationUrl: authorizationURL}, nil
}

// CreateOauthSession 使用非跳转型 OAuth 授权码创建登录会话，静默恢复仅接受已绑定账号。
func (c *OauthCase) CreateOauthSession(ctx context.Context, req *basev1.CreateOauthSessionRequest) (*basev1.CreateOauthSessionResponse, error) {
	// 当前非跳转登录只开放微信小程序，其他 Provider 继续走授权地址回调流程。
	if req.GetProvider() != string(oauth.WechatMini) {
		return nil, errorsx.InvalidArgument("登录方式不支持")
	}
	if !req.GetExistingAccountOnly() && req.GetRecoveryRefreshToken() != "" {
		return nil, errorsx.InvalidArgument("恢复凭据只能用于微信会话恢复")
	}
	var err error
	autoRegister := false
	if !req.GetExistingAccountOnly() {
		autoRegister, err = c.configCase.OauthAutoRegisterEnabled(ctx)
		if err != nil {
			return nil, err
		}
	}
	var openID string
	openID, err = c.getWechatMiniOpenID(ctx, req.GetCode())
	if err != nil {
		return nil, err
	}
	var user *models.BaseUser
	user, err = c.findWechatMiniUserByOpenID(ctx, openID)
	if err != nil {
		if !autoRegister && kratosErrors.Code(err) == 401 {
			return &basev1.CreateOauthSessionResponse{BindingRequired: true}, nil
		}
		if autoRegister && kratosErrors.Code(err) == 401 {
			user, err = c.createWechatMiniUser(ctx, openID)
		}
	}
	if err != nil {
		return nil, err
	}
	if req.GetExistingAccountOnly() && (req.GetRecoveryRefreshToken() == "" || sessionregistry.ValidatedAgreement(ctx, false) == "") {
		return nil, errorsx.Unauthenticated("微信会话不能自动恢复")
	}
	if err = c.loginCase.ValidateExternalLogin(ctx, user); err != nil {
		return nil, err
	}
	var loginRes *basev1.LoginResponse
	loginRes, err = c.loginCase.IssueWechatMiniLogin(ctx, user, req.GetRecoveryRefreshToken())
	if err != nil {
		return nil, err
	}
	return wechatMiniSessionResponse(loginRes), nil
}

// BindOauthSession 校验已有账号并绑定微信小程序账号后创建登录会话。
func (c *OauthCase) BindOauthSession(ctx context.Context, req *basev1.BindOauthSessionRequest) (*basev1.CreateOauthSessionResponse, error) {
	if req.GetProvider() != string(oauth.WechatMini) {
		return nil, errorsx.InvalidArgument("登录方式不支持")
	}
	var err error
	err = c.loginCase.verifyLoginCaptcha(ctx, req.GetCaptchaId(), req.GetCaptchaCode())
	if err != nil {
		return nil, err
	}
	var openID string
	openID, err = c.getWechatMiniOpenID(ctx, req.GetCode())
	if err != nil {
		return nil, err
	}
	var user *models.BaseUser
	user, err = c.loginCase.FindUserByPassword(ctx, req.GetTenantCode(), req.GetUserName(), req.GetPassword())
	if err != nil {
		return nil, err
	}
	if err = c.loginCase.ValidateExternalLogin(ctx, user); err != nil {
		return nil, err
	}

	// 先完成账号校验，再判断绑定关系，避免未认证请求泄露微信账号绑定状态。
	var boundAccount *models.BaseThirdAccount
	boundAccount, err = c.baseThirdAccountCase.FindByProviderIdentifier(ctx, string(oauth.WechatMini), openID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.Internal("微信登录失败").WithCause(err)
	}
	if err == nil && (boundAccount.TenantID != user.TenantID || boundAccount.UserID != user.ID) {
		return nil, errorsx.Conflict("微信账号已绑定")
	}

	var loginRes *basev1.LoginResponse
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if boundAccount == nil {
			err = c.baseThirdAccountCase.CreateBinding(txCtx, user.TenantID, user.ID, string(oauth.WechatMini), openID)
			if err != nil {
				return err
			}
		}
		loginRes, err = c.loginCase.IssueWechatMiniLogin(txCtx, user, "")
		return err
	})
	if err != nil {
		return nil, err
	}
	return wechatMiniSessionResponse(loginRes), nil
}

// SetWechatMiniPassword 仅允许小程序会话重新核对微信绑定后设置第一个密码。
func (c *OauthCase) SetWechatMiniPassword(ctx context.Context, req *basev1.SetWechatMiniPasswordRequest) error {
	if !sessionregistry.IsWechatMini(ctx) {
		return errorsx.PermissionDenied("请在微信小程序首次设置密码")
	}
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	var openID string
	openID, err = c.getWechatMiniOpenID(ctx, req.GetCode())
	if err != nil {
		return err
	}
	var user *models.BaseUser
	user, err = c.findWechatMiniUserByOpenID(ctx, openID)
	if err != nil {
		return err
	}
	if user.ID != authInfo.UserId || user.TenantID != authInfo.TenantId || user.Status != coreconst.STATUS_STATUS_ENABLE {
		return errorsx.PermissionDenied("请使用当前账号绑定的微信设置密码")
	}
	var config loginpolicy.PasswordConfig
	config, err = loginpolicy.LoadPasswordConfig(c.Cache, user.TenantID, user.ID)
	if err != nil {
		return errorsx.Internal("读取密码策略失败").WithCause(err)
	}
	newPassword := req.GetPassword().GetText()
	if err = password.ValidateComplexity(newPassword, config); err != nil {
		return errorsx.InvalidArgument("密码长度或复杂度不符合安全策略").WithCause(err)
	}
	if user.UserCode == "" && utf8.RuneCountInString(user.UserName) > 30 {
		return errorsx.InvalidArgument("用户编号应为 1 至 30 个字符")
	}
	var hash string
	hash, err = crypto.Encrypt(newPassword)
	if err != nil {
		return errorsx.Internal("设置密码失败").WithCause(err)
	}
	return c.writeFirstWechatPassword(ctx, user, hash)
}

// writeFirstWechatPassword 一次性写入密码，只填补空的用户编号。
func (c *OauthCase) writeFirstWechatPassword(ctx context.Context, user *models.BaseUser, hash string) error {
	query := c.baseUserCase.Query(ctx).BaseUser
	updates := []field.AssignExpr{
		query.Password.Value(hash), query.PasswordChangedAt.Value(time.Now()),
		query.MustChangePassword.Value(_const.BASE_USER_PASSWORD_CHANGE_STATUS_NOT_REQUIRED),
	}
	conditions := []gen.Condition{query.ID.Eq(user.ID), query.TenantID.Eq(user.TenantID),
		query.Status.Eq(coreconst.STATUS_STATUS_ENABLE), field.Or(query.Password.Eq(""), query.Password.IsNull())}
	if user.UserCode == "" {
		conditions = append(conditions, query.UserName.Eq(user.UserName), field.Or(query.UserCode.Eq(""), query.UserCode.IsNull()))
		updates = append(updates, query.UserCode.Value(user.UserName))
	}
	result, err := query.WithContext(ctx).Where(conditions...).UpdateSimple(updates...)
	if err != nil {
		if errorsx.IsDuplicateKey(err) {
			return UserIdentityConflict(err)
		}
		return errorsx.Internal("设置密码失败").WithCause(err)
	}
	if result.RowsAffected != 1 {
		return errorsx.Conflict("当前账号无法首次设置密码，请刷新后重试")
	}
	return nil
}

// HandleOauthCallback 校验一次性授权状态并回跳原登录页。
func (c *OauthCase) HandleOauthCallback(ctx context.Context, req *basev1.HandleOauthCallbackRequest) (*basev1.HandleOauthCallbackResponse, error) {
	payload, err := oauth.VerifyState(c.Cache, req.GetState())
	if err != nil {
		return nil, errorsx.InvalidArgument("三方登录状态已失效")
	}
	if payload.Scene == oauthSceneAdminBind {
		return nil, c.handleOauthBindingCallback(ctx, payload, req.GetProvider(), req.GetCode(), req.GetError())
	}
	if payload.Scene != oauthSceneAdminLogin {
		return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError("base.oauth.callback.state_invalid", "三方登录状态无效"))
	}

	oauthType := oauth.Type(req.GetProvider())
	if payload.Provider != oauthType {
		return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError("base.oauth.callback.state_invalid", "三方登录状态无效"))
	}
	if req.GetError() != "" {
		return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError("base.oauth.callback.authorization_failed", "三方授权失败"))
	}
	var oauthUser *provider.User
	oauthUser, err = c.fetchOauthUser(ctx, oauthType, req.GetCode(), payload.PKCE)
	if err != nil {
		return nil, c.oauthRedirectPayload(ctx, payload, "", err)
	}
	identifier := oauthUser.OpenID

	var thirdAccount *models.BaseThirdAccount
	thirdAccount, err = c.baseThirdAccountCase.FindByProviderIdentifier(ctx, req.GetProvider(), identifier)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError(
				"base.oauth.callback.account_unbound",
				"三方账号未绑定，请先使用账号密码登录后到个人中心绑定",
			))
		}
		return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError("base.oauth.callback.login_failed", "三方账号登录失败"))
	}
	if oauthUser.UnionID != "" && thirdAccount.UnionID != oauthUser.UnionID {
		err = c.baseThirdAccountCase.UpdateUnionID(ctx, thirdAccount.TenantID, thirdAccount.UserID, thirdAccount.Provider, oauthUser.UnionID)
		if err != nil {
			return nil, c.oauthRedirectPayload(ctx, payload, "", err)
		}
		thirdAccount.UnionID = oauthUser.UnionID
	}

	var user *models.BaseUser
	query := c.baseUserCase.Query(ctx).BaseUser
	user, err = c.baseUserCase.Find(ctx,
		repository.Select(query.ID, query.TenantID, query.UserName, query.UserCode, query.NickName, query.RoleID, query.DeptID, query.PasswordChangedAt, query.MustChangePassword, query.Status),
		repository.Where(query.ID.Eq(thirdAccount.UserID)),
		repository.Where(query.TenantID.Eq(thirdAccount.TenantID)),
	)
	if err != nil {
		return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError("base.oauth.callback.login_failed", "三方账号登录失败"))
	}
	if err = c.loginCase.ValidateExternalLogin(ctx, user); err != nil {
		return nil, c.oauthRedirectPayload(ctx, payload, "", err)
	}
	var loginRes *basev1.LoginResponse
	loginRes, err = c.loginCase.IssueUserLogin(ctx, user)
	if err != nil {
		return nil, c.oauthRedirectPayload(ctx, payload, "", err)
	}

	var ticket string
	ticket, err = c.createOauthLoginTicket(ctx, loginRes)
	if err != nil {
		return nil, c.oauthRedirectPayload(ctx, payload, "", newOauthCallbackError("base.oauth.callback.login_failed", "三方账号登录失败"))
	}
	return nil, c.oauthRedirectPayload(ctx, payload, ticket, nil)
}

// HandleOauthBindingCallback 处理个人中心三方账号绑定回调。
func (c *OauthCase) HandleOauthBindingCallback(ctx context.Context, req *basev1.HandleOauthBindingCallbackRequest) error {
	payload, err := oauth.VerifyState(c.Cache, req.GetState())
	if err != nil {
		return errorsx.InvalidArgument("三方账号绑定状态已失效")
	}
	return c.handleOauthBindingCallback(ctx, payload, req.GetProvider(), req.GetCode(), req.GetError())
}

// ExchangeOauthTicket 兑换三方登录一次性票据。
func (c *OauthCase) ExchangeOauthTicket(ctx context.Context, req *basev1.ExchangeOauthTicketRequest) (*basev1.ExchangeOauthTicketResponse, error) {
	value, err := c.consumeOauthLoginTicket(req.GetTicket())
	if err != nil {
		return nil, err
	}

	var payload dto.OauthLoginTicketPayload
	err = json.Unmarshal([]byte(value), &payload)
	if err != nil {
		return nil, errorsx.Unauthenticated("三方登录票据无效").WithCause(err)
	}
	if payload.Identity != nil {
		if version := sessionregistry.ValidatedAdminAgreement(ctx); version != "" && payload.AccessToken != "" {
			err = c.loginCase.saveOauthAdminAgreement(payload.Identity.UserId, payload.AccessToken, version)
			if err != nil {
				return nil, err
			}
		}
		loginaudit.Record(ctx, payload.Identity)
	}
	return &basev1.ExchangeOauthTicketResponse{
		AccessToken:            payload.AccessToken,
		RefreshToken:           payload.RefreshToken,
		TokenType:              payload.TokenType,
		ExpiresIn:              payload.ExpiresIn,
		Status:                 payload.Status,
		MfaChallengeId:         payload.MfaChallengeID,
		MfaSetupTicket:         payload.MfaSetupTicket,
		MfaExpiresIn:           payload.MfaExpiresIn,
		MfaMethod:              payload.MfaMethod,
		MfaWebauthnOptionsJson: payload.MfaWebAuthnJSON,
		MfaRememberDays:        payload.MfaRememberDays,
	}, nil
}

// UnbindOauthAccount 解绑当前用户三方账号。
func (c *OauthCase) UnbindOauthAccount(ctx context.Context, req *basev1.UnbindOauthAccountRequest) (err error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	_, err = c.baseThirdAccountCase.FindByUserProvider(ctx, authInfo.TenantId, authInfo.UserId, req.GetProvider())
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errorsx.ResourceNotFound("三方账号未绑定")
		}
		return errorsx.Internal("解绑三方账号失败").WithCause(err)
	}
	if req.GetProvider() == string(oauth.WechatMini) {
		var lease locker.Lease
		lease, err = sessionregistry.AcquireMutation(ctx, c.loginCase.loginLocker, authInfo.UserId, time.Minute)
		if err != nil {
			return errorsx.Conflict("账号会话正在更新，请稍后重试").WithCause(err)
		}
		ctx = lease.Context()
		defer func() {
			if releaseErr := lease.Release(); releaseErr != nil {
				err = errorsx.Internal("释放会话锁失败").WithCause(errors.Join(err, releaseErr))
			}
		}()
		if err = sessionregistry.InvalidateWechatRecovery(c.Cache, authInfo.UserId); err != nil {
			return errorsx.Internal("撤销微信会话恢复凭据失败").WithCause(err)
		}
	}
	err = c.baseThirdAccountCase.DeleteByUserProvider(ctx, authInfo.TenantId, authInfo.UserId, req.GetProvider())
	if err != nil {
		return errorsx.Internal("解绑三方账号失败").WithCause(err)
	}
	return nil
}

// findWechatMiniUserByOpenID 按微信小程序唯一标识查找已绑定的本地用户。
func (c *OauthCase) findWechatMiniUserByOpenID(ctx context.Context, openID string) (*models.BaseUser, error) {
	var err error
	var thirdAccount *models.BaseThirdAccount
	thirdAccount, err = c.baseThirdAccountCase.FindByProviderIdentifier(ctx, string(oauth.WechatMini), openID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errorsx.Unauthenticated("微信账号未绑定，请先绑定已有账号")
		}
		return nil, errorsx.Internal("微信登录失败").WithCause(err)
	}
	var user *models.BaseUser
	query := c.baseUserCase.Query(ctx).BaseUser
	user, err = c.baseUserCase.Find(ctx,
		repository.Select(query.ID, query.TenantID, query.UserName, query.UserCode, query.NickName, query.RoleID, query.DeptID, query.PasswordChangedAt, query.MustChangePassword, query.Status),
		repository.Where(query.ID.Eq(thirdAccount.UserID)),
		repository.Where(query.TenantID.Eq(thirdAccount.TenantID)),
	)
	if err != nil {
		return nil, errorsx.Internal("微信登录失败").WithCause(err)
	}
	return user, nil
}

// createWechatMiniUser 自动创建微信小程序用户，并以本人身份记录创建和初始更新。
func (c *OauthCase) createWechatMiniUser(ctx context.Context, openID string) (*models.BaseUser, error) {
	defaultRole, err := c.baseRoleCase.FindDefaultUser(ctx)
	if err != nil {
		return nil, errorsx.Internal("微信登录默认角色配置错误").WithCause(err)
	}
	var defaultDept *models.BaseDept
	deptQuery := c.baseDeptCase.Query(ctx).BaseDept
	defaultDept, err = c.baseDeptCase.Find(ctx,
		repository.Select(deptQuery.ID, deptQuery.TenantID),
		repository.Where(deptQuery.ID.Eq(_const.BASE_DEPT_ID_APP_USER)),
	)
	if err != nil {
		return nil, errorsx.Internal("微信登录默认部门配置错误").WithCause(err)
	}
	if defaultDept.TenantID != defaultRole.TenantID {
		return nil, errorsx.Internal("微信登录默认部门配置错误")
	}
	userCode := id.NewXID()
	now := time.Now()
	user := &models.BaseUser{
		TenantID:           defaultRole.TenantID,
		UserName:           userCode,
		UserCode:           userCode,
		RoleID:             defaultRole.ID,
		DeptID:             defaultDept.ID,
		PasswordChangedAt:  now,
		PasswordHistory:    "[]",
		MustChangePassword: _const.BASE_USER_PASSWORD_CHANGE_STATUS_NOT_REQUIRED,
		Gender:             _const.BASE_USER_GENDER_SECRET,
		Status:             coreconst.STATUS_STATUS_ENABLE,
		CreatedAt:          now,
	}
	for range 3 {
		err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
			if err = c.baseUserCase.Create(txCtx, user); err != nil {
				return err
			}
			// 用户主键由数据库生成，创建后在同一事务内回填审计字段。
			query := c.baseUserCase.Query(txCtx).BaseUser
			_, err = query.WithContext(txCtx).
				Where(query.ID.Eq(user.ID), query.TenantID.Eq(user.TenantID)).
				UpdateColumnSimple(query.CreatedBy.Value(user.ID), query.UpdatedBy.Value(user.ID))
			if err != nil {
				return err
			}
			return c.baseThirdAccountCase.CreateBinding(txCtx, user.TenantID, user.ID, string(oauth.WechatMini), openID)
		})
		if err == nil {
			return user, nil
		}
		if !errorsx.IsDuplicateKey(err) {
			return nil, errorsx.WrapInternal(err, "微信登录失败")
		}
		userCode = id.NewXID()
		user.ID = 0
		user.UserName = userCode
		user.UserCode = userCode
	}
	return nil, errorsx.Internal("无法生成唯一的用户编号").WithCause(err)
}

// getWechatMiniOpenID 使用授权码获取微信小程序唯一标识。
func (c *OauthCase) getWechatMiniOpenID(ctx context.Context, code string) (string, error) {
	var err error
	var wechatMiniProvider provider.OAuth
	wechatMiniProvider, err = c.oauthManager.Get(oauth.WechatMini)
	if err != nil {
		var providerNotFound *oauth.ProviderNotFoundError
		if errors.As(err, &providerNotFound) {
			return "", errorsx.InvalidArgument("微信小程序登录未配置").WithMetadata(map[string]string{
				"provider": "wechatmini",
			})
		}
		return "", errorsx.Internal("微信登录配置信息错误").WithCause(err)
	}
	var oauthToken *provider.Token
	oauthToken, err = wechatMiniProvider.GetToken(ctx, code, provider.WithGrantType(provider.GrantTypeAuthorizationCode))
	if err != nil {
		return "", errorsx.InvalidArgument("微信登录凭据无效").WithCause(err)
	}
	var oauthUser *provider.User
	oauthUser, err = wechatMiniProvider.GetUser(ctx, oauthToken)
	if err != nil {
		return "", errorsx.InvalidArgument("获取微信用户失败").WithCause(err)
	}
	if oauthUser.OpenID == "" {
		return "", errorsx.Internal("登录失败")
	}
	return oauthUser.OpenID, nil
}

// handleOauthBindingCallback 校验三方账号并写入当前用户绑定关系。
func (c *OauthCase) handleOauthBindingCallback(ctx context.Context, payload *oauth.StatePayload, providerName string, code string, providerError string) error {
	if payload.Scene != oauthSceneAdminBind {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.state_invalid", "三方账号绑定状态无效"))
	}

	oauthType := oauth.Type(providerName)
	if payload.Provider != oauthType {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.state_invalid", "三方账号绑定状态无效"))
	}
	if providerError != "" {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.callback.authorization_failed", "三方授权失败"))
	}
	if code == "" {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.authorization_code_required", "三方授权码不能为空"))
	}

	userID, err := strconv.ParseInt(payload.Extra["user_id"], 10, 64)
	if err != nil || userID <= 0 {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.state_invalid", "三方账号绑定状态无效"))
	}
	var tenantID int64
	tenantID, err = strconv.ParseInt(payload.Extra["tenant_id"], 10, 64)
	if err != nil || tenantID <= 0 {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.state_invalid", "三方账号绑定状态无效"))
	}

	var oauthUser *provider.User
	oauthUser, err = c.fetchOauthUser(ctx, oauthType, code, payload.PKCE)
	if err != nil {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, err)
	}
	identifier := oauthUser.OpenID

	var boundAccount *models.BaseThirdAccount
	boundAccount, err = c.baseThirdAccountCase.FindByProviderIdentifier(ctx, providerName, identifier)
	if err == nil {
		// 已经绑定到当前用户时，直接视为成功，避免重复回调造成误报。
		if boundAccount.TenantID == tenantID && boundAccount.UserID == userID {
			if oauthUser.UnionID != "" && boundAccount.UnionID != oauthUser.UnionID {
				err = c.baseThirdAccountCase.UpdateUnionID(ctx, boundAccount.TenantID, boundAccount.UserID, boundAccount.Provider, oauthUser.UnionID)
				if err != nil {
					return c.oauthBindingRedirectPayload(ctx, payload, providerName, err)
				}
			}
			return c.oauthBindingRedirectPayload(ctx, payload, providerName, nil)
		}
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.account_bound_to_other_user", "三方账号已被其他用户绑定"))
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.failed", "三方账号绑定失败"))
	}

	var userProviderAccount *models.BaseThirdAccount
	userProviderAccount, err = c.baseThirdAccountCase.FindByUserProvider(ctx, tenantID, userID, providerName)
	if err == nil {
		// 同一用户同一 provider 只保留一条绑定，避免登录入口出现歧义。
		if userProviderAccount.Identifier == identifier {
			if oauthUser.UnionID != "" && userProviderAccount.UnionID != oauthUser.UnionID {
				err = c.baseThirdAccountCase.UpdateUnionID(ctx, userProviderAccount.TenantID, userProviderAccount.UserID, userProviderAccount.Provider, oauthUser.UnionID)
				if err != nil {
					return c.oauthBindingRedirectPayload(ctx, payload, providerName, err)
				}
			}
			return c.oauthBindingRedirectPayload(ctx, payload, providerName, nil)
		}
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.current_user_provider_bound", "当前用户已绑定该登录方式"))
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, newOauthCallbackError("base.oauth.binding_callback.failed", "三方账号绑定失败"))
	}

	err = c.baseThirdAccountCase.CreateBinding(ctx, tenantID, userID, providerName, identifier, oauthUser.UnionID)
	if err != nil {
		return c.oauthBindingRedirectPayload(ctx, payload, providerName, err)
	}
	return c.oauthBindingRedirectPayload(ctx, payload, providerName, nil)
}

// fetchOauthUser 通过授权码读取三方账号唯一标识和 Provider 收件标识。
func (c *OauthCase) fetchOauthUser(ctx context.Context, oauthType oauth.Type, code string, pkce provider.PKCEChallenge) (*provider.User, error) {
	var err error
	var oauthProvider provider.OAuth
	oauthProvider, err = c.oauthManager.Get(oauthType)
	if err != nil {
		return nil, errorsx.InvalidArgument("登录方式不支持").WithCause(err)
	}
	var oauthToken *provider.Token
	oauthToken, err = oauthProvider.GetToken(ctx, code, provider.WithGrantType(provider.GrantTypeAuthorizationCode), provider.WithPKCE(pkce))
	if err != nil {
		return nil, errorsx.InvalidArgument("三方授权失败").WithCause(err)
	}
	var oauthUser *provider.User
	oauthUser, err = oauthProvider.GetUser(ctx, oauthToken)
	if err != nil {
		return nil, errorsx.InvalidArgument("获取三方用户失败").WithCause(err)
	}
	if oauthUser.OpenID == "" {
		return nil, errorsx.InvalidArgument("三方账号唯一标识为空")
	}
	return oauthUser, nil
}

// createOauthLoginTicket 缓存三方登录结果并返回一次性票据。
func (c *OauthCase) createOauthLoginTicket(ctx context.Context, loginRes *basev1.LoginResponse) (string, error) {
	payload := dto.OauthLoginTicketPayload{
		Identity:        loginaudit.FromContext(ctx),
		AccessToken:     loginRes.GetAccessToken(),
		RefreshToken:    loginRes.GetRefreshToken(),
		TokenType:       loginRes.GetTokenType(),
		ExpiresIn:       loginRes.GetExpiresIn(),
		Status:          loginRes.GetStatus(),
		MfaChallengeID:  loginRes.GetMfaChallengeId(),
		MfaSetupTicket:  loginRes.GetMfaSetupTicket(),
		MfaExpiresIn:    loginRes.GetMfaExpiresIn(),
		MfaMethod:       loginRes.GetMfaMethod(),
		MfaWebAuthnJSON: loginRes.GetMfaWebauthnOptionsJson(),
		MfaRememberDays: loginRes.GetMfaRememberDays(),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", errorsx.Internal("三方登录票据创建失败").WithCause(err)
	}
	ticket := id.NewGUIDv7NoHyphen()
	err = c.Cache.Set(oauthLoginTicketKey(ticket), string(body), oauthLoginTicketExpire)
	if err != nil {
		return "", errorsx.Internal("三方登录票据创建失败").WithCause(err)
	}
	return ticket, nil
}

// consumeOauthLoginTicket 原子消费三方登录一次性票据，避免同一票据被并发重复兑换。
func (c *OauthCase) consumeOauthLoginTicket(ticket string) (string, error) {
	value, err := c.Cache.GetDel(oauthLoginTicketKey(ticket))
	if err != nil {
		return "", errorsx.Unauthenticated("三方登录票据已失效").WithCause(err)
	}
	return value, nil
}

// oauthRedirectPayload 构造回跳管理端登录页的重定向响应。
func (c *OauthCase) oauthRedirectPayload(ctx context.Context, payload *oauth.StatePayload, ticket string, redirectErr error) error {
	if payload.RedirectURL == "" {
		return newOauthCallbackError("base.oauth.callback.redirect_url_missing", "三方登录回跳地址未配置")
	}
	errorMessage := c.localizedOAuthRedirectError(ctx, redirectErr)
	redirectURL := appendOauthRedirectQuery(payload.RedirectURL, ticket, errorMessage)
	return kratosHTTP.NewRedirect(redirectURL, http.StatusFound)
}

// localizedOAuthRedirectError 按当前请求语言本地化 OAuth 回调错误。
func (c *OauthCase) localizedOAuthRedirectError(ctx context.Context, redirectErr error) string {
	if redirectErr == nil {
		return ""
	}
	fallbackLocale, err := c.Cache.Get(coreconst.I18nDefaultLanguage)
	if err != nil || fallbackLocale == "" {
		// 默认语言缓存不可用时使用编译期主语言，避免重定向错误失去可读文案。
		fallbackLocale = "zh-CN"
	}
	return localizeOAuthRedirectErrorMessage(c.catalog, biz.LocaleFromContext(ctx), fallbackLocale, redirectErr)
}

// oauthBindingRedirectPayload 构造回跳个人中心的三方账号绑定响应。
func (c *OauthCase) oauthBindingRedirectPayload(ctx context.Context, payload *oauth.StatePayload, providerName string, redirectErr error) error {
	if payload.RedirectURL == "" {
		return newOauthCallbackError("base.oauth.binding_callback.redirect_url_missing", "三方账号绑定回跳地址未配置")
	}
	errorMessage := c.localizedOAuthRedirectError(ctx, redirectErr)
	redirectURL := appendOauthBindingRedirectQuery(payload.RedirectURL, providerName, errorMessage)
	return kratosHTTP.NewRedirect(redirectURL, http.StatusFound)
}

// wechatMiniSessionResponse 转换微信小程序登录结果。
func wechatMiniSessionResponse(loginRes *basev1.LoginResponse) *basev1.CreateOauthSessionResponse {
	return &basev1.CreateOauthSessionResponse{
		AccessToken:  loginRes.GetAccessToken(),
		RefreshToken: loginRes.GetRefreshToken(),
		TokenType:    loginRes.GetTokenType(),
		ExpiresIn:    loginRes.GetExpiresIn(),
		Status:       loginRes.GetStatus(),
	}
}

// appendOauthRedirectQuery 为登录页地址追加 OAuth 登录结果参数。
func appendOauthRedirectQuery(redirectURL string, ticket string, errorMessage string) string {
	return appendOauthQueryToURL(redirectURL, func(query url.Values) {
		if ticket != "" {
			query.Set("oauth_ticket", ticket)
		}
		if errorMessage != "" {
			query.Set("oauth_error", errorMessage)
		}
	})
}

// appendOauthBindingRedirectQuery 为个人中心地址追加 OAuth 绑定结果参数。
func appendOauthBindingRedirectQuery(redirectURL string, providerName string, errorMessage string) string {
	return appendOauthQueryToURL(redirectURL, func(query url.Values) {
		if providerName != "" {
			query.Set("oauth_bind_provider", providerName)
		}
		if errorMessage != "" {
			query.Set("oauth_bind_error", errorMessage)
			return
		}
		query.Set("oauth_bind_success", "1")
	})
}

// appendOauthQueryToURL 兼容普通 URL 与 Hash 路由地址追加 OAuth 结果参数。
func appendOauthQueryToURL(targetURL string, apply func(url.Values)) string {
	parsedURL, err := url.Parse(targetURL)
	if err != nil {
		return targetURL
	}
	if parsedURL.Fragment != "" {
		fragmentPath, fragmentQuery, _ := strings.Cut(parsedURL.Fragment, "?")
		query, parseErr := url.ParseQuery(fragmentQuery)
		if parseErr != nil {
			query = url.Values{}
		}
		apply(query)
		parsedURL.Fragment = ""
		baseURL := parsedURL.String()
		if encodedQuery := query.Encode(); encodedQuery != "" {
			return baseURL + "#" + fragmentPath + "?" + encodedQuery
		}
		return baseURL + "#" + fragmentPath
	}
	query := parsedURL.Query()
	apply(query)
	parsedURL.RawQuery = query.Encode()
	return parsedURL.String()
}

// oauthLoginTicketKey 生成三方登录一次性票据缓存键。
func oauthLoginTicketKey(ticket string) string {
	digest := sha256.Sum256([]byte(ticket))
	return fmt.Sprintf("%s:%x", oauthLoginTicketKeyPrefix, digest[:])
}

// normalizeOauthLoginURL 校验并规范化 OAuth 登录页回跳地址，避免票据被重定向到外部站点。
func normalizeOauthLoginURL(ctx context.Context, rawURL string) (string, error) {
	loginURL, err := normalizeOauthReturnURL(ctx, rawURL, true)
	if err != nil {
		return "", err
	}
	var parsedURL *url.URL
	parsedURL, err = url.Parse(loginURL)
	if err != nil {
		return "", errorsx.InvalidArgument("登录页地址无效").WithCause(err)
	}
	// 登录票据只能回到管理端登录路由，避免同源下其他页面误消费或泄露票据。
	if parsedURL.Path != "/login" && !strings.HasSuffix(parsedURL.Path, "/login") && !strings.HasPrefix(parsedURL.Fragment, "/login") {
		return "", errorsx.InvalidArgument("登录页地址无效")
	}
	return loginURL, nil
}

// normalizeOauthReturnURL 校验并规范化 OAuth 回跳地址，只允许相对地址、当前服务同 Host 地址或本地开发地址。
func normalizeOauthReturnURL(ctx context.Context, rawURL string, required bool) (string, error) {
	if rawURL == "" {
		if required {
			return "", errorsx.InvalidArgument("回跳地址不能为空")
		}
		return "", nil
	}
	var err error
	var parsedURL *url.URL
	parsedURL, err = url.Parse(rawURL)
	if err != nil {
		return "", errorsx.InvalidArgument("回跳地址无效").WithCause(err)
	}
	if parsedURL.IsAbs() {
		if !isAllowedOauthAbsoluteURL(ctx, parsedURL) {
			return "", errorsx.InvalidArgument("回跳地址无效")
		}
		return parsedURL.String(), nil
	}
	// 禁止 //example.com 这类 scheme-relative URL 伪装成相对地址。
	if parsedURL.Host != "" || !strings.HasPrefix(parsedURL.Path, "/") {
		return "", errorsx.InvalidArgument("回跳地址无效")
	}
	return parsedURL.String(), nil
}

// isAllowedOauthAbsoluteURL 判断绝对回跳地址是否属于当前站点或本地开发地址。
func isAllowedOauthAbsoluteURL(ctx context.Context, targetURL *url.URL) bool {
	if targetURL.Scheme != "http" && targetURL.Scheme != "https" {
		return false
	}
	request, ok := kratosHTTP.RequestFromServerContext(ctx)
	if !ok || request == nil {
		return false
	}
	// 生产环境只允许完整 origin 一致，避免 OAuth 票据被回跳到同域名的其他端口或协议。
	if oauthOrigin(targetURL.Scheme, targetURL.Host) == oauthOrigin(oauthRequestScheme(request), request.Host) {
		return true
	}
	targetHost := normalizedHostname(targetURL.Host)
	requestHost := normalizedHostname(request.Host)
	// 本地开发常见前后端不同端口，仅对 loopback 地址放宽端口限制。
	return isLoopbackHost(requestHost) && isLoopbackHost(targetHost)
}

// oauthOrigin 规范化 OAuth 回跳地址比较使用的源。
func oauthOrigin(scheme string, host string) string {
	scheme = strings.ToLower(scheme)
	parsedURL := &url.URL{Scheme: scheme, Host: host}
	hostname := strings.ToLower(parsedURL.Hostname())
	if scheme == "" || hostname == "" {
		return ""
	}
	port := parsedURL.Port()
	if port == "" {
		port = defaultOriginPort(scheme)
	}
	if port == "" {
		return ""
	}
	return fmt.Sprintf("%s://%s:%s", scheme, hostname, port)
}

// oauthRequestScheme 获取当前请求的访问协议。
func oauthRequestScheme(request *http.Request) string {
	forwardedProto := strings.ToLower(strings.TrimSpace(strings.Split(request.Header.Get("X-Forwarded-Proto"), ",")[0]))
	if forwardedProto == "http" || forwardedProto == "https" {
		return forwardedProto
	}
	if request.TLS != nil {
		return "https"
	}
	return "http"
}

// defaultOriginPort 返回 HTTP Origin 比较使用的默认端口。
func defaultOriginPort(scheme string) string {
	switch scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

// normalizedHostname 解析并统一 URL Host 中的主机名。
func normalizedHostname(host string) string {
	hostname, _, err := net.SplitHostPort(host)
	if err != nil {
		hostname = host
	}
	return strings.ToLower(strings.Trim(hostname, "[]"))
}

// isLoopbackHost 判断主机名是否为本地开发地址。
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// newOauthCallbackError 构造携带稳定翻译键的 OAuth 回调错误。
func newOauthCallbackError(messageKey string, message string) error {
	return errorsx.WithMessageKey(errorsx.InvalidArgument(message), messageKey, nil)
}

// localizeOAuthRedirectErrorMessage 本地化结构化 OAuth 错误，并保留内部错误原有文案。
func localizeOAuthRedirectErrorMessage(catalog *i18n.I18n, localeValue string, fallbackLocale string, err error) string {
	structured := kratosErrors.FromError(err)
	if structured == nil || structured.Message == "" {
		return ""
	}
	if structured.Reason == errorsx.ReasonInternalError || structured.Reason == "" && structured.Code >= 500 {
		return structured.Message
	}
	if structured.Reason == errorsx.ReasonConflict && structured.Metadata[errorsx.METADATA_KEY_MESSAGE_KEY] == "" {
		err = errorsx.WithMessageKey(structured, errorsx.MessageKey(structured.Message), nil).WithCause(err)
	}
	err = i18n.LocalizeError(catalog, localeValue, fallbackLocale, err)
	return kratosErrors.FromError(err).Message
}
