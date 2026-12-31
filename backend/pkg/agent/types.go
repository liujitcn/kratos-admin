package agent

import (
	"context"
	"time"

	"github.com/cloudwego/eino/compose"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/tool"
)

// CheckPointStore 保存 Eino 运行快照。
type CheckPointStore = compose.CheckPointStore

// ApprovalInfo 表示待确认工具与实际执行参数。
type ApprovalInfo = tool.ApprovalInfo

// ApprovalCall 表示待恢复的工具中断点。
type ApprovalCall = tool.ApprovalCall

// Approval 是可持久化、可由当前用户确认的工具调用清单。
type Approval struct {
	// ID 是一次性确认编号。
	ID string `json:"id"`
	// Calls 是本次需要明确确认的全部调用。
	Calls []ApprovalInfo `json:"calls"`
	// ExpiresAt 是确认截止时间。
	ExpiresAt time.Time `json:"expires_at"`
}

// RunState 保存恢复时必须沿用的模型和工具集合。
type RunState struct {
	// Terminal 是发起运行的终端。
	Terminal string `json:"terminal"`
	// ProviderID 是原始模型供应商。
	ProviderID int64 `json:"provider_id"`
	// ModelName 是原始模型名称。
	ModelName string `json:"model_name"`
	// ToolNames 是原始候选工具集合。
	ToolNames []string `json:"tool_names"`
	// ToolRevision 是原始请求工具池的修订快照。
	ToolRevision string `json:"tool_revision"`
	// ServerTools 记录原始服务端工具开关。
	ServerTools bool `json:"server_tools"`
}

// PendingApproval 是仅供服务端持久化与恢复的中断信息。
type PendingApproval struct {
	// State 保存原始运行配置。
	State RunState
	// Calls 保存 Eino 中断地址与冻结参数。
	Calls []ApprovalCall
}

const (
	// RoleUser 表示用户消息角色。
	RoleUser = "user"
	// RoleAI 表示助手消息角色。
	RoleAI = "ai"

	// KindText 表示普通文本消息类型。
	KindText = "text"
)

// Message 表示写入 AI 助手上下文的历史消息。
//
// 该结构只保留模型构造上下文所需的最小信息，调用方从数据库消息或其他来源转换时，
// 不需要把附件、模型、降级等展示层元数据带入历史上下文。
type Message struct {
	// Role 消息角色，只允许 user 或 ai。
	Role string `json:"role"`
	// Content 消息正文，进入模型前会再次过滤空白内容。
	Content string `json:"content"`
	// Tools 当前历史轮次实际使用过的工具，仅用于短追问时延续候选工具。
	Tools []ToolUsage `json:"tools"`
	// Attachments 用户历史消息携带的图片附件；仅最近一条带图用户消息的字节会被
	// 填充并作为多模态输入，避免逐轮重传全部历史图片。
	Attachments []Attachment `json:"attachments"`
}

// Attachment 表示 AI 助手运行时可消费的附件。
//
// 前端上传后传入的 proto 附件只包含文件元信息；业务层会读取 OSS 文件内容后填充
// Content 或 Bytes。运行时根据 MIME 类型决定将附件作为文本片段还是多模态图片输入。
type Attachment struct {
	// FileID 服务端上传到模型供应商后的临时文件编号，不接受客户端提供。
	FileID string `json:"-"`
	// Name 附件名称，用于提示词中展示给模型。
	Name string `json:"name"`
	// Size 附件大小，模型无法直接读取文件时会作为辅助说明。
	Size int64 `json:"size"`
	// URL 附件地址，用于追踪来源；不会直接作为远端图片地址传给模型。
	URL string `json:"url"`
	// MIMEType 附件 MIME 类型，决定文本提取和图片输入路径。
	MIMEType string `json:"mimeType"`
	// Content 附件文本内容，通常来自文本、JSON、XML、CSV 等可直接读取的文件。
	Content string `json:"content"`
	// Bytes 附件原始字节，图片和 PDF 会通过该字段上传到模型供应商。
	Bytes []byte `json:"-"`
}

