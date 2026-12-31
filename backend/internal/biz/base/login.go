package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v3/transport"
	"github.com/go-kratos/kratos/v3/transport/http"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"

	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	_const "github.com/liujitcn/kratos-core/const"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginaudit"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/password"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionstate"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	adminconst "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"

	"github.com/liujitcn/go-utils/crypto"
	"github.com/liujitcn/go-utils/id"
	"github.com/liujitcn/gorm-kit/repository"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authData "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/captcha"
	"github.com/liujitcn/kratos-kit/locker"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const loginCaptchaKeyPrefix = "shared:auth:login:captcha"
const loginCaptchaTokenKeyPrefix = "shared:auth:login:captcha:verify"
const loginCaptchaTypeKeyPrefix = "shared:auth:login:captcha:type"
const loginCaptchaTokenExpire = 2 * time.Minute
const loginCaptchaRandomType = "random"
const loginCaptchaTypeDictCode = "captcha_type"
const loginFailureKeyPrefix = "shared:auth:login:failure:v2"

var supportedCaptchaDriverTypes = [...]captcha.DriverType{
	captcha.DriverDigit,
	captcha.DriverString,
	captcha.DriverMath,
	captcha.DriverChinese,
	captcha.DriverSlide,
	captcha.DriverClick,
	captcha.DriverRotate,
}

// accountField 定义认证和找回流程可查询的账号标识。
type accountField int

const (
	accountUserName accountField = iota
	accountPhone
	accountEmail
)

// LoginCase 处理基础登录认证业务。
type LoginCase struct {
	*biz.BaseCase
	baseDeptCase     *BaseDeptCase
	baseRoleCase     *BaseRoleCase
	baseUserCase     *BaseUserCase
	baseTenantRepo   *data.BaseTenantRepository
	baseDictRepo     *data.BaseDictRepository
	baseDictItemRepo *data.BaseDictItemRepository
	mfaCase          *MfaCase
	userToken        *authData.UserToken
	loginPolicyMu    sync.Mutex
	loginLocker      locker.Locker
}

// NewLoginCase 创建登录业务实例。
func NewLoginCase(
	baseCase *biz.BaseCase,
	baseDeptRepo *BaseDeptCase,
	baseRoleRepo *BaseRoleCase,
	baseUserRepo *BaseUserCase,
	baseTenantRepo *data.BaseTenantRepository,
	baseDictRepo *data.BaseDictRepository,
	baseDictItemRepo *data.BaseDictItemRepository,
	mfaCase *MfaCase,
	userToken *authData.UserToken,
	loginLocker locker.Locker,
) *LoginCase {
	return &LoginCase{
		BaseCase:         baseCase,
		baseDeptCase:     baseDeptRepo,
		baseRoleCase:     baseRoleRepo,
		baseUserCase:     baseUserRepo,
		baseTenantRepo:   baseTenantRepo,
		baseDictRepo:     baseDictRepo,
		baseDictItemRepo: baseDictItemRepo,
		mfaCase:          mfaCase,
		userToken:        userToken,
		loginLocker:      loginLocker,
	}
}

// Captcha 生成验证码。
func (c *LoginCase) Captcha(ctx context.Context, req *basev1.CaptchaRequest) (*basev1.CaptchaResponse, error) {
	driverType, ok, err := c.resolveCaptchaDriverType(ctx, req.GetType())
	if err != nil {
		return nil, errorsx.Internal("查询启用验证码类型失败").WithCause(err)
	}
	// 请求的验证码类型不在系统字典支持范围内时，直接拒绝生成。
	if !ok {
		return nil, errorsx.InvalidArgument("验证码类型不支持")
	}

	var challenge *captcha.Challenge
	challenge, err = captcha.NewCaptcha(c.Cache,
		captcha.WithDriverType(driverType),
		captcha.WithKeyPrefix(loginCaptchaKeyPrefix),
	).Generate(ctx)
	if err != nil {
		return nil, errorsx.Internal("生成验证码失败").WithCause(err)
	}
	err = c.Cache.Set(loginCaptchaTypeKey(challenge.ID), string(driverType), captcha.DefaultConfig().Expire)
	if err != nil {
		return nil, errorsx.Internal("验证码类型保存失败").WithCause(err)
	}
	return &basev1.CaptchaResponse{
		CaptchaId:     challenge.ID,
		CaptchaBase64: challenge.Payload,
		Type:          string(driverType),
	}, nil
}

// VerifyCaptcha 预校验验证码并签发一次性登录令牌。
func (c *LoginCase) VerifyCaptcha(ctx context.Context, req *basev1.VerifyCaptchaRequest) (*basev1.VerifyCaptchaResponse, error) {
	driverType, ok := c.captchaDriverTypeByID(req.GetCaptchaId())
	// 验证码类型缺失时，说明验证码已过期或不是当前系统签发。
	if !ok {
		return nil, errorsx.InvalidArgument("验证码错误")
	}
	matched, err := captcha.NewCaptcha(c.Cache,
		captcha.WithDriverType(driverType),
		captcha.WithKeyPrefix(loginCaptchaKeyPrefix),
	).Verify(ctx, req.GetCaptchaId(), req.GetCaptchaCode())
	if err != nil {
		return nil, errorsx.Internal("验证码校验失败").WithCause(err)
	}
	// 验证码校验失败时，不签发可用于登录的一次性令牌。
	if !matched {
		return nil, errorsx.InvalidArgument("验证码错误")
	}

	token := id.NewGUIDv4NoHyphen()
	err = c.Cache.Set(loginCaptchaTokenKey(req.GetCaptchaId(), token), req.GetCaptchaId(), loginCaptchaTokenExpire)
	if err != nil {
		return nil, errorsx.Internal("验证码令牌保存失败").WithCause(err)
	}
	return &basev1.VerifyCaptchaResponse{
		CaptchaToken: token,
		ExpiresIn:    int64(loginCaptchaTokenExpire / time.Second),
	}, nil
}

