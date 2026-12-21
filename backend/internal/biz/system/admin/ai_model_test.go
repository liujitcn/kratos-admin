package biz

import (
	"testing"
)

// TestChatModelContextWindow 验证上下文容量配置可以进入现有模型管理链路，且不会吞掉输出预算。
func TestChatModelContextWindow(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		raw   string
		valid bool
	}{
		{name: "small_model", raw: `{"api_type":"CHAT_COMPLETIONS","context_window":8192,"max_tokens":1024}`, valid: true},
		{name: "legacy_default", raw: `{"api_type":"RESPONSES","max_tokens":1024}`, valid: true},
		{name: "reasoning_summary", raw: `{"api_type":"RESPONSES","reasoning_effort":"low","reasoning_summary":"detailed"}`, valid: true},
		{name: "reasoning_disabled", raw: `{"api_type":"RESPONSES","reasoning_effort":"none","reasoning_summary":"off"}`, valid: true},
		{name: "web_search_enabled", raw: `{"api_type":"RESPONSES","web_search_enabled":true}`, valid: true},
		{name: "explicit_input_budget", raw: `{"api_type":"RESPONSES","context_window":8192,"max_input_tokens":4096,"max_tokens":2048}`, valid: true},
		{name: "input_output_budget_exhausts_window", raw: `{"api_type":"RESPONSES","context_window":8192,"max_input_tokens":4096,"max_tokens":4096}`, valid: true},
		{name: "reasoning_effort_invalid", raw: `{"api_type":"RESPONSES","reasoning_effort":"invalid"}`, valid: false},
		{name: "negative", raw: `{"api_type":"CHAT_COMPLETIONS","context_window":-1}`, valid: false},
		{name: "output_exhausts_window", raw: `{"api_type":"CHAT_COMPLETIONS","context_window":8192,"max_tokens":8192}`, valid: true},
		{name: "oversized", raw: `{"api_type":"CHAT_COMPLETIONS","context_window":20000000}`, valid: true},
		{name: "unlimited_timeout", raw: `{"api_type":"CHAT_COMPLETIONS","timeout_seconds":0}`, valid: true},
		{name: "timeout_above_600", raw: `{"api_type":"CHAT_COMPLETIONS","timeout_seconds":3600}`, valid: false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			_, err := parseAiModelChatConfig(scenario.raw)
			if (err == nil) != scenario.valid {
				t.Fatalf("配置接受状态不符合预期: valid=%v err=%v", scenario.valid, err)
			}
		})
	}
}