// Response 表示 AI 助手单轮回复结果。
//
// 该结构同时承载模型原始回复与本地降级回复。落库时会被序列化为包含正文和元信息的
// JSON，返回前端时再拆回正文、来源、模型名称和降级原因。
type Response struct {
	// Approval 是向当前用户展示的人工确认清单。
	Approval *Approval `json:"approval,omitempty"`
	// Pending 保存 Eino 中断地址和恢复配置，不向客户端输出。
	Pending *PendingApproval `json:"-"`
	// Content 回复正文，面向前端展示。
	Content string `json:"content"`
	// Token 本次调用 token 消耗。
	Token TokenUsage `json:"token"`
	// Tools 本轮回复实际使用的工具列表。
	Tools []ToolUsage `json:"tools"`
	// Source 回复来源，例如 llm 或 fallback。
	Source string `json:"source"`
	// Model 使用的模型名称，便于前端展示和排障。
	Model string `json:"model"`
	// Fallback 标记本次回复是否来自备用模型或本地兜底逻辑。
	Fallback bool `json:"fallback"`
	// FallbackReason 记录触发降级的底层错误信息，仅用于排障和后台展示。
	FallbackReason string `json:"fallbackReason"`
	// Flow 记录本次回复所属的模块固定流程。
	Flow string `json:"flow"`
	// Step 记录本次回复所属的流程步骤。
	Step string `json:"step"`
	// BlocksJSON 记录模块定义的结构化内容 JSON。
	BlocksJSON string `json:"blocksJson"`
	// FlowResult 是等待用户继续时保存的上一步结果，仅供服务端恢复。
	FlowResult *string `json:"-"`
	// Attachments 是本轮回复产出的文件附件，来源于工具生成的持久化文件。
	Attachments []*basev1.AiAttachment `json:"attachments,omitempty"`
}

// TokenUsage 表示 AI 助手单轮真实 token 使用量。
type TokenUsage struct {
	// Input 输入 token 数。
	Input int32 `json:"input"`
	// Output 输出 token 数。
	Output int32 `json:"output"`
	// Cache 命中缓存 token 数。
	Cache int32 `json:"cache"`
	// Total 总 token 数。
	Total int32 `json:"total"`
}

// ToolUsage 表示 AI 助手单轮回复涉及的工具。
type ToolUsage struct {
	// CallID 关联同一运行中的工具活动。
	CallID string `json:"call_id,omitempty"`
	// Type 工具类型，例如 function 或 server。
	Type string `json:"type"`
	// Name 工具名称，用于排障和唯一识别。
	Name string `json:"name"`
	// Title 工具展示名称，优先使用生成工具描述。
	Title string `json:"title"`
	// Status 工具状态，例如 success、error。
	Status string `json:"status"`
	// Input 工具原始入参 JSON，用于后台展开排障。
	Input string `json:"input"`
	// Output 工具原始出参 JSON，用于后台展开排障。
	Output string `json:"output"`
}

// ToolAccessChecker 判断 Agent 工具是否允许在当前终端暴露。
type ToolAccessChecker interface {
	// ToolConfigs 返回当前终端允许暴露给 Agent 的工具配置。
	ToolConfigs(ctx context.Context, terminal string, names []string) (map[string]ToolConfig, error)
	// PrepareToolCall 在执行前重新授权并返回经过租户补全和校验的参数。
	PrepareToolCall(ctx context.Context, terminal string, name string, arguments string) (string, bool, error)
}

// ToolConfig 表示 Agent 工具运行时配置。
type ToolConfig struct {
	// Enabled 表示工具是否允许暴露给 Agent。
	Enabled bool
	// Prompts 表示覆盖生成工具描述和命中判断的业务提示词。
	Prompts []string
}

// RuntimeInput 表示 AI 助手运行时输入。
//
// 业务层在进入 Runtime 前完成鉴权、会话归属、附件读取、历史消息查询等工作；
// Runtime 只负责将这些输入组装成 Eino 消息和当前轮用户消息。
type RuntimeInput struct {
	// AssistantName 是管理端给当前会话配置的助手自称。
	AssistantName string
	// AssistantInstructions 替代通用角色与回答风格，工具权限和审批规则始终由系统控制。
	AssistantInstructions string
	// ContextSummary 是业务层读取的候选内部摘要，必须由运行时验证来源。
	ContextSummary *ContextSummary
	// SaveContextSummary 在摘要成功后保存缓存，不得改变原消息。
	SaveContextSummary func(context.Context, ContextSummary) error
	// CheckPointID 由业务层分配，不接受模型或客户端指定。
	CheckPointID string
	// Terminal 终端标识，例如 admin 或 app，会注入到系统提示词。
	Terminal string
	// UserName 当前用户展示名称，会注入到系统提示词供模型理解上下文。
	UserName string
	// SessionTitle 当前会话标题，会注入到系统提示词供模型理解会话语境。
	SessionTitle string
	// SessionID 当前会话编号，预留给后续追踪、工具调用或日志串联。
	SessionID string
	// ProviderID 当前选择的AI供应商编号。
	ProviderID int64
	// ModelName 当前选择的模型名称。
	ModelName string
	// Summary 是会话列表展示摘要，不是长期模型记忆。
	Summary string
	// LongTermMemory 是经过权限、相关性和预算过滤后的长期记忆，不代表当前指令或工具授权。
	LongTermMemory string
	// KnowledgeContext 知识库检索注入的上下文，非空时追加到系统提示词。
	KnowledgeContext string
	// Content 本轮用户文本内容。
	Content string
	// Attachments 本轮用户附件列表，已经由业务层读取过可用内容。
	Attachments []Attachment
	// History 会话历史消息，按时间正序传入。
	History []Message
}