// Logout 等待令牌轮换结束并撤销已认证的当前会话。
func (c *LoginCase) Logout(ctx context.Context, _ *basev1.LogoutRequest) (err error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	sessionID := sessionregistry.AdminSessionID(ctx)
	if sessionID == "" {
		sessionID = sessionregistry.WechatSessionID(ctx)
	}
	if sessionID == "" {
		return errorsx.Unauthenticated("当前会话已失效")
	}
	var lease locker.Lease
	lease, err = sessionregistry.WaitForMutation(ctx, c.loginLocker, authInfo.UserId)
	if err != nil {
		return errorsx.Conflict("账号会话正在更新，请稍后重试").WithCause(err)
	}
	defer func() {
		if releaseErr := lease.Release(); releaseErr != nil {
			err = errorsx.Internal("释放会话锁失败").WithCause(errors.Join(err, releaseErr))
		}
	}()
	if err = lease.Context().Err(); err != nil {
		return errorsx.Internal("退出登录失败").WithCause(err)
	}
	if err = sessionregistry.RevokeByID(c.Cache, c.userToken, authInfo.UserId, sessionID); err != nil {
		return errorsx.Internal("退出登录失败").WithCause(err)
	}
	return nil
}

// RefreshToken 刷新认证令牌。
func (c *LoginCase) RefreshToken(ctx context.Context, req *basev1.RefreshTokenRequest) (response *basev1.RefreshTokenResponse, err error) {
	refreshToken := req.GetRefreshToken()
	authInfo, err := c.getAuthInfoByRefreshToken(refreshToken)
	if err != nil {
		return nil, err
	}
	var lease locker.Lease
	lease, err = sessionregistry.AcquireMutation(ctx, c.loginLocker, authInfo.UserId, time.Minute)
	if err != nil {
		return nil, errorsx.Conflict("账号会话正在更新，请稍后重试").WithCause(err)
	}
	ctx = lease.Context()
	defer func() {
		if releaseErr := lease.Release(); releaseErr != nil {
			err = errorsx.Internal("释放会话锁失败").WithCause(errors.Join(err, releaseErr))
		}
	}()
	var record sessionregistry.Record
	record, err = sessionregistry.FindByRefreshToken(c.Cache, c.userToken, authInfo.UserId, refreshToken)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, errorsx.Unauthenticated("当前会话已失效").WithCause(err)
		}
		return nil, errorsx.Internal("读取登录会话失败").WithCause(err)
	}
	if requiresServerSession(authInfo.RoleCode) {
		_, err = sessionstate.Validate(c.Cache, record.SessionID, time.Now())
		if err != nil {
			if errors.Is(err, sessionstate.ErrStateNotFound) || errors.Is(err, sessionstate.ErrIdleExpired) || errors.Is(err, sessionstate.ErrMaxLifetimeExpired) {
				if !record.WechatMini || errors.Is(err, sessionstate.ErrStateNotFound) {
					if err = sessionregistry.Remove(c.Cache, c.userToken, record); err != nil {
						return nil, errorsx.Internal("撤销过期会话失败").WithCause(err)
					}
				}
				return nil, errorsx.Unauthenticated("会话已超时，请重新登录")
			}
			return nil, errorsx.Internal("校验会话状态失败").WithCause(err)
		}
	}
	userQuery := c.baseUserCase.Query(ctx).BaseUser
	userOpts := []repository.QueryOption{
		repository.Select(
			userQuery.ID,
			userQuery.TenantID,
			userQuery.UserName,
			userQuery.UserCode,
			userQuery.RoleID,
			userQuery.DeptID,
			userQuery.PasswordChangedAt,
			userQuery.MustChangePassword,
			userQuery.Status,
		),
		repository.Where(userQuery.ID.Eq(authInfo.UserId)),
	}
	var user *models.BaseUser
	user, err = c.baseUserCase.Find(ctx, userOpts...)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errorsx.Unauthenticated("刷新认证令牌失败")
		}
		return nil, errorsx.Internal("刷新认证令牌失败").WithCause(err)
	}
	// all_required 策略在登录阶段就强制完成 MFA 验证或绑定（信任设备视同通过）后才签发令牌，
	// 刷新是既有会话的延续而非重新登录，这里不能按策略二次拦截，否则静默刷新必然失败。
	authInfo, err = c.buildAuthInfo(ctx, user)
	if err != nil {
		return nil, err
	}

	// 每次刷新同时轮换 Refresh Token，旧令牌立即失效，避免被重放。
	var accessToken string
	accessToken, err = c.userToken.GenerateAccessTokenForSession(authInfo, record.SessionID)
	if err != nil {
		return nil, errorsx.Internal("刷新认证令牌失败").WithCause(err)
	}
	refreshExpiresAt := time.Now().Add(time.Duration(c.userToken.GetRefreshTokenExpires()) * time.Second)
	var nextRefreshToken string
	nextRefreshToken, err = c.userToken.GenerateRefreshTokenForSession(authInfo, record.SessionID)
	if err != nil {
		return nil, errorsx.Internal("刷新认证令牌失败").WithCause(err)
	}
	if err = c.setRefreshTokenAuth(nextRefreshToken, authInfo, c.userToken.GetRefreshTokenExpires()); err != nil {
		return nil, errorsx.Internal("刷新认证令牌失败").WithCause(err)
	}
	if err = c.Cache.Del(refreshTokenAuthKey(refreshToken)); err != nil {
		return nil, errorsx.Internal("刷新认证令牌失败").WithCause(err)
	}
	if err = sessionregistry.UpdateTokens(c.Cache, record.SessionID, accessToken, nextRefreshToken, refreshExpiresAt); err != nil {
		return nil, errorsx.Internal("更新登录会话失败").WithCause(err)
	}
	if requiresServerSession(authInfo.RoleCode) {
		if err = sessionstate.MarkTokenIssued(c.Cache, record.SessionID, time.Now()); err != nil {
			return nil, errorsx.Unauthenticated("会话已超时，请重新登录").WithCause(err)
		}
	}
	loginaudit.Record(ctx, authInfo)
	return &basev1.RefreshTokenResponse{
		TokenType:    engine.BearerWord,
		AccessToken:  accessToken,
		RefreshToken: nextRefreshToken,
		ExpiresIn:    c.userToken.GetAccessTokenExpires(),
	}, nil
}

