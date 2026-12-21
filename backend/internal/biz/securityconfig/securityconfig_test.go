package securityconfig

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestLiveAIHTTPClientAppliesRevocation 验证已创建的客户端在后续请求中使用更新后的出站策略。
func TestLiveAIHTTPClientAppliesRevocation(t *testing.T) {
	previous := Current()
	t.Cleanup(func() { Set(previous) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	Set(Config{AIAllowedCIDRs: []string{"127.0.0.1/32"}})
	client := NewLiveAIHTTPClient(time.Second)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("允许访问时状态 = %d，预期 204", response.StatusCode)
	}

	Set(Default())
	response, err = client.Do(request)
	if err == nil {
		_ = response.Body.Close()
		t.Fatal("撤销白名单后，已有客户端仍能访问私网")
	}
}

// TestAIHTTPClientZeroTimeoutUsesDefault 验证0超时使用安全默认时限。
func TestAIHTTPClientZeroTimeoutUsesDefault(t *testing.T) {
	client := NewLiveAIHTTPClient(0)
	if client.Timeout != defaultAIHTTPTimeout {
		t.Fatalf("AI客户端超时时间 = %s，预期 %s", client.Timeout, defaultAIHTTPTimeout)
	}

	client, err := Current().AIHTTPClient(0)
	if err != nil {
		t.Fatal(err)
	}
	if client.Timeout != defaultAIHTTPTimeout {
		t.Fatalf("安全策略客户端超时时间 = %s，预期 %s", client.Timeout, defaultAIHTTPTimeout)
	}
}

// TestSecurityConfiguredClientAllowsExplicitPrivateCIDR 验证显式授权的私网 CIDR 可访问。
func TestSecurityConfiguredClientAllowsExplicitPrivateCIDR(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	previous := Current()
	configured := previous
	configured.AIAllowedCIDRs = []string{"127.0.0.1/32"}
	Set(configured)
	t.Cleanup(func() { Set(previous) })

	client, err := Current().AIHTTPClient(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
}
