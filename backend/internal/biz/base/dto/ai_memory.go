package dto

// MemoryCandidate 表示模型从一轮已完成对话中提取的候选记忆。
type MemoryCandidate struct {
	// ScopeType 是模型建议的记忆作用域类型。
	ScopeType string `json:"scope_type"`
	// ScopeID 是模型建议的记忆作用域编号。
	ScopeID string `json:"scope_id"`
	// MemoryType 是记忆内容类型。
	MemoryType string `json:"memory_type"`
	// MemoryKey 是稳定的语义键。
	MemoryKey string `json:"memory_key"`
	// Content 是结构化记忆内容 JSON。
	Content string `json:"content_json"`
	// DisplayContent 是面向用户展示的记忆文本。
	DisplayContent string `json:"display_content"`
	// Confidence 是模型提取置信度。
	Confidence float64 `json:"confidence"`
	// Importance 是记忆召回重要程度。
	Importance int32 `json:"importance"`
	// ExpiresInDays 是记忆有效天数，0 表示不过期。
	ExpiresInDays int32 `json:"expires_in_days"`
}