// Login 校验验证码，并在指定租户使用用户名和密码登录。
func (c *LoginCase) Login(ctx context.Context, req *basev1.LoginRequest) (*basev1.LoginResponse, error) {
	err := c.verifyLoginCaptcha(ctx, req.GetCaptchaId(), req.GetCaptchaCode())
	if err != nil {
		return nil, err
	}
	var user *models.BaseUser
	user, err = c.FindUserByPassword(ctx, req.GetTenantCode(), req.GetUserName(), req.GetPassword())
	if err != nil {
		return nil, err
	}
	return c.IssueUserLogin(ctx, user)
}

// ValidateExternalLogin 将来源策略和密码有效期应用到 OAuth 等非密码登录入口。
func (c *LoginCase) ValidateExternalLogin(ctx context.Context, user *models.BaseUser) error {
	var err error
	var loginSourcePolicy loginpolicy.PolicySet
	loginSourcePolicy, err = loginpolicy.LoadFromCacheStrict(c.Cache)
	if err != nil {
		return errorsx.Internal("读取登录来源策略失败").WithCause(err)
	}
	if blocked, reason := loginSourcePolicy.EvaluateFor(user.TenantID, user.ID, loginClientIP(ctx), loginMAC(ctx), loginRegion(ctx), loginDevice(ctx), time.Now()); blocked {
		return errorsx.PermissionDenied(reason)
	}
	return nil
}

// VerifyMfa 校验登录阶段的 TOTP 或恢复码并签发正式令牌。
func (c *LoginCase) VerifyMfa(ctx context.Context, req *basev1.VerifyMfaRequest) (*basev1.LoginResponse, error) {
	user, err := c.mfaCase.VerifyLoginChallenge(ctx, req)
	if err != nil {
		return nil, err
	}
	return c.issueUserToken(ctx, user, false, "")
}

// BeginMfaEnrollment 开始登录阶段的强制 MFA 绑定。
func (c *LoginCase) BeginMfaEnrollment(ctx context.Context, req *basev1.BeginMfaEnrollmentRequest) (*basev1.BeginMfaEnrollmentResponse, error) {
	res, err := c.mfaCase.BeginMfaSetup(ctx, &basev1.BeginMfaSetupRequest{SetupTicket: req.GetSetupTicket()})
	if err != nil {
		return nil, err
	}
	return &basev1.BeginMfaEnrollmentResponse{
		SetupTicket:         res.GetSetupTicket(),
		OtpauthUri:          res.GetOtpauthUri(),
		ExpiresIn:           res.GetExpiresIn(),
		Method:              res.GetMethod(),
		WebauthnOptionsJson: res.GetWebauthnOptionsJson(),
	}, nil
}

// ConfirmMfaEnrollment 确认登录阶段的强制 MFA 绑定。
func (c *LoginCase) ConfirmMfaEnrollment(ctx context.Context, req *basev1.ConfirmMfaEnrollmentRequest) (*basev1.ConfirmMfaEnrollmentResponse, error) {
	res, err := c.mfaCase.ConfirmMfaSetup(ctx, &basev1.ConfirmMfaSetupRequest{SetupTicket: req.GetSetupTicket(), Code: req.GetCode(), WebauthnResponseJson: req.GetWebauthnResponseJson()})
	if err != nil {
		return nil, err
	}
	return &basev1.ConfirmMfaEnrollmentResponse{Enabled: res.GetEnabled(), RecoveryCodes: res.GetRecoveryCodes()}, nil
}

// FindUserByPassword 在指定租户验证用户名和密码，复用登录失败锁定规则。
func (c *LoginCase) FindUserByPassword(ctx context.Context, tenantCode, userName string, encryptedPassword *commonv1.SecretCrypto) (*models.BaseUser, error) {
	if tenantCode == "" || userName == "" {
		return nil, errorsx.InvalidArgument("请填写租户编码和用户名")
	}
	policy, err := loginpolicy.LoadFromCacheStrict(c.Cache)
	if err != nil {
		return nil, errorsx.Internal("读取登录来源策略失败").WithCause(err)
	}
	var tenant *models.BaseTenant
	tenant, err = c.findTenantByCode(ctx, tenantCode)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errorsx.Internal("查询租户失败").WithCause(err)
	}
	lookupKey := "identifier:" + userName
	if tenant == nil || tenant.Status != _const.STATUS_STATUS_ENABLE {
		return nil, c.rejectPassword(ctx, tenantCode, lookupKey, policy, 0, 0)
	}
	tenantCode = tenant.Code
	var user *models.BaseUser
	user, err = c.findUserByIdentifier(ctx, tenant.ID, userName, accountUserName)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, c.rejectPassword(ctx, tenantCode, lookupKey, policy, tenant.ID, 0)
	}
	if err != nil {
		return nil, err
	}
	accountKey := "user:" + strconv.FormatInt(user.ID, 10)
	if err = c.checkLoginPolicy(ctx, tenantCode, accountKey, policy, tenant.ID, user.ID); err != nil {
		return nil, err
	}
	if blocked, reason := policy.EvaluateFor(tenant.ID, user.ID, loginClientIP(ctx), loginMAC(ctx), loginRegion(ctx), loginDevice(ctx), time.Now()); blocked {
		return nil, errorsx.PermissionDenied(reason)
	}
	if err = crypto.Verify(encryptedPassword.GetText(), user.Password); user.Password == "" || err != nil {
		return nil, c.rejectPassword(ctx, tenantCode, accountKey, policy, tenant.ID, user.ID)
	}
	if err = c.clearLoginFailures(ctx, tenantCode, accountKey); err != nil {
		return nil, errorsx.Internal("清理登录失败状态失败").WithCause(err)
	}
	return user, nil
}

