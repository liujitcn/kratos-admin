package biz

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/go-kratos/kratos/v3/log"
	"github.com/liujitcn/go-utils/crypto"
	"github.com/liujitcn/gorm-kit/repository"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/loginpolicy"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/password"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/notification"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/cache"
	"github.com/liujitcn/kratos-kit/locker"
	"github.com/liujitcn/kratos-kit/notify"
	"google.golang.org/protobuf/proto"
	"gorm.io/gen"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const resetTicketTTL = 20 * time.Minute

// PasswordRecoveryCase 处理应用端邮箱验证与密码重置。
type PasswordRecoveryCase struct {
	*biz.BaseCase
	baseUserRepo  *data.BaseUserRepository
	categoryRepo  *data.BaseMessageCategoryRepository
	providerRepo  *data.BaseMessageProviderRepository
	templateRepo  *data.BaseMessageTemplateRepository
	mailer        *notification.ProviderManager
	configCase    *ConfigCase
	loginCase     *LoginCase
	mfaCase       *MfaCase
	tx            data.Transaction
	dispatchSlots chan struct{}
}

// NewPasswordRecoveryCase 创建应用端密码找回业务，复用站点配置和邮件渠道。
func NewPasswordRecoveryCase(
	baseCase *biz.BaseCase,
	baseUserRepo *data.BaseUserRepository,
	categoryRepo *data.BaseMessageCategoryRepository,
	providerRepo *data.BaseMessageProviderRepository,
	templateRepo *data.BaseMessageTemplateRepository,
	mailer *notification.ProviderManager,
	configCase *ConfigCase,
	loginCase *LoginCase,
	mfaCase *MfaCase,
	tx data.Transaction,
) *PasswordRecoveryCase {
	return &PasswordRecoveryCase{
		BaseCase: baseCase, baseUserRepo: baseUserRepo,
		categoryRepo: categoryRepo, providerRepo: providerRepo, templateRepo: templateRepo,
		mailer: mailer, configCase: configCase, loginCase: loginCase, mfaCase: mfaCase, tx: tx,
		dispatchSlots: make(chan struct{}, 16),
	}
}

// RequestPasswordRecovery 校验验证码和限流，将账号判断及发送安排在后台。
func (c *PasswordRecoveryCase) RequestPasswordRecovery(ctx context.Context, req *basev1.RequestPasswordRecoveryRequest) error {
	err := c.rateLimit("request:ip:"+loginClientIP(ctx), 10, 1.0/30)
	if err != nil {
		return err
	}
	if err = c.loginCase.verifyLoginCaptcha(ctx, req.GetCaptchaId(), req.GetCaptchaCode()); err != nil {
		return err
	}
	var smtpProvider *models.BaseMessageProvider
	smtpProvider, err = c.findRecoveryEmailProvider(ctx)
	if err != nil {
		return err
	}
	var emailTemplate dto.PasswordRecoveryEmail
	emailTemplate, err = c.loadResetEmailTemplate(ctx, smtpProvider.ID, password.RecoveryClient(req.GetClient()))
	if err != nil {
		return errorsx.Internal("密码重置邮件链接不可用").WithCause(err)
	}
	// 响应与账号是否存在、是否有资格及邮件是否送达无关。
	select {
	case c.dispatchSlots <- struct{}{}:
		request := proto.CloneOf(req)
		go func() {
			defer func() { <-c.dispatchSlots }()
			sendCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if sendErr := c.deliverResetEmail(sendCtx, request, smtpProvider, emailTemplate); sendErr != nil {
				log.Warn("密码重置邮件发送失败", "client", request.GetClient())
			}
		}()
	default:
		return errorsx.RateLimited("请求过于频繁，请稍后再试")
	}
	return nil
}

