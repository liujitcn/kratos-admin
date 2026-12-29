package password

import (
	"net/url"
	"strings"
	"testing"
)

// TestRecoveryLinkRoutesToRequestingClient 验证邮件链接在对应 H5 端打开，且凭据仅在片段中。
func TestRecoveryLinkRoutesToRequestingClient(t *testing.T) {
	const origin RecoveryOrigin = "https://app.example.test:8443/"
	for _, client := range []RecoveryClient{RecoveryUniApp, RecoveryTaroApp} {
		t.Run(string(client), func(t *testing.T) {
			link, err := origin.Link(client, "test+/=")
			if err != nil {
				t.Fatal(err)
			}
			var parsed *url.URL
			parsed, err = url.Parse(link)
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Scheme != "https" || parsed.Host != "app.example.test:8443" ||
				parsed.Path != "/"+string(client)+"/" || parsed.RawQuery != "" {
				t.Fatalf("错误的重置入口 %s", parsed.Redacted())
			}
			route, fragmentQuery, _ := strings.Cut(parsed.Fragment, "?")
			if route != "/pages/login/recovery" {
				t.Fatalf("错误的重置路由 %s", route)
			}
			var values url.Values
			values, err = url.ParseQuery(fragmentQuery)
			if err != nil || values.Get("recovery_ticket") != "test+/=" {
				t.Fatal("未能保留重置凭据")
			}
		})
	}
}

// TestRecoveryLinkAllowsLoopbackHTTP 验证本机 HTTP 站点可以生成两端固定路由。
func TestRecoveryLinkAllowsLoopbackHTTP(t *testing.T) {
	for _, origin := range []RecoveryOrigin{"http://localhost:7001", "http://127.0.0.1:7001", "http://[::1]:7001"} {
		for _, client := range []RecoveryClient{RecoveryUniApp, RecoveryTaroApp} {
			link, err := origin.Link(client, "test")
			expected := string(origin) + "/" + string(client) + "/#/pages/login/recovery?recovery_ticket=test"
			if err != nil || link != expected {
				t.Errorf("站点 %s 生成 %s 链接失败，预期 %s，实际 %s，错误 %v", origin, client, expected, link, err)
			}
		}
	}
}

// TestRecoveryLinkRejectsUnknownClientAndInvalidEntry 验证重置链接不能使用未知端或非站点源地址。
func TestRecoveryLinkRejectsUnknownClientAndInvalidEntry(t *testing.T) {
	for _, origin := range []RecoveryOrigin{
		"", "/reset", "http://app.example.test", "http://192.168.1.20:7001", "http://0.0.0.0:7001",
		"http://localhost:7001/taro-app/", "https://user@app.example.test", "https://app.example.test/#invalid",
		"https://app.example.test/other", "https://app.example.test/?token=extra",
	} {
		if _, err := origin.Link(RecoveryUniApp, "test"); err == nil {
			t.Errorf("错误地接受了入口 %q", origin)
		}
	}
	if _, err := RecoveryOrigin("https://app.example.test").Link("browser", "test"); err == nil {
		t.Error("错误地接受了未知端")
	}
}