// findUserByIdentifier 按指定字段查找用户，有重复历史数据时拒绝匹配。
func (c *LoginCase) findUserByIdentifier(ctx context.Context, tenantID int64, identifier string, kind accountField) (*models.BaseUser, error) {
	query := c.baseUserCase.Query(ctx).BaseUser
	column := query.UserName
	switch kind {
	case accountPhone:
		column = query.Phone
	case accountEmail:
		column = query.Email
	case accountUserName:
	default:
		return nil, errorsx.InvalidArgument("登录方式不支持")
	}
	opts := []repository.QueryOption{
		repository.Where(query.TenantID.Eq(tenantID), column.Eq(identifier)),
		repository.Limit(2),
		repository.Select(query.ID, query.TenantID, query.UserName, query.UserCode, query.RoleID, query.DeptID,
			query.Password, query.PasswordChangedAt, query.MustChangePassword, query.Status),
	}
	users, err := c.baseUserCase.List(ctx, opts...)
	if err != nil {
		return nil, errorsx.Internal("查询登录账号失败").WithCause(err)
	}
	if len(users) != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	return users[0], nil
}

// rejectPassword 记录认证失败并返回统一的登录错误。
func (c *LoginCase) rejectPassword(ctx context.Context, tenantCode, accountKey string, policy loginpolicy.PolicySet, tenantID, userID int64) error {
	err := c.checkLoginPolicy(ctx, tenantCode, accountKey, policy, tenantID, userID)
	if err != nil {
		return err
	}
	if err = c.recordLoginFailure(ctx, tenantCode, accountKey, policy, tenantID, userID); err != nil {
		return errorsx.Internal("记录登录失败状态失败").WithCause(err)
	}
	return errorsx.Unauthenticated("用户名或密码错误")
}

// IssueUserLogin 根据 MFA 状态决定返回登录挑战或签发正式令牌。
func (c *LoginCase) IssueUserLogin(ctx context.Context, user *models.BaseUser) (*basev1.LoginResponse, error) {
	decision, err := c.mfaCase.PrepareLogin(ctx, user)
	if err != nil {
		return nil, err
	}
	if decision != nil {
		return decision, nil
	}
	return c.issueUserToken(ctx, user, false, "")
}

// IssueWechatMiniLogin 在微信凭证已验证后签发仅用于应用端的会话。
func (c *LoginCase) IssueWechatMiniLogin(ctx context.Context, user *models.BaseUser, recoveryRefreshToken string) (*basev1.LoginResponse, error) {
	return c.issueUserToken(ctx, user, true, recoveryRefreshToken)
}

