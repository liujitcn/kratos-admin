package dto

// AiModelChatConfig 表示聊天模型分类的个性化配置。
type AiModelChatConfig struct {
	// APIType 是模型接口协议。
	APIType string `json:"api_type"`
	// Temperature 是生成温度。
	Temperature float32 `json:"temperature"`
	// MaxTokens 是单次请求最大输出Token数。
	MaxTokens int32 `json:"max_tokens"`
	// ContextWindow 是模型上下文总容量，0 表示不设置应用侧上下文上限。
	ContextWindow int32 `json:"context_window"`
	// MaxInputTokens 是单次请求最大输入 Token 数，0 表示不设置应用侧输入上限。
	MaxInputTokens int32 `json:"max_input_tokens"`
	// ReasoningEffort 是 Responses 模型的思考强度，空值表示不显式设置。
	ReasoningEffort string `json:"reasoning_effort"`
	// ReasoningSummary 是 Responses 模型的思考摘要级别，off 表示不返回思考摘要。
	ReasoningSummary string `json:"reasoning_summary"`
	// WebSearchEnabled 是 Responses 模型是否允许使用联网搜索。
	WebSearchEnabled bool `json:"web_search_enabled"`
	// TimeoutSeconds 是模型请求超时秒数，0 表示不限制请求时长。
	TimeoutSeconds int32 `json:"timeout_seconds"`
	// MaxRetries 是请求最大重试次数。
	MaxRetries int32 `json:"max_retries"`
}