// deliverResetEmail 唯一定位已启用的账号，只向账号保存的邮箱发送带移动端主标题的重置邮件。
func (c *PasswordRecoveryCase) deliverResetEmail(ctx context.Context, req *basev1.RequestPasswordRecoveryRequest, provider *models.BaseMessageProvider, emailTemplate dto.PasswordRecoveryEmail) error {
	tenant, err := c.loginCase.findTenantByCode(ctx, req.GetTenantCode())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if tenant.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil
	}
	var kind accountField
	switch req.GetIdentifierType() {
	case basev1.PasswordRecoveryIdentifier_PASSWORD_RECOVERY_IDENTIFIER_USERNAME:
		kind = accountUserName
	case basev1.PasswordRecoveryIdentifier_PASSWORD_RECOVERY_IDENTIFIER_EMAIL:
		kind = accountEmail
	case basev1.PasswordRecoveryIdentifier_PASSWORD_RECOVERY_IDENTIFIER_PHONE:
		kind = accountPhone
	default:
		return nil
	}
	var user *models.BaseUser
	user, err = c.loginCase.findUserByIdentifier(ctx, tenant.ID, req.GetIdentifier(), kind)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	user, err = c.recoveryUser(ctx, tenant.ID, user.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if user.Email == "" {
		return nil
	}
	if err = c.rateLimit("send:user:"+strconv.FormatInt(user.ID, 10), 1, 1.0/60); err != nil {
		return err
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	payload := dto.PasswordRecoveryTicket{
		Client: password.RecoveryClient(req.GetClient()), UserID: user.ID, TenantID: tenant.ID, TenantCode: tenant.Code,
		Email: user.Email, PasswordDigest: recoveryDigest(user.Password), UserUpdatedAt: user.UpdatedAt,
	}
	var link string
	link, err = emailTemplate.Origin.Link(payload.Client, token)
	if err != nil {
		return err
	}
	var content string
	content, err = renderResetEmail(emailTemplate, link)
	if err != nil {
		return err
	}
	var serialized []byte
	serialized, err = json.Marshal(payload)
	if err != nil {
		return err
	}
	if err = c.Cache.Set(recoveryTicketKey(token), string(serialized), resetTicketTTL); err != nil {
		return err
	}
	return c.sendEmail(ctx, provider, user.Email, emailTemplate.Title, content)
}

// loadResetEmailTemplate 按申请时的语言读取移动端主标题，生成邮件标题并校验重置链接和正文。
func (c *PasswordRecoveryCase) loadResetEmailTemplate(ctx context.Context, providerID int64, client password.RecoveryClient) (dto.PasswordRecoveryEmail, error) {
	categoryQuery := c.categoryRepo.Query(ctx).BaseMessageCategory
	opts := []repository.QueryOption{
		repository.Where(categoryQuery.Code.Eq(_const.MessageCategoryPasswordRecovery), categoryQuery.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
	}
	category, err := c.categoryRepo.Find(ctx, opts...)
	if err != nil {
		return dto.PasswordRecoveryEmail{}, fmt.Errorf("读取密码重置邮件分类: %w", err)
	}
	templateQuery := c.templateRepo.Query(ctx).BaseMessageTemplate
	opts = []repository.QueryOption{repository.Where(templateQuery.CategoryID.Eq(category.ID), templateQuery.ProviderID.Eq(providerID))}
	var item *models.BaseMessageTemplate
	item, err = c.templateRepo.Find(ctx, opts...)
	if err != nil {
		return dto.PasswordRecoveryEmail{}, fmt.Errorf("读取密码重置邮件模板: %w", err)
	}
	if item.ContentFormat != int32(basev1.MessageContentFormat_MESSAGE_CONTENT_FORMAT_PLAIN_TEXT) {
		return dto.PasswordRecoveryEmail{}, errors.New("密码重置邮件模板需要纯文本正文")
	}
	var config dto.PasswordRecoveryTemplateConfig
	if err = json.Unmarshal([]byte(item.Config), &config); err != nil {
		return dto.PasswordRecoveryEmail{}, fmt.Errorf("读取密码重置邮件站点参数: %w", err)
	}
	var previewLink string
	previewLink, err = config.PublicOrigin.Link(client, "preview")
	if err != nil {
		return dto.PasswordRecoveryEmail{}, err
	}
	var body *template.Template
	body, err = template.New(_const.MessageCategoryPasswordRecovery).Option("missingkey=error").Parse(item.Content)
	if err != nil {
		return dto.PasswordRecoveryEmail{}, fmt.Errorf("解析密码重置邮件正文: %w", err)
	}
	var settings *basev1.GetConfigResponse
	settings, err = c.configCase.GetConfig(ctx, &basev1.GetConfigRequest{Site: basev1.BaseConfigSite_BASE_CONFIG_SITE_APP})
	if err != nil {
		return dto.PasswordRecoveryEmail{}, fmt.Errorf("读取移动端主标题: %w", err)
	}
	email := dto.PasswordRecoveryEmail{Origin: config.PublicOrigin, Body: body}
	for _, setting := range settings.GetConfigs() {
		if setting.GetKey() == _const.BASE_CONFIG_KEY_MAIN_TITLE {
			// 移动端主标题进入邮件主题时必须保持单行。
			email.MainTitle = strings.Join(strings.Fields(setting.GetValue()), " ")
			break
		}
	}
	email.Title = strings.ReplaceAll(item.Title, "{{.MainTitle}}", email.MainTitle)
	if strings.TrimSpace(email.Title) == "" {
		return dto.PasswordRecoveryEmail{}, errors.New("密码重置邮件标题不能为空")
	}
	if email.MainTitle != "" && !strings.Contains(email.Title, email.MainTitle) {
		email.Title = "【" + email.MainTitle + "】" + email.Title
	}
	if _, err = renderResetEmail(email, previewLink); err != nil {
		return dto.PasswordRecoveryEmail{}, err
	}
	return email, nil
}

// InspectPasswordRecovery 在新浏览器或不同设备校验重置凭据，不消耗它。
func (c *PasswordRecoveryCase) InspectPasswordRecovery(ctx context.Context, req *basev1.PasswordRecoveryTicketRequest) (*basev1.PasswordRecoveryChallenge, error) {
	_, user, err := c.loadRecoveryTicket(ctx, req)
	if err != nil {
		return nil, err
	}
	var cfg loginpolicy.PasswordConfig
	cfg, err = loginpolicy.LoadPasswordConfig(c.Cache, user.TenantID, user.ID)
	if err != nil {
		return nil, errorsx.Internal("读取密码策略失败").WithCause(err)
	}
	var factor *models.BaseUserMFA
	factor, err = c.recoveryFactor(ctx, user)
	if err != nil {
		return nil, err
	}
	result := &basev1.PasswordRecoveryChallenge{Policy: &basev1.CurrentPasswordPolicy{
		MinLength: cfg.MinLength, MinComplexityClasses: cfg.MinComplexityClasses,
		HistoryCount: cfg.HistoryCount, MaxAgeDays: cfg.MaxAgeDays,
	}}
	if factor != nil {
		result.MfaMethod = factor.Method
	}
	return result, nil
}

// ConfirmPasswordRecovery 首次设置或重置密码，验证 MFA 后使旧链接失效并返回登录所需的用户名。
func (c *PasswordRecoveryCase) ConfirmPasswordRecovery(ctx context.Context, req *basev1.ConfirmPasswordRecoveryRequest) (res *basev1.ConfirmPasswordRecoveryResponse, err error) {
	ticket := req.GetRecovery()
	if err = c.rateLimit("confirm:ticket:"+recoveryDigest(ticket.GetRecoveryTicket()), 6, 1.0/60); err != nil {
		return nil, err
	}
	var user *models.BaseUser
	_, user, err = c.loadRecoveryTicket(ctx, ticket)
	if err != nil {
		return nil, err
	}
	userID := user.ID
	var lease locker.Lease
	lease, err = c.loginCase.loginLocker.Acquire(ctx, fmt.Sprintf("shared:auth:login:lock:%d", userID), time.Minute)
	if err != nil {
		return nil, errorsx.Conflict("账号正在更新，请稍后重试").WithCause(err)
	}
	defer func() {
		if releaseErr := lease.Release(); releaseErr != nil {
			log.Warn("释放密码重置锁失败", "userId", userID)
		}
	}()
	ctx = lease.Context()
	var payload dto.PasswordRecoveryTicket
	payload, user, err = c.loadRecoveryTicket(ctx, ticket)
	if err != nil {
		return nil, err
	}
	var cfg loginpolicy.PasswordConfig
	cfg, err = loginpolicy.LoadPasswordConfig(c.Cache, user.TenantID, user.ID)
	if err != nil {
		return nil, errorsx.Internal("读取密码策略失败").WithCause(err)
	}
	plain := req.GetPassword().GetText()
	if err = password.ValidateComplexity(plain, cfg); err != nil {
		return nil, errorsx.InvalidArgument("密码长度或复杂度不符合安全策略").WithCause(err)
	}
	if user.Password != "" && crypto.Verify(plain, user.Password) == nil {
		return nil, errorsx.InvalidArgument("新密码不能与当前密码相同")
	}
	if err = password.CheckHistoryJSON(user.PasswordHistory, plain, cfg.HistoryCount); err != nil {
		return nil, errorsx.InvalidArgument("新密码不能重复使用近期历史密码").WithCause(err)
	}
	var hash string
	hash, err = crypto.Encrypt(plain)
	if err != nil {
		return nil, errorsx.Internal("设置密码失败").WithCause(err)
	}
	var history string
	history, err = password.AppendHistoryJSON(user.PasswordHistory, user.Password, cfg.HistoryCount)
	if err != nil {
		return nil, errorsx.Internal("记录历史密码失败").WithCause(err)
	}
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		return c.commitRecovery(txCtx, user, req, hash, history)
	})
	if err != nil {
		return nil, err
	}
	if err = c.Cache.Del(recoveryTicketKey(ticket.GetRecoveryTicket())); err != nil {
		// 新密码的版本已使这条链接失效，无需恢复旧密码。
		log.Warn("清理已使用的密码重置凭据失败", "userId", user.ID)
	}
	return &basev1.ConfirmPasswordRecoveryResponse{UserName: user.UserName, TenantCode: payload.TenantCode}, nil
}

