package biz

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/liujitcn/go-utils/crypto"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/password"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/notification"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/authn/engine/jwt"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache"
	"github.com/liujitcn/kratos-kit/locker"
)

// TestPasswordRecoveryEmailTemplateValidation 验证模板校验、移动端主标题的自定义位置及停用时的邮件内容。
func TestPasswordRecoveryEmailTemplateValidation(t *testing.T) {
	const httpsConfig = `{"h5_public_origin":"https://app.example.test"}`
	const subject = "重置密码"
	const link = "https://app.example.test/reset"
	const anchor = `<a href="` + link + `">` + link + `</a>`
	for _, tc := range []struct {
		name, config, title, content string
		mainTitle                    string
		status                       int32
		wantTitle, wantContent       string
	}{
		{name: "缺少对应渠道模板"},
		{name: "站点未配置", config: `{"h5_public_origin":""}`, title: subject, content: "{{.ResetLink}}"},
		{name: "拒绝非回环 HTTP", config: `{"h5_public_origin":"http://192.168.1.20:7001"}`, title: subject, content: "{{.ResetLink}}"},
		{name: "正文缺少链接参数", config: httpsConfig, title: subject, content: "{{.ExpiresMinutes}}"},
		{name: "渲染后标题为空", config: httpsConfig, title: "{{.MainTitle}}", content: "{{.ResetLink}}"},
		{name: "自定义主标题位置", config: httpsConfig, title: "重置 {{.MainTitle}} 密码", content: "{{.MainTitle}} {{.ResetLink}}",
			mainTitle: "我的应用", status: coreconst.STATUS_STATUS_ENABLE, wantTitle: "重置 我的应用 密码", wantContent: "我的应用 " + anchor},
		{name: "主标题只出现在链接中", config: httpsConfig, title: subject, content: "{{.ResetLink}}",
			mainTitle: "app", status: coreconst.STATUS_STATUS_ENABLE, wantTitle: "【app】" + subject, wantContent: anchor + "<br>\n<br>\n—— app"},
		{name: "未配置主标题", config: httpsConfig, title: subject, content: "{{.ResetLink}}", wantTitle: subject, wantContent: anchor},
		{name: "停用主标题", config: httpsConfig, title: subject, content: "{{.ResetLink}}",
			mainTitle: "已停用", status: coreconst.STATUS_STATUS_DISABLE, wantTitle: subject, wantContent: anchor},
		{name: "主标题为空白", config: httpsConfig, title: subject, content: "{{.ResetLink}}",
			mainTitle: " \t ", status: coreconst.STATUS_STATUS_ENABLE, wantTitle: subject, wantContent: anchor},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, store := datatest.NewScopedData(t, &models.BaseMessageCategory{}, &models.BaseMessageTemplate{}, &models.BaseConfig{}, &models.BaseLanguage{})
			ctx := t.Context()
			sharedCache, cleanup, err := cache.NewCache(nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)
			category := &models.BaseMessageCategory{ID: 7, Code: _const.MessageCategoryPasswordRecovery, Status: coreconst.STATUS_STATUS_ENABLE, ProviderID: "[25]"}
			if err = client.WithContext(ctx).Create(category).Error; err != nil {
				t.Fatal(err)
			}
			if tc.config != "" {
				item := &models.BaseMessageTemplate{CategoryID: category.ID, ProviderID: 25, Title: tc.title,
					Content: tc.content, ContentFormat: int32(basev1.MessageContentFormat_MESSAGE_CONTENT_FORMAT_PLAIN_TEXT), Config: tc.config}
				if err = client.WithContext(ctx).Create(item).Error; err != nil {
					t.Fatal(err)
				}
			}
			if tc.mainTitle != "" {
				setting := &models.BaseConfig{Site: _const.BASE_CONFIG_SITE_APP, Key: "mainTitle", Value: tc.mainTitle, Status: tc.status}
				if err = client.WithContext(ctx).Create(setting).Error; err != nil {
					t.Fatal(err)
				}
			}
			recovery := &PasswordRecoveryCase{
				categoryRepo: data.NewBaseMessageCategoryRepository(store), templateRepo: data.NewBaseMessageTemplateRepository(store),
				configCase: NewConfigCase(&biz.BaseCase{Cache: sharedCache}, data.NewBaseConfigRepository(store), nil, nil, data.NewBaseLanguageRepository(store), nil, nil),
			}
			var email dto.PasswordRecoveryEmail
			email, err = recovery.loadResetEmailTemplate(ctx, 25, password.RecoveryTaroApp)
			if tc.wantTitle == "" {
				if err == nil {
					t.Fatal("不完整或不安全的密码重置模板不应通过校验")
				}
				return
			}
			if err != nil || email.Title != tc.wantTitle {
				t.Fatalf("邮件标题为 %q，预期 %q，错误 %v", email.Title, tc.wantTitle, err)
			}
			var content string
			content, err = renderResetEmail(email, link)
			if err != nil || content != tc.wantContent {
				t.Fatalf("邮件正文为 %q，预期 %q，错误 %v", content, tc.wantContent, err)
			}
		})
	}
}

