package username

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	"github.com/liujitcn/kratos-core/errorsx"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	// PlatformAdministrator 是平台管理员的登录名。
	PlatformAdministrator = "mgr"
	// TenantAdministrator 是新建租户管理员的登录名。
	TenantAdministrator = "tmgr"
)

// Validate 根据系统配置统一校验创建、导入及个人改名入口。
func Validate(name, reservedValue string) error {
	if name == "" || utf8.RuneCountInString(name) > 50 {
		return errorsx.InvalidArgument("用户账号不能为空且不超过50个字符")
	}
	for item := range strings.SplitSeq(reservedValue, ",") {
		// 配置名单允许逗号后的排版空白，不修改用户实际提交的账号。
		if strings.EqualFold(name, strings.TrimSpace(item)) {
			return errorsx.InvalidArgument("用户账号不允许使用系统保留名称")
		}
	}
	return nil
}

// ReservedList 解析系统配置中的保留用户名。
func ReservedList(value string) (string, error) {
	var err error
	switch {
	case strings.HasPrefix(strings.TrimSpace(value), "{"):
		var identity runtimeconfig.SecurityIdentityConfig
		if err = protojson.Unmarshal([]byte(value), &identity); err != nil {
			return "", errorsx.Internal("解析系统保留用户名配置失败").WithCause(err)
		}
		value = strings.Join(identity.GetReservedUsernames(), ",")
	case strings.HasPrefix(strings.TrimSpace(value), "["):
		var names []string
		if err = json.Unmarshal([]byte(value), &names); err != nil {
			return "", errorsx.Internal("解析系统保留用户名配置失败").WithCause(err)
		}
		value = strings.Join(names, ",")
	}
	if value == "" {
		return "", errorsx.Internal("系统保留用户名配置不存在或未启用")
	}
	return value, nil
}