// issueUserToken 校验账号关联状态，并按统一并发登录策略签发指定用途的会话令牌。
func (c *LoginCase) issueUserToken(ctx context.Context, user *models.BaseUser, wechatMini bool, recoveryRefreshToken string) (response *basev1.LoginResponse, err error) {
	var lease locker.Lease
	lease, err = sessionregistry.AcquireMutation(ctx, c.loginLocker, user.ID, 5*time.Minute)
	if err != nil {
		return nil, errorsx.Conflict("账号正在登录，请稍后重试").WithCause(err)
	}
	ctx = lease.Context()
	defer func() {
		if releaseErr := lease.Release(); releaseErr != nil {
			err = errorsx.Internal("释放登录锁失败").WithCause(errors.Join(err, releaseErr))
			response = nil
		}
	}()
	var authInfo *authData.UserTokenPayload
	authInfo, err = c.buildAuthInfo(ctx, user)
	if err != nil {
		return nil, err
	}
	allowConcurrentLogin := false
	status := basev1.LoginStatus_LOGIN_STATUS_AUTHENTICATED
	if requiresServerSession(authInfo.RoleCode) {
		var policySet loginpolicy.PolicySet
		policySet, err = loginpolicy.LoadFromCacheStrict(c.Cache)
		if err != nil {
			return nil, errorsx.Internal("读取登录策略失败").WithCause(err)
		}
		allowConcurrentLogin = policySet.AllowConcurrentLoginFor(user.TenantID, user.ID)
		passwordExpired := password.IsExpiredAtWithMaxAge(user.PasswordChangedAt, time.Now(), policySet.PasswordMaxAgeDaysFor(user.TenantID, user.ID))
		if user.MustChangePassword == adminconst.BASE_USER_PASSWORD_CHANGE_STATUS_REQUIRED || passwordExpired {
			status = basev1.LoginStatus_LOGIN_STATUS_PASSWORD_CHANGE_REQUIRED
		}
	}
	agreementVersion := sessionregistry.ValidatedAdminAgreement(ctx)
	if wechatMini {
		agreementVersion = sessionregistry.ValidatedAgreement(ctx, true)
	}
	var previous sessionregistry.Record
	if recoveryRefreshToken != "" {
		previous, err = sessionregistry.FindExpiredWechatRecovery(c.Cache, user.ID, recoveryRefreshToken, time.Now())
		if isLoginCacheMiss(err) {
			return nil, errorsx.Unauthenticated("微信会话不能自动恢复")
		}
		if err != nil {
			return nil, errorsx.Internal("读取待恢复微信会话失败").WithCause(err)
		}
		if status == basev1.LoginStatus_LOGIN_STATUS_PASSWORD_CHANGE_REQUIRED {
			return nil, errorsx.PermissionDenied("密码需要更新，请主动登录")
		}
		if agreementVersion == "" {
			agreementVersion, err = sessionregistry.WechatAgreementVersion(c.Cache, previous.SessionID)
			if err != nil {
				return nil, errorsx.Internal("读取协议确认失败").WithCause(err)
			}
			if agreementVersion == "" || agreementVersion != sessionregistry.ValidatedAgreement(ctx, false) {
				return nil, errorsx.InvalidArgument("协议内容已更新，请刷新并重新确认").WithMetadata(map[string]string{"agreement_confirmation_required": "true"})
			}
		}
		if err = sessionregistry.Remove(c.Cache, c.userToken, previous); err != nil {
			return nil, errorsx.Internal("清理已过期微信会话失败").WithCause(err)
		}
	}
	if !allowConcurrentLogin {
		if recoveryRefreshToken != "" {
			err = sessionregistry.RemoveActive(c.Cache, c.userToken, authInfo.UserId)
		} else {
			err = sessionregistry.RemoveAll(c.Cache, c.userToken, authInfo.UserId)
		}
		if err != nil {
			return nil, errorsx.Internal("清理旧登录会话失败").WithCause(err)
		}
	}
	sessionID := id.NewGUIDv4NoHyphen()

	// 生成访问令牌
	var accessToken string
	var refreshToken string
	issuedAt := time.Now()
	accessToken, refreshToken, err = c.userToken.GenerateTokenForSession(authInfo, sessionID)
	if err != nil {
		return nil, errorsx.Internal("登录失败").WithCause(err)
	}
	record := sessionregistry.NewRecord(authInfo.UserId, authInfo.UserName, authInfo.TenantCode, loginClientIP(ctx), loginDevice(ctx), loginUserAgent(ctx), accessToken, refreshToken, issuedAt)
	record.SessionID = sessionID
	record.WechatMini = wechatMini
	if wechatMini {
		record.RefreshExpiresAt = issuedAt.Add(time.Duration(c.userToken.GetRefreshTokenExpires()) * time.Second)
	}
	err = c.setRefreshTokenAuth(refreshToken, authInfo, c.userToken.GetRefreshTokenExpires())
	if err != nil {
		cleanupErr := sessionregistry.Remove(c.Cache, c.userToken, record)
		return nil, errorsx.Internal("登录失败").WithCause(errors.Join(err, cleanupErr))
	}
	if requiresServerSession(authInfo.RoleCode) {
		_, err = sessionstate.Start(c.Cache, sessionID, loginClientIP(ctx), loginDevice(ctx), time.Now())
		if err != nil {
			cleanupErr := sessionregistry.Remove(c.Cache, c.userToken, record)
			return nil, errorsx.Internal("创建会话状态失败").WithCause(errors.Join(err, cleanupErr))
		}
	}
	if err = sessionregistry.Register(c.Cache, record); err != nil {
		cleanupErr := sessionregistry.Remove(c.Cache, c.userToken, record)
		return nil, errorsx.Internal("保存登录会话失败").WithCause(errors.Join(err, cleanupErr))
	}
	if agreementVersion != "" {
		if wechatMini {
			err = sessionregistry.ConfirmWechatAgreement(c.Cache, sessionID, agreementVersion)
		} else {
			err = sessionregistry.SaveAdminAgreement(c.Cache, sessionID, agreementVersion)
		}
		if err != nil {
			cleanupErr := sessionregistry.Remove(c.Cache, c.userToken, record)
			return nil, errorsx.Internal("保存协议确认失败").WithCause(errors.Join(err, cleanupErr))
		}
	}
	if recoveryRefreshToken != "" {
		// 签发期间若有整账号撤销，清理刚创建的会话并返回失效。
		err = sessionregistry.CheckWechatRecoveryRevocation(c.Cache, previous)
		if err != nil {
			cleanupErr := sessionregistry.Remove(c.Cache, c.userToken, record)
			if isLoginCacheMiss(err) && cleanupErr == nil {
				return nil, errorsx.Unauthenticated("微信会话不能自动恢复")
			}
			return nil, errorsx.Internal("复核微信会话撤销状态失败").WithCause(errors.Join(err, cleanupErr))
		}
	}
	if err = ctx.Err(); err != nil {
		cleanupErr := sessionregistry.Remove(c.Cache, c.userToken, record)
		return nil, errorsx.Internal("登录租约已失效").WithCause(errors.Join(err, cleanupErr))
	}
	loginaudit.Record(ctx, authInfo)
	return &basev1.LoginResponse{
		TokenType:    engine.BearerWord,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    c.userToken.GetAccessTokenExpires(),
		Status:       status,
	}, nil
}

// saveOauthAdminAgreement 在浏览器兑换登录票据时记录对协议的同意。
func (c *LoginCase) saveOauthAdminAgreement(userID int64, accessToken, version string) error {
	record, err := sessionregistry.FindByAccessToken(c.Cache, c.userToken, userID, accessToken)
	if err != nil {
		return errorsx.Internal("读取登录会话失败").WithCause(err)
	}
	if err = sessionregistry.SaveAdminAgreement(c.Cache, record.SessionID, version); err != nil {
		return errorsx.Internal("保存协议确认失败").WithCause(err)
	}
	return nil
}

// RefreshTokenExpiresIn 返回刷新令牌有效期，供 HTTP Cookie 生命周期使用。
func (c *LoginCase) RefreshTokenExpiresIn() int64 {
	if c == nil || c.userToken == nil {
		return 0
	}
	return c.userToken.GetRefreshTokenExpires()
}

