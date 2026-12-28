package ai

import (
	"encoding/json"
	"fmt"
	"strings"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
)

// InputContentPayload 表示 AI 助手用户输入内容 JSON 结构。
type InputContentPayload struct {
	// Kind 输入内容类型。
	Kind string `json:"kind"`
	// Content 用户可见正文，快捷提问首行为标题。
	Content string `json:"content"`
	// ShortcutPrompt 发送时的快捷提示词，供详情、重试和模型上下文使用。
	ShortcutPrompt *string `json:"shortcut_prompt,omitempty"`
	// ProviderID 本轮选择的供应商编号。
	ProviderID int64 `json:"provider_id,omitempty"`
	// ProviderName 本轮选择的供应商名称。
	ProviderName string `json:"provider_name,omitempty"`
	// ModelName 本轮选择的模型名称。
	ModelName string `json:"model_name,omitempty"`
	// KnowledgeBaseIDs 本轮选择的知识库编号，检索注入上下文使用。
	KnowledgeBaseIDs []int64 `json:"knowledge_base_ids,omitempty"`
	// ShortcutAction 保存本轮校验通过的快捷入口动作，供重试使用。
	ShortcutAction *basev1.AiAction `json:"shortcut_action,omitempty"`
	// ShortcutResult 保存继续执行时从来源消息读取的结果。
	ShortcutResult string `json:"shortcut_result,omitempty"`
	// FixedFlow 表示本轮是没有用户自由输入的固定流程。
	FixedFlow bool `json:"fixed_flow,omitempty"`
	// BranchOrigin 随复制的锚点保存，独立于可以重新生成的输出。
	BranchOrigin *dto.AiBranchOriginBlock `json:"branch_origin,omitempty"`
}

// ModelContent 用快照中的提示词替换快捷标题，保留用户补充的多行文本。
func (input InputContentPayload) ModelContent() string {
	if input.ShortcutPrompt == nil {
		return input.Content
	}
	_, extra, ok := strings.Cut(input.Content, "\n")
	if !ok {
		return *input.ShortcutPrompt
	}
	return *input.ShortcutPrompt + "\n" + extra
}

// OutputContentPayload 表示 AI 助手输出内容 JSON 结构。
type OutputContentPayload struct {
	// Approval 保存刷新后仍需展示的人工确认信息。
	Approval *Approval `json:"approval,omitempty"`
	// Kind 输出内容类型。
	Kind string `json:"kind"`
	// Content 输出正文。
	Content string `json:"content"`
	// ReplySource 回复来源。
	ReplySource string `json:"reply_source"`
	// Model 使用的模型名称。
	Model string `json:"model"`
	// Fallback 表示是否使用降级回复。
	Fallback bool `json:"fallback"`
	// FallbackReason 记录降级原因。
	FallbackReason string `json:"fallback_reason"`
	// Flow 固定流程标识。
	Flow string `json:"flow"`
	// Step 固定流程步骤。
	Step string `json:"step"`
	// BlocksJSON 结构化内容 JSON。
	BlocksJSON string `json:"blocks_json"`
	// FlowResult 保存确认节点之前的结果，空指针表示没有可恢复的状态。
	FlowResult *string `json:"flow_result,omitempty"`
}

// BuildUserContent 生成用户消息落库正文。
func BuildUserContent(content string, attachments []*basev1.AiAttachment, attachmentFallback string) string {
	// 有用户文本时保留文本作为主问题，附件内容通过附件字段独立保存。
	if content != "" {
		return content
	}
	// 文本和附件都为空时交给上层参数校验处理。
	if len(attachments) == 0 {
		return ""
	}
	return attachmentFallback
}

// MarshalInputContentPayload 序列化 AI 助手输入内容。
func MarshalInputContentPayload(payload InputContentPayload) string {
	if payload.Kind == "" {
		payload.Kind = KindText
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return `{"kind":"text","content":""}`
	}
	return string(raw)
}

// ParseInputContent 解析 AI 助手输入内容。
func ParseInputContent(raw string) InputContentPayload {
	payload := InputContentPayload{Kind: KindText}
	if raw == "" {
		return payload
	}
	err := json.Unmarshal([]byte(raw), &payload)
	if err != nil {
		payload.Content = raw
		return payload
	}
	if payload.Kind == "" {
		payload.Kind = KindText
	}
	return payload
}

// MarshalInputContent 序列化用户输入内容。
func MarshalInputContent(content string, attachments []*basev1.AiAttachment, attachmentFallback string) string {
	return MarshalInputContentPayload(InputContentPayload{
		Kind:    KindText,
		Content: BuildUserContent(content, attachments, attachmentFallback),
	})
}

// MarshalOutputContentPayload 序列化 AI 助手输出内容。
func MarshalOutputContentPayload(payload OutputContentPayload) string {
	if payload.Kind == "" {
		payload.Kind = KindText
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return `{"kind":"text","content":""}`
	}
	return string(raw)
}

