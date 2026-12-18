package model

import "testing"

// TestResponsesReasoningOptionsDefaultOff 验证未配置时不向 Responses 请求注入思考选项。
func TestResponsesReasoningOptionsDefaultOff(t *testing.T) {
	if options := ResponsesReasoningOptions(ReasoningConfig{}); len(options) != 0 {
		t.Fatalf("未配置思考时不应注入请求选项: %d", len(options))
	}
	if options := ResponsesReasoningOptions(ReasoningConfig{Effort: "none", Summary: "off"}); len(options) != 0 {
		t.Fatalf("关闭思考摘要时不应注入请求选项: %d", len(options))
	}
	if options := ResponsesReasoningOptions(ReasoningConfig{Effort: "low", Summary: "detailed"}); len(options) != 1 {
		t.Fatalf("显式开启思考摘要时应注入一个请求选项: %d", len(options))
	}
}
