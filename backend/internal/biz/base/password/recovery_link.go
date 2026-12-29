package password

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// RecoveryClient 是发起密码找回的移动端。
type RecoveryClient string

const (
	// RecoveryUniApp 表示 uni-app。
	RecoveryUniApp RecoveryClient = "uni-app"
	// RecoveryTaroApp 表示 Taro。
	RecoveryTaroApp RecoveryClient = "taro-app"
)

// RecoveryOrigin 是消息模板配置的站点源，网络地址使用 HTTPS，本机回环也支持 HTTP。
type RecoveryOrigin string

// Link 校验站点源并生成固定重置路由，将凭据放在不会发送给静态服务器的片段中。
func (origin RecoveryOrigin) Link(client RecoveryClient, ticket string) (string, error) {
	switch client {
	case RecoveryUniApp, RecoveryTaroApp:
	default:
		return "", fmt.Errorf("不支持的密码找回端 %q", client)
	}
	target, err := url.Parse(string(origin))
	if err != nil {
		return "", fmt.Errorf("密码重置站点地址格式错误: %w", err)
	}
	host := target.Hostname()
	if host == "" || target.User != nil || target.Opaque != "" ||
		(target.Path != "" && target.Path != "/") || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" {
		return "", errors.New("密码重置站点地址不能包含路径、查询参数、片段或用户信息")
	}
	if target.Scheme != "https" && (target.Scheme != "http" || !strings.EqualFold(host, "localhost") && !net.ParseIP(host).IsLoopback()) {
		return "", errors.New("密码重置站点仅允许本机回环地址使用 HTTP，其余地址必须使用 HTTPS")
	}
	if ticket == "" {
		return "", errors.New("密码重置凭据不能为空")
	}
	target.Path = "/" + string(client) + "/"
	params := url.Values{"recovery_ticket": {ticket}}
	target.Fragment = "/pages/login/recovery?" + params.Encode()
	return target.String(), nil
}