// commitRecovery 锁定用户并核对邮箱和密码状态，再消费 MFA 证明并更新密码。
func (c *PasswordRecoveryCase) commitRecovery(ctx context.Context, user *models.BaseUser, req *basev1.ConfirmPasswordRecoveryRequest, hash, history string) error {
	// 邮箱可能存放在脱敏旁表中，在同一事务内锁定用户并比较解析后的邮箱。
	current, err := c.recoveryUser(ctx, user.TenantID, user.ID, repository.Clauses(clause.Locking{Strength: "UPDATE"}))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return expiredRecovery()
	}
	if err != nil {
		return err
	}
	if current.Email != user.Email || current.Password != user.Password || !current.UpdatedAt.Equal(user.UpdatedAt) {
		return expiredRecovery()
	}
	var factor *models.BaseUserMFA
	factor, err = c.recoveryFactor(ctx, current)
	if err != nil {
		return err
	}
	if factor != nil {
		var ok bool
		ok, err = c.mfaCase.verifyFactor(ctx, factor, req.GetMfaCode(), req.GetRecoveryCode())
		if err != nil {
			return err
		}
		if !ok {
			return errorsx.InvalidArgument("多因素认证校验失败")
		}
	}
	query := c.baseUserRepo.Query(ctx).BaseUser
	var result gen.ResultInfo
	result, err = query.WithContext(ctx).Where(query.ID.Eq(user.ID), query.TenantID.Eq(user.TenantID)).
		UpdateSimple(query.Password.Value(hash), query.PasswordHistory.Value(history),
			query.PasswordChangedAt.Value(time.Now()), query.MustChangePassword.Value(_const.BASE_USER_PASSWORD_CHANGE_STATUS_NOT_REQUIRED))
	if err != nil {
		return errorsx.Internal("设置密码失败").WithCause(err)
	}
	if result.RowsAffected != 1 {
		return expiredRecovery()
	}
	if err = sessionregistry.RemoveAll(c.Cache, c.loginCase.userToken, user.ID); err != nil {
		return errorsx.Internal("撤销用户登录令牌失败").WithCause(err)
	}
	return nil
}