// buildAuthInfo 查询用户关联状态并构造认证载荷。
func (c *LoginCase) buildAuthInfo(ctx context.Context, user *models.BaseUser) (*authData.UserTokenPayload, error) {
	// 用户被停用时，不允许签发新的登录令牌。
	if user.Status != _const.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("账号已被禁用")
	}

	var err error
	// 查询角色信息
	roleQuery := c.baseRoleCase.Query(ctx).BaseRole
	roleOpts := []repository.QueryOption{
		repository.Select(roleQuery.TenantID, roleQuery.Code, roleQuery.Name, roleQuery.DataScope, roleQuery.Status),
		repository.Where(roleQuery.ID.Eq(user.RoleID)),
	}
	var role *models.BaseRole
	role, err = c.baseRoleCase.Find(ctx, roleOpts...)
	if err != nil {
		return nil, errorsx.Internal("登录失败").WithCause(err)
	}
	// 角色被停用时，不允许继续登录后台。
	if role.Status != _const.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("角色已被禁用")
	}

	// 查询部门信息
	deptQuery := c.baseDeptCase.Query(ctx).BaseDept
	deptOpts := []repository.QueryOption{
		repository.Select(deptQuery.TenantID, deptQuery.Name, deptQuery.Status),
		repository.Where(deptQuery.ID.Eq(user.DeptID)),
	}
	var dept *models.BaseDept
	dept, err = c.baseDeptCase.Find(ctx, deptOpts...)
	if err != nil {
		return nil, errorsx.Internal("登录失败").WithCause(err)
	}
	// 部门被停用时，不允许继续登录后台。
	if dept.Status != _const.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("部门已被禁用")
	}

	tenantQuery := c.baseTenantRepo.Query(ctx).BaseTenant
	tenantOpts := []repository.QueryOption{
		repository.Select(tenantQuery.Code, tenantQuery.Status),
		repository.Where(tenantQuery.ID.Eq(user.TenantID)),
	}
	var baseTenant *models.BaseTenant
	baseTenant, err = c.baseTenantRepo.Find(ctx, tenantOpts...)
	if err != nil {
		return nil, errorsx.Internal("登录失败").WithCause(err)
	}
	// 租户被停用时，不允许继续登录后台。
	if baseTenant.Status != _const.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("租户已被禁用")
	}

	return &authData.UserTokenPayload{
		UserId:     user.ID,
		UserCode:   user.UserCode,
		UserName:   user.UserName,
		RoleId:     user.RoleID,
		RoleCode:   role.Code,
		RoleName:   role.Name,
		DataScope:  role.DataScope,
		TenantId:   user.TenantID,
		TenantCode: baseTenant.Code,
		DeptId:     user.DeptID,
		DeptName:   dept.Name,
	}, nil
}

// findTenantByCode 按编码查询租户。
func (c *LoginCase) findTenantByCode(ctx context.Context, code string) (*models.BaseTenant, error) {
	query := c.baseTenantRepo.Query(ctx).BaseTenant
	opts := make([]repository.QueryOption, 0, 2)
	opts = append(opts, repository.Select(query.ID, query.Code, query.Status))
	opts = append(opts, repository.Where(query.Code.Eq(code)))
	return c.baseTenantRepo.Find(ctx, opts...)
}

// setRefreshTokenAuth 保存刷新令牌关联的认证信息。
func (c *LoginCase) setRefreshTokenAuth(refreshToken string, authInfo *authData.UserTokenPayload, expiresIn int64) error {
	if refreshToken == "" || authInfo == nil {
		return errorsx.Unauthenticated("刷新认证令牌失败")
	}

	payload, err := json.Marshal(authInfo)
	if err != nil {
		return errorsx.Internal("保存刷新认证信息失败").WithCause(err)
	}
	return c.Cache.Set(refreshTokenAuthKey(refreshToken), string(payload), time.Duration(expiresIn)*time.Second)
}

// getAuthInfoByRefreshToken 根据刷新令牌读取认证信息。
func (c *LoginCase) getAuthInfoByRefreshToken(refreshToken string) (*authData.UserTokenPayload, error) {
	if refreshToken == "" {
		return nil, errorsx.Unauthenticated("刷新认证令牌失败")
	}
	payload, err := c.Cache.GetDel(refreshTokenAuthKey(refreshToken))
	if err != nil {
		if !isLoginCacheMiss(err) {
			return nil, errorsx.Internal("读取刷新认证信息失败").WithCause(err)
		}
		return nil, errorsx.Unauthenticated("刷新认证令牌失败").WithCause(err)
	}

	authInfo := &authData.UserTokenPayload{}
	err = json.Unmarshal([]byte(payload), authInfo)
	if err != nil {
		return nil, errorsx.Unauthenticated("刷新认证令牌失败").WithCause(err)
	}

	if !c.userToken.IsRefreshTokenValid(authInfo.UserId, refreshToken) {
		return nil, errorsx.Unauthenticated("刷新认证令牌失败")
	}
	return authInfo, nil
}

// checkLoginPolicy 检查账号是否处于已启用策略定义的登录失败锁定窗口。
func (c *LoginCase) checkLoginPolicy(ctx context.Context, tenantCode, userName string, policySet loginpolicy.PolicySet, tenantID, userID int64) error {
	maxAttempts, lockWindow := policySet.FailureConfig(tenantID, userID)
	if maxAttempts <= 0 || lockWindow <= 0 {
		return nil
	}
	c.loginPolicyMu.Lock()
	defer c.loginPolicyMu.Unlock()
	var err error
	for _, key := range loginFailureKeys(tenantCode, userName, loginClientIP(ctx)) {
		_, err = c.Cache.Get(loginFailureLockKeyFromKey(key))
		if err == nil {
			return errorsx.PermissionDenied("登录失败次数过多，请稍后再试")
		}
		if !isLoginCacheMiss(err) {
			return errorsx.Internal("读取登录策略状态失败").WithCause(err)
		}
	}
	return nil
}

