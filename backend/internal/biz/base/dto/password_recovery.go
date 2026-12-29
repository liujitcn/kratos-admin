package dto

import (
	"text/template"
	"time"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/password"
)

// PasswordRecoveryEmail 保存发起端站点源、移动端主标题和已校验的邮件模板。
type PasswordRecoveryEmail struct {
	// MainTitle 取自申请时移动端登录页的主标题。
	MainTitle string
	Origin    password.RecoveryOrigin
	Title     string
	Body      *template.Template
}

// PasswordRecoveryTemplateConfig 定义邮件模板中两端共用的 H5 站点参数。
type PasswordRecoveryTemplateConfig struct {
	PublicOrigin password.RecoveryOrigin `json:"h5_public_origin"`
}

// PasswordRecoveryTicket 绑定一次找回的账号、端、邮箱和密码版本。
type PasswordRecoveryTicket struct {
	Client         password.RecoveryClient
	TenantID       int64
	TenantCode     string
	UserID         int64
	Email          string
	PasswordDigest string
	UserUpdatedAt  time.Time
}