// loadRecoveryTicket 重新校验端标识、密码版本、租户和当前保存的邮箱。
func (c *PasswordRecoveryCase) loadRecoveryTicket(ctx context.Context, req *basev1.PasswordRecoveryTicketRequest) (dto.PasswordRecoveryTicket, *models.BaseUser, error) {
	var payload dto.PasswordRecoveryTicket
	raw, err := c.Cache.Get(recoveryTicketKey(req.GetRecoveryTicket()))
	if isLoginCacheMiss(err) {
		return payload, nil, expiredRecovery()
	}
	if err != nil {
		return payload, nil, err
	}
	if err = json.Unmarshal([]byte(raw), &payload); err != nil {
		return payload, nil, err
	}
	if payload.Client != password.RecoveryClient(req.GetClient()) {
		return payload, nil, expiredRecovery()
	}
	var tenant *models.BaseTenant
	tenant, err = c.loginCase.findTenantByCode(ctx, payload.TenantCode)
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (tenant.Status != coreconst.STATUS_STATUS_ENABLE || tenant.ID != payload.TenantID) {
		return payload, nil, expiredRecovery()
	}
	if err != nil {
		return payload, nil, err
	}
	var user *models.BaseUser
	user, err = c.recoveryUser(ctx, payload.TenantID, payload.UserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return payload, nil, expiredRecovery()
	}
	if err != nil {
		return payload, nil, err
	}
	if user.Email == "" || user.Email != payload.Email || payload.PasswordDigest != recoveryDigest(user.Password) || !user.UpdatedAt.Equal(payload.UserUpdatedAt) {
		return payload, nil, expiredRecovery()
	}
	return payload, user, nil
}

// recoveryUser 读取同一租户中仍启用的账号及其当前邮件地址。
func (c *PasswordRecoveryCase) recoveryUser(ctx context.Context, tenantID, userID int64, opts ...repository.QueryOption) (*models.BaseUser, error) {
	query := c.baseUserRepo.Query(ctx).BaseUser
	opts = append(opts, repository.Where(query.ID.Eq(userID), query.TenantID.Eq(tenantID), query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)))
	return c.baseUserRepo.Find(ctx, opts...)
}