// recordLoginFailure 记录账号登录失败次数并在达到阈值后短暂锁定。
func (c *LoginCase) recordLoginFailure(ctx context.Context, tenantCode, userName string, policySet loginpolicy.PolicySet, tenantID, userID int64) error {
	maxAttempts, lockWindow := policySet.FailureConfig(tenantID, userID)
	if maxAttempts <= 0 || lockWindow <= 0 {
		return nil
	}
	c.loginPolicyMu.Lock()
	defer c.loginPolicyMu.Unlock()
	var err error
	for _, key := range loginFailureKeys(tenantCode, userName, loginClientIP(ctx)) {
		var attempts int64
		attempts, err = c.Cache.Incr(key)
		if err != nil {
			return err
		}
		if attempts == 1 {
			if err = c.Cache.Expire(key, lockWindow); err != nil {
				return err
			}
		}
		if attempts >= int64(maxAttempts) {
			if err = c.Cache.Set(loginFailureLockKeyFromKey(key), "1", lockWindow); err != nil {
				return err
			}
		}
	}
	return nil
}

// clearLoginFailures 清除账号成功登录后的失败计数。
func (c *LoginCase) clearLoginFailures(ctx context.Context, tenantCode, userName string) error {
	c.loginPolicyMu.Lock()
	defer c.loginPolicyMu.Unlock()
	var err error
	for _, key := range loginFailureKeys(tenantCode, userName, loginClientIP(ctx)) {
		err = c.Cache.Del(key)
		if err != nil {
			return err
		}
		err = c.Cache.Del(loginFailureLockKeyFromKey(key))
		if err != nil {
			return err
		}
	}
	return nil
}

// verifyLoginCaptcha 校验登录请求携带的验证码或行为验证码令牌。
func (c *LoginCase) verifyLoginCaptcha(ctx context.Context, captchaID, captchaCode string) error {
	driverType, ok := c.captchaDriverTypeByID(captchaID)
	// 登录阶段先通过 captcha_id 取回类型，避免依赖验证码 ID 命名格式。
	if !ok {
		return errorsx.InvalidArgument("验证码错误")
	}
	matched, err := captcha.NewCaptcha(c.Cache,
		captcha.WithDriverType(driverType),
		captcha.WithKeyPrefix(loginCaptchaKeyPrefix),
	).Verify(ctx, captchaID, captchaCode)
	if err != nil {
		return errorsx.Internal("验证码校验失败").WithCause(err)
	}
	if matched {
		return nil
	}
	// 预校验会删除原始答案并签发 token，原始 code 未命中时再兼容 token 登录。
	var consumed bool
	consumed, err = c.consumeLoginCaptchaToken(captchaID, captchaCode)
	if err != nil {
		return err
	}
	if consumed {
		return nil
	}
	return errorsx.InvalidArgument("验证码错误")
}

// consumeLoginCaptchaToken 校验并消费验证码预校验签发的一次性令牌。
func (c *LoginCase) consumeLoginCaptchaToken(captchaID, token string) (bool, error) {
	key := loginCaptchaTokenKey(captchaID, token)
	value, err := c.Cache.Get(key)
	if err != nil || value != captchaID {
		return false, nil
	}
	err = c.Cache.Del(key)
	if err != nil {
		return false, errorsx.Internal("验证码令牌消费失败").WithCause(err)
	}
	return true, nil
}

// captchaDriverTypeByID 根据验证码 ID 查询生成时保存的校验驱动类型。
func (c *LoginCase) captchaDriverTypeByID(captchaID string) (captcha.DriverType, bool) {
	captchaType, err := c.Cache.Get(loginCaptchaTypeKey(captchaID))
	if err != nil {
		return captcha.DriverDigit, false
	}
	driverType, ok := captchaDriverType(captchaType)
	// 验证码 ID 不承载类型语义，需要回读生成时保存的类型。
	return driverType, ok
}

// captchaDriverType 根据配置值解析验证码驱动类型。
func captchaDriverType(captchaType string) (captcha.DriverType, bool) {
	// 兼容未配置验证码类型的历史场景，默认继续使用数字验证码。
	switch captchaType {
	case "", string(captcha.DriverDigit):
		return captcha.DriverDigit, true
	case string(captcha.DriverString):
		return captcha.DriverString, true
	case string(captcha.DriverMath):
		return captcha.DriverMath, true
	case string(captcha.DriverChinese):
		return captcha.DriverChinese, true
	case string(captcha.DriverSlide):
		return captcha.DriverSlide, true
	case string(captcha.DriverClick):
		return captcha.DriverClick, true
	case string(captcha.DriverRotate):
		return captcha.DriverRotate, true
	default:
		return captcha.DriverDigit, false
	}
}

// loginFailureKey 生成带租户隔离的登录失败状态缓存键。
func loginFailureKey(tenantCode, userName, clientIP string) string {
	digest := sha256.Sum256([]byte(tenantCode + "\x00" + userName + "\x00" + clientIP))
	return fmt.Sprintf("%s:%x", loginFailureKeyPrefix, digest[:])
}

// loginFailureAccountKey 生成不受来源地址影响的账号级失败状态键。
func loginFailureAccountKey(tenantCode, userName string) string {
	digest := sha256.Sum256([]byte(tenantCode + "\x00" + userName))
	return fmt.Sprintf("%s:account:%x", loginFailureKeyPrefix, digest[:])
}

// loginFailureKeys 返回账号级和来源级登录失败状态键。
func loginFailureKeys(tenantCode, userName, clientIP string) []string {
	return []string{loginFailureAccountKey(tenantCode, userName), loginFailureKey(tenantCode, userName, clientIP)}
}