// TestPasswordRecoveryTicketScope 验证账号无需预先验证邮箱，可通过邮件首次设置或重置密码。
func TestPasswordRecoveryTicketScope(t *testing.T) {
	for _, tc := range []struct {
		name        string
		hasPassword bool
		changeEmail bool
	}{
		{name: "首次设置密码"},
		{name: "重置已有密码", hasPassword: true},
		{name: "邮箱更新使旧链接失效", changeEmail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testPasswordRecoveryTicketScope(t, tc.hasPassword, tc.changeEmail)
		})
	}
}

// testPasswordRecoveryTicketScope 通过本地 SMTP 验证移动端主标题、邮件内容、凭据约束与设密结果。
func testPasswordRecoveryTicketScope(t *testing.T, hasPassword, changeEmail bool) {
	t.Helper()
	client, store := datatest.NewScopedData(t, &models.BaseUser{}, &models.BaseRole{}, &models.BaseTenant{}, &models.BaseConfig{}, &models.BaseLanguage{},
		&models.BaseMessageProvider{}, &models.BaseMessageCategory{}, &models.BaseMessageTemplate{})
	ctx := t.Context()
	const email = "u@example.test"
	const subject = "密码重置模板测试"
	const mainTitle = "移动端 <示例> & 服务"
	port, delivery := startRecoverySMTPFixture(t)
	var currentHash string
	var err error
	if hasPassword {
		currentHash, err = crypto.Encrypt("Old-test-password-1")
		if err != nil {
			t.Fatal(err)
		}
	}
	user := &models.BaseUser{ID: 2, TenantID: 1, RoleID: 3, DeptID: 1, UserName: "generated", UserCode: "current", Status: coreconst.STATUS_STATUS_ENABLE, Password: currentHash, PasswordHistory: "[]"}
	user.Email = email
	for _, row := range []any{
		&models.BaseMessageProvider{ID: 1, Provider: "sms", Status: coreconst.STATUS_STATUS_ENABLE},
		&models.BaseMessageProvider{ID: 25, Provider: "email", Status: coreconst.STATUS_STATUS_ENABLE,
			Config: fmt.Sprintf("{\"host\":\"127.0.0.1\",\"port\":%d,\"tls_mode\":\"NONE\",\"from\":\"test@example.test\"}", port)},
		&models.BaseMessageCategory{ID: 7, Code: _const.MessageCategoryPasswordRecovery, Status: coreconst.STATUS_STATUS_ENABLE, ProviderID: "[25]"},
		&models.BaseMessageTemplate{CategoryID: 7, ProviderID: 25, Title: subject,
			Content: "链接 {{.ExpiresMinutes}} 分钟内有效。\n{{.ResetLink}}\n<保留纯文本>", ContentFormat: int32(basev1.MessageContentFormat_MESSAGE_CONTENT_FORMAT_PLAIN_TEXT),
			Config: `{"h5_public_origin":"http://localhost:7001"}`},
		&models.BaseConfig{ID: 2, Site: int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_APP), Key: _const.BASE_CONFIG_KEY_SECURITY_MFA_POLICY, Value: mfaPolicyDisabled, Status: coreconst.STATUS_STATUS_ENABLE},
		&models.BaseConfig{ID: 3, Site: _const.BASE_CONFIG_SITE_ADMIN, Key: "sysName", Value: "管理端系统名称", Status: coreconst.STATUS_STATUS_ENABLE},
		&models.BaseConfig{ID: 4, Site: _const.BASE_CONFIG_SITE_APP, Key: "mainTitle", Value: "移动端\r\n<示例> & 服务", Status: coreconst.STATUS_STATUS_ENABLE},
		user,
		&models.BaseUser{ID: 3, TenantID: 1, RoleID: 3, UserName: "without-email", UserCode: "bound-code", Password: currentHash, Status: coreconst.STATUS_STATUS_ENABLE, PasswordHistory: "[]"},
		&models.BaseRole{ID: 3, TenantID: 1, Code: coreconst.BASE_ROLE_CODE_USER},
		&models.BaseTenant{ID: 1, Code: "0000", Status: coreconst.STATUS_STATUS_ENABLE},
	} {
		if err = client.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var sharedCache cache.Cache
	var cleanup func()
	sharedCache, cleanup, err = cache.NewCache(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	var signer engine.Authenticator
	signer, err = jwt.NewAuthenticator(jwt.WithKey([]byte("password-recovery-test-only")))
	if err != nil {
		t.Fatal(err)
	}
	var resetLocker locker.Locker
	resetLocker, err = locker.NewLocker(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := resetLocker.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	tokens := authdata.NewUserToken(sharedCache, signer, "recovery-access:", "recovery-refresh:", time.Hour, 24*time.Hour)
	if _, _, err = tokens.GenerateTokenForSession(&authdata.UserTokenPayload{UserId: user.ID, TenantId: 1, TenantCode: "0000"}, "old-recovery-session"); err != nil {
		t.Fatal(err)
	}
	base := &biz.BaseCase{Cache: sharedCache}
	users := data.NewBaseUserRepository(store)
	configCase := NewConfigCase(base, data.NewBaseConfigRepository(store), nil, nil, data.NewBaseLanguageRepository(store), nil, nil)
	recovery := NewPasswordRecoveryCase(base, users,
		data.NewBaseMessageCategoryRepository(store), data.NewBaseMessageProviderRepository(store), data.NewBaseMessageTemplateRepository(store), notification.NewProviderManager(base),
		configCase,
		&LoginCase{BaseCase: base, baseTenantRepo: data.NewBaseTenantRepository(store), baseUserCase: NewBaseUserCase(base, users), loginLocker: resetLocker, userToken: tokens},
		&MfaCase{BaseCase: base, configCase: configCase},
		data.NewTransaction(store))
	var provider *models.BaseMessageProvider
	provider, err = recovery.findRecoveryEmailProvider(ctx)
	if err != nil || provider.ID != 25 {
		t.Fatalf("应复用已启用的 SMTP 渠道: %v", err)
	}
	var emailTemplate dto.PasswordRecoveryEmail
	emailTemplate, err = recovery.loadResetEmailTemplate(ctx, provider.ID, password.RecoveryTaroApp)
	if err != nil {
		t.Fatal(err)
	}
	var taroLink string
	taroLink, err = emailTemplate.Origin.Link(password.RecoveryTaroApp, "test")
	if err != nil || taroLink != "http://localhost:7001/taro-app/#/pages/login/recovery?recovery_ticket=test" {
		t.Fatalf("Taro 应在共享站点生成 Taro 重置路由: %v", err)
	}
	emailTemplate, err = recovery.loadResetEmailTemplate(ctx, provider.ID, password.RecoveryUniApp)
	if err != nil {
		t.Fatal(err)
	}
	if err = recovery.deliverResetEmail(ctx, &basev1.RequestPasswordRecoveryRequest{
		Client: "uni-app", TenantCode: "0000", Identifier: "without-email",
		IdentifierType: basev1.PasswordRecoveryIdentifier_PASSWORD_RECOVERY_IDENTIFIER_USERNAME,
	}, provider, emailTemplate); err != nil {
		t.Fatal(err)
	}
	select {
	case <-delivery:
		t.Fatal("未保存邮箱的账号不应收到重置邮件")
	default:
	}
	const captchaID = "password-recovery-captcha"
	const captchaToken = "password-recovery-captcha-token"
	if err = sharedCache.Set(loginCaptchaTypeKey(captchaID), "digit", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err = sharedCache.Set(loginCaptchaTokenKey(captchaID, captchaToken), captchaID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err = recovery.RequestPasswordRecovery(ctx, &basev1.RequestPasswordRecoveryRequest{
		Client: "uni-app", TenantCode: "0000", Identifier: "generated",
		IdentifierType: basev1.PasswordRecoveryIdentifier_PASSWORD_RECOVERY_IDENTIFIER_USERNAME,
		CaptchaId:      captchaID, CaptchaCode: captchaToken,
	}); err != nil {
		t.Fatal(err)
	}
	var body []byte
	select {
	case body = <-delivery:
	case <-time.After(time.Second):
		t.Fatal("未收到本地 SMTP 测试邮件")
	}
	var message *mail.Message
	message, err = mail.ReadMessage(bytes.NewReader(body))
	if err != nil || !strings.Contains(message.Header.Get("To"), email) {
		t.Fatalf("发送到非预期邮箱: %v", err)
	}
	var decodedSubject string
	decodedSubject, err = new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || decodedSubject != "【"+mainTitle+"】"+subject {
		t.Fatalf("邮件标题未使用移动端主标题和模板标题 %q，错误 %v", decodedSubject, err)
	}
	var contentType string
	contentType, _, err = mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || contentType != "text/html" {
		t.Fatalf("密码重置邮件应以 HTML 发送，实际类型 %q: %v", contentType, err)
	}
	var decoded []byte
	decoded, err = io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(decoded), "20 分钟内有效") {
		t.Fatal("邮件未渲染有效期")
	}
	if !strings.Contains(string(decoded), "<br>\n<br>\n—— "+html.EscapeString(mainTitle)) {
		t.Fatal("正文缺少已转义的移动端主标题署名")
	}
	if !strings.Contains(string(decoded), "<br>\n&lt;保留纯文本&gt;") {
		t.Fatal("邮件未保留换行或转义模板中的标记")
	}
	_, anchor, ok := strings.Cut(string(decoded), `<a href="`)
	if !ok {
		t.Fatal("邮件中缺少可点击的重置链接")
	}
	href, _, ok := strings.Cut(anchor, `">`)
	if !ok {
		t.Fatal("重置链接缺少完整的 href 属性")
	}
	var link *url.URL
	link, err = url.Parse(html.UnescapeString(href))
	if err != nil || link.Host != "localhost:7001" || link.Path != "/uni-app/" {
		t.Fatalf("邮件链接没有送往申请端: %v", err)
	}
	_, fragmentQuery, _ := strings.Cut(link.Fragment, "?")
	var params url.Values
	params, err = url.ParseQuery(fragmentQuery)
	if err != nil || params.Get("recovery_ticket") == "" {
		t.Fatalf("邮件链接没有携带重置凭据: %v", err)
	}
	token := params.Get("recovery_ticket")
	for _, terminal := range []string{"taro-app", "uni-app", "uni-app"} {
		var matched *models.BaseUser
		_, matched, err = recovery.loadRecoveryTicket(ctx, &basev1.PasswordRecoveryTicketRequest{Client: terminal, RecoveryTicket: token})
		if terminal == "taro-app" {
			if errors.Code(err) != 404 {
				t.Fatalf("另一端必须拒绝: %v", err)
			}
			continue
		}
		if err != nil || matched.UserName != "generated" {
			t.Fatalf("发起端无法加载凭据或未返回当前用户名: %v", err)
		}
	}
	request := &basev1.PasswordRecoveryTicketRequest{Client: "uni-app", RecoveryTicket: token}
	var disabled *basev1.PasswordRecoveryChallenge
	disabled, err = recovery.InspectPasswordRecovery(ctx, request)
	if err != nil || disabled.GetMfaMethod() != "" {
		t.Fatalf("未取得有效的设密要求: %v", err)
	}
	if changeEmail {
		query := users.Query(ctx).BaseUser
		if _, err = query.WithContext(ctx).Where(query.ID.Eq(user.ID)).UpdateSimple(query.Email.Value("new@example.test")); err != nil {
			t.Fatal(err)
		}
		_, err = recovery.InspectPasswordRecovery(ctx, request)
		if errors.Code(err) != 404 {
			t.Fatalf("修改邮箱后旧链接必须失效: %v", err)
		}
		return
	}
	const newPassword = "New-test-password-2"
	var result *basev1.ConfirmPasswordRecoveryResponse
	result, err = recovery.ConfirmPasswordRecovery(ctx, &basev1.ConfirmPasswordRecoveryRequest{
		Recovery: request, Password: &commonv1.SecretCrypto{Text: newPassword},
	})
	if err != nil || result.GetUserName() != "generated" || result.GetTenantCode() != "0000" {
		t.Fatalf("密码重置失败或未返回登录所需的用户名和租户: %v", err)
	}
	var updated *models.BaseUser
	updated, err = users.FindByID(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = crypto.Verify(newPassword, updated.Password); err != nil {
		t.Fatal("重置后没有使用新密码")
	}
	var sessions []authdata.TokenSession
	sessions, err = tokens.GetTokenSessions(user.ID)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("密码重置未撤销旧会话: %v", err)
	}
	_, _, err = recovery.loadRecoveryTicket(ctx, request)
	if errors.Code(err) != 404 {
		t.Fatalf("重置成功后旧链接必须拒绝: %v", err)
	}
}

// startRecoverySMTPFixture 在本地接受一封标准 SMTP 测试邮件，不访问外部邮箱。
func startRecoverySMTPFixture(t *testing.T) (int, <-chan []byte) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	delivery := make(chan []byte, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		smtp := textproto.NewConn(conn)
		defer smtp.Close()
		if err := smtp.PrintfLine("220 local.test ESMTP"); err != nil {
			return
		}
		for {
			line, err := smtp.ReadLine()
			if err != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "HELO "), strings.HasPrefix(line, "EHLO "), strings.HasPrefix(line, "MAIL "), strings.HasPrefix(line, "RCPT "):
				err = smtp.PrintfLine("250 OK")
			case line == "DATA":
				if err = smtp.PrintfLine("354 Send data"); err != nil {
					return
				}
				var body []byte
				body, err = smtp.ReadDotBytes()
				if err == nil {
					delivery <- body
					err = smtp.PrintfLine("250 Accepted")
				}
			case line == "QUIT":
				if err = smtp.PrintfLine("221 Bye"); err != nil {
					return
				}
				return
			default:
				err = smtp.PrintfLine("500 Unsupported")
			}
			if err != nil {
				return
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, delivery
}