// ParseOutputContent 解析 AI 助手输出内容。
func ParseOutputContent(raw string) OutputContentPayload {
	payload := OutputContentPayload{Kind: KindText}
	if raw == "" {
		return payload
	}
	err := json.Unmarshal([]byte(raw), &payload)
	if err != nil {
		payload.Content = raw
		return payload
	}
	if payload.Kind == "" {
		payload.Kind = KindText
	}
	return payload
}

// BuildFallbackReply 生成模型不可用时按当前请求语言返回的降级回复。
func BuildFallbackReply(content string, attachments []*basev1.AiAttachment, localize func(string, map[string]any, string) string) string {
	// 附件场景不回显文件名，避免降级文案过长或暴露不必要的文件路径。
	if len(attachments) > 0 {
		fallback := fmt.Sprintf("Your question and %d attachment(s) were received, but the AI assistant is temporarily unavailable. Please try again later.", len(attachments))
		if localize == nil {
			return fallback
		}
		return localize("system.ai.chat.error.fallback_reply.attachments", map[string]any{"Count": len(attachments)}, fallback)
	}
	preview := NormalizePreview(content)
	fallback := fmt.Sprintf("Your question was received: %s. The AI assistant is temporarily unavailable and cannot generate a complete reply. Please try again later.", preview)
	if localize == nil {
		return fallback
	}
	return localize("system.ai.chat.error.fallback_reply.content", map[string]any{"Content": preview}, fallback)
}

// BuildDynamicSummary 根据本轮用户文本或附件数量生成会话摘要。
func BuildDynamicSummary(content string, attachments []*basev1.AiAttachment, defaultSummary, attachmentSummary string) string {
	preview := NormalizePreview(content)
	// 只有附件没有文本时，用附件数量表达本轮会话主题。
	if preview == "" && len(attachments) > 0 {
		return attachmentSummary
	}
	// 兜底默认摘要，避免会话列表出现空白标题区域。
	if preview == "" {
		return defaultSummary
	}
	return preview
}

// NormalizePreview 将用户输入整理为适合会话列表展示的短文本。
func NormalizePreview(content string) string {
	trimmed := strings.ReplaceAll(content, "\n", " ")
	// 空输入没有可展示摘要，交给调用方决定默认值。
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	// 按 rune 截断，避免中文内容被字节截断成乱码。
	if len(runes) <= previewSize {
		return trimmed
	}
	return string(runes[:previewSize]) + "..."
}

// MarshalReplyContent 序列化助手回复正文和元信息。
func MarshalReplyContent(response *Response) string {
	// nil 回复通常表示上游未生成内容，仍写入可解析的空输出对象。
	if response == nil {
		return MarshalEmptyOutputContent()
	}
	payload := OutputContentPayload{
		Approval:       response.Approval,
		Kind:           KindText,
		Content:        response.Content,
		ReplySource:    response.Source,
		Model:          response.Model,
		Fallback:       response.Fallback,
		FallbackReason: response.FallbackReason,
		Flow:           response.Flow,
		Step:           response.Step,
		BlocksJSON:     response.BlocksJSON,
		FlowResult:     response.FlowResult,
	}
	raw, err := json.Marshal(payload)
	// 极端情况下只保留正文重试序列化，避免把非 JSON 文本写入 JSON 列。
	if err != nil {
		return MarshalOutputContentPayload(OutputContentPayload{Kind: KindText, Content: response.Content})
	}
	return string(raw)
}

// MarshalEmptyOutputContent 序列化空助手输出内容。
func MarshalEmptyOutputContent() string {
	return MarshalOutputContentPayload(OutputContentPayload{Kind: KindText})
}

// MarshalTools 序列化 AI 助手工具使用记录。
func MarshalTools(tools []ToolUsage) string {
	if len(tools) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(tools)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// ParseTools 解析 AI 助手工具使用记录。
func ParseTools(raw string) []ToolUsage {
	if raw == "" {
		return []ToolUsage{}
	}
	var tools []ToolUsage
	err := json.Unmarshal([]byte(raw), &tools)
	if err != nil {
		return []ToolUsage{}
	}
	result := make([]ToolUsage, 0, len(tools))
	for _, item := range tools {
		if item.Name == "" {
			continue
		}
		result = append(result, item)
	}
	return result
}

// MarshalTokenUsage 序列化 AI 助手 token 统计。
func MarshalTokenUsage(token TokenUsage) string {
	raw, err := json.Marshal(token)
	if err != nil {
		return `{"input":0,"output":0,"cache":0,"total":0}`
	}
	return string(raw)
}

// ParseTokenUsage 解析 AI 助手 token 统计。
func ParseTokenUsage(raw string) TokenUsage {
	if raw == "" {
		return TokenUsage{}
	}
	token := TokenUsage{}
	err := json.Unmarshal([]byte(raw), &token)
	if err != nil {
		return TokenUsage{}
	}
	return token
}