// loginFailureLockKeyFromKey 生成指定失败状态的锁定键。
func loginFailureLockKeyFromKey(key string) string {
	return key + ":lock"
}

// requiresServerSession 判断角色是否属于需要后台会话生命周期控制的管理账号。
func requiresServerSession(roleCode string) bool {
	return roleCode != _const.BASE_ROLE_CODE_USER && roleCode != _const.BASE_ROLE_CODE_AUTHUSER
}

// isLoginCacheMiss 判断登录锁定键不存在，而不是缓存服务不可用。
func isLoginCacheMiss(err error) bool {
	if err == nil || errors.Is(err, redis.Nil) {
		return err != nil
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "key not found") || strings.Contains(message, "key expired") || strings.Contains(message, "not found")
}

// loginClientIP 与审计日志共用受信代理解析，防止伪造来源绕过登录限制。
func loginClientIP(ctx context.Context) string {
	transportValue, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	httpValue, ok := transportValue.(*http.Transport)
	if !ok || httpValue.Request() == nil {
		return ""
	}
	return securityconfig.Current().ClientIP(httpValue.Request())
}

// loginDevice 从请求头提取设备标识，优先使用客户端显式设备标识并回退到 User-Agent。
func loginDevice(ctx context.Context) string {
	transportValue, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	httpValue, ok := transportValue.(*http.Transport)
	if !ok || httpValue.Request() == nil {
		return ""
	}
	if deviceID := httpValue.RequestHeader().Get("X-Device-ID"); deviceID != "" {
		return deviceID
	}
	return httpValue.RequestHeader().Get("User-Agent")
}

// loginUserAgent 从请求头提取客户端用户代理信息。
func loginUserAgent(ctx context.Context) string {
	transportValue, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	httpValue, ok := transportValue.(*http.Transport)
	if !ok || httpValue.Request() == nil {
		return ""
	}
	return httpValue.RequestHeader().Get("User-Agent")
}

// loginMAC 从请求头读取客户端提供的 MAC/设备硬件标识。
func loginMAC(ctx context.Context) string {
	transportValue, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	httpValue, ok := transportValue.(*http.Transport)
	if !ok || httpValue.Request() == nil {
		return ""
	}
	return httpValue.RequestHeader().Get("X-MAC-Address")
}

// loginRegion 从受信任网关注入的请求头读取地区编码。
func loginRegion(ctx context.Context) string {
	transportValue, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	httpValue, ok := transportValue.(*http.Transport)
	if !ok || httpValue.Request() == nil {
		return ""
	}
	return httpValue.RequestHeader().Get("X-Region-Code")
}

// resolveCaptchaDriverType 解析验证码请求类型，随机类型从启用字典项中选择。
func (c *LoginCase) resolveCaptchaDriverType(ctx context.Context, captchaType string) (captcha.DriverType, bool, error) {
	if captchaType != loginCaptchaRandomType {
		driverType, ok := captchaDriverType(captchaType)
		return driverType, ok, nil
	}

	driverType, err := c.randomCaptchaDriverType(ctx)
	if err != nil {
		return captcha.DriverDigit, false, err
	}
	return driverType, true, nil
}

// randomCaptchaDriverType 从验证码字典的启用项中随机选择驱动类型。
func (c *LoginCase) randomCaptchaDriverType(ctx context.Context) (captcha.DriverType, error) {
	dictQuery := c.baseDictRepo.Query(ctx).BaseDict
	dictOpts := make([]repository.QueryOption, 0, 2)
	dictOpts = append(dictOpts, repository.Where(dictQuery.Code.Eq(loginCaptchaTypeDictCode)))
	dictOpts = append(dictOpts, repository.Where(dictQuery.Status.Eq(_const.STATUS_STATUS_ENABLE)))
	dict, err := c.baseDictRepo.Find(ctx, dictOpts...)
	if err != nil {
		return captcha.DriverDigit, err
	}

	itemQuery := c.baseDictItemRepo.Query(ctx).BaseDictItem
	itemOpts := make([]repository.QueryOption, 0, 2)
	itemOpts = append(itemOpts, repository.Where(itemQuery.DictID.Eq(dict.ID)))
	itemOpts = append(itemOpts, repository.Where(itemQuery.Status.Eq(_const.STATUS_STATUS_ENABLE)))
	var items []*models.BaseDictItem
	items, err = c.baseDictItemRepo.List(ctx, itemOpts...)
	if err != nil {
		return captcha.DriverDigit, err
	}

	enabledTypes := make([]captcha.DriverType, 0, len(supportedCaptchaDriverTypes))
	for _, item := range items {
		for _, driverType := range supportedCaptchaDriverTypes {
			if item.Value != string(driverType) {
				continue
			}
			enabledTypes = append(enabledTypes, driverType)
			break
		}
	}
	if len(enabledTypes) == 0 {
		return captcha.DriverDigit, errorsx.Internal("没有启用的验证码类型")
	}
	return enabledTypes[rand.IntN(len(enabledTypes))], nil
}

// loginCaptchaTokenKey 生成验证码预校验令牌缓存键。
func loginCaptchaTokenKey(captchaID, token string) string {
	digest := sha256.Sum256([]byte(captchaID + "\x00" + token))
	return fmt.Sprintf("%s:%x", loginCaptchaTokenKeyPrefix, digest[:])
}

// loginCaptchaTypeKey 生成验证码类型缓存键。
func loginCaptchaTypeKey(captchaID string) string {
	digest := sha256.Sum256([]byte(captchaID))
	return fmt.Sprintf("%s:%x", loginCaptchaTypeKeyPrefix, digest[:])
}

// refreshTokenAuthKey 生成刷新令牌认证信息缓存键。
func refreshTokenAuthKey(refreshToken string) string {
	return sessionregistry.RefreshTokenAuthKey(refreshToken)
}