// recoveryFactor 读取当前生效的多因素认证，不使用可兑换登录会话的挑战。
func (c *PasswordRecoveryCase) recoveryFactor(ctx context.Context, user *models.BaseUser) (*models.BaseUserMFA, error) {
	policy, err := c.mfaCase.policy(ctx)
	if err != nil || policy == mfaPolicyDisabled {
		return nil, err
	}
	var method string
	method, err = c.mfaCase.method(ctx)
	if err != nil {
		return nil, err
	}
	method, err = c.mfaCase.resolveEnabledMethod(ctx, user.ID, method)
	if err != nil {
		return nil, err
	}
	var factor *models.BaseUserMFA
	factor, err = c.mfaCase.findEnabledMFA(ctx, user.ID, method)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if policy == mfaPolicyAllRequired {
			return nil, errorsx.PermissionDenied("多因素认证未启用")
		}
		return nil, nil
	}
	return factor, err
}

// findRecoveryEmailProvider 复用系统已启用的 SMTP 邮件渠道。
func (c *PasswordRecoveryCase) findRecoveryEmailProvider(ctx context.Context) (*models.BaseMessageProvider, error) {
	query := c.providerRepo.Query(ctx).BaseMessageProvider
	opts := []repository.QueryOption{
		repository.Where(query.Provider.Eq("email"), query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
	}
	provider, err := c.providerRepo.Find(ctx, opts...)
	if err != nil {
		return nil, errorsx.Internal("邮件发送渠道不可用").WithCause(err)
	}
	return provider, nil
}

// sendEmail 通过已启用的 SMTP 渠道向账号邮箱发送 HTML 重置邮件。
func (c *PasswordRecoveryCase) sendEmail(ctx context.Context, provider *models.BaseMessageProvider, email, title, content string) error {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return errorsx.InvalidArgument("请输入正确的邮箱")
	}
	_, err = c.mailer.Send(ctx, provider, notify.Message{
		Title: title, Content: content, ContentType: notify.HTML,
		Recipients: []notify.Recipient{{Email: address.Address}},
	})
	return err
}

// rateLimit 对申请、邮件投递和重置尝试使用共享缓存中的独立限流键。
func (c *PasswordRecoveryCase) rateLimit(key string, burst int, perSecond float64) error {
	allowed, _, err := c.Cache.TakeTokenBuckets([]cache.TokenBucketRequest{{
		Key: "app:password-recovery:limit:" + key, Burst: burst, TokensPerSecond: perSecond,
	}})
	if err != nil {
		return err
	}
	if !allowed {
		return errorsx.RateLimited("请求过于频繁，请稍后再试")
	}
	return nil
}

// renderResetEmail 为未注明移动端主标题的正文补上署名，转义纯文本并仅将重置地址转为链接。
func renderResetEmail(email dto.PasswordRecoveryEmail, link string) (string, error) {
	var output bytes.Buffer
	err := email.Body.Execute(&output, map[string]string{
		"MainTitle": email.MainTitle, "ResetLink": link, "ExpiresMinutes": strconv.Itoa(int(resetTicketTTL / time.Minute)),
	})
	if err != nil {
		return "", fmt.Errorf("渲染密码重置邮件正文: %w", err)
	}
	content := output.String()
	if !strings.Contains(content, link) {
		return "", errors.New("密码重置邮件正文缺少重置链接")
	}
	// 链接域名或路径中出现主标题，不代表正文已有署名。
	if email.MainTitle != "" && !strings.Contains(strings.ReplaceAll(content, link, ""), email.MainTitle) {
		content += "\n\n—— " + email.MainTitle
	}
	href := html.EscapeString(link)
	anchor := `<a href="` + href + `">` + href + `</a>`
	return strings.NewReplacer(href, anchor, "\r\n", "<br>\n", "\n", "<br>\n").Replace(html.EscapeString(content)), nil
}

// recoveryDigest 计算缓存凭据查找键所用摘要。
func recoveryDigest(value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

// recoveryTicketKey 以摘要索引一次性凭据，避免缓存键包含邮件中的原值。
func recoveryTicketKey(ticket string) string {
	return "app:password-recovery:ticket:v2:" + recoveryDigest(ticket)
}

// expiredRecovery 不区分凭据过期、已使用、端不匹配或账号资料变更。
func expiredRecovery() error {
	return errorsx.ResourceNotFound("密码重置链接已失效")
}
