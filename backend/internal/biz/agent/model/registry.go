package model

import (
	"errors"
	"sync"

	"github.com/liujitcn/kratos-kit/ai/model"
)

// ProviderModel 表示供应商下的一个可用模型。
type ProviderModel struct {
	// ProviderID 是数据库中的供应商编号。
	ProviderID int64
	// ProviderName 是供应商展示名称。
	ProviderName string
	// DisplayName 是模型在聊天前端的展示名称，为空时由前端按模型名映射。
	DisplayName string
	// Config 是当前模型的运行参数。
	Config *model.ModelConfig
	// ContextWindow 是模型声明的上下文容量。
	ContextWindow int
	// MaxInputTokens 是模型单次请求最大输入 Token 数，0 表示不设置应用侧输入上限。
	MaxInputTokens int
	// Reasoning 是 Responses 模型的思考配置。
	Reasoning ReasoningConfig
	// WebSearchEnabled 是 Responses 模型是否允许使用联网搜索。
	WebSearchEnabled bool
}

// ModelOption 表示可以提供给聊天前端的供应商和模型名称。
type ModelOption struct {
	// ProviderID 是数据库中的供应商编号。
	ProviderID int64
	// ProviderName 是供应商展示名称。
	ProviderName string
	// ModelName 是供应商支持的模型名称。
	ModelName string
	// DisplayName 是模型在聊天前端的展示名称，为空时由前端按模型名映射。
	DisplayName string
}

type registeredModel struct {
	option ModelOption
	client *AssistantClient
}

// AssistantClientResolver 定义 AI 助手模型的选择能力。
type AssistantClientResolver interface {
	ResolveAssistantClient(int64, string) (*AssistantClient, error)
	DefaultAssistantClient() *AssistantClient
	HasEnabledAssistantClient() bool
}

// Registry 保存数据库配置对应的可用模型客户端快照。
type Registry struct {
	mu     sync.RWMutex
	models []registeredModel
}

// NewRegistry 创建空的 AI 模型注册表。
func NewRegistry() *Registry {
	return &Registry{models: []registeredModel{}}
}

// Replace 根据已启用的供应商配置重建模型客户端快照。
func (r *Registry) Replace(values []ProviderModel) {
	models := make([]registeredModel, 0, len(values))
	for _, value := range values {
		if value.Config == nil {
			continue
		}
		name := value.ProviderName + " / " + value.Config.ModelName
		client := NewAssistantClientWithName(value.Config, name)
		client.MaxInputTokens = value.MaxInputTokens
		client.reasoning = value.Reasoning
		client.webSearchEnabled = value.WebSearchEnabled
		if value.ContextWindow > 0 {
			client.ContextWindow = value.ContextWindow
		}
		if !client.Enabled() {
			continue
		}
		models = append(models, registeredModel{
			option: ModelOption{
				ProviderID:   value.ProviderID,
				ProviderName: value.ProviderName,
				ModelName:    value.Config.ModelName,
				DisplayName:  value.DisplayName,
			},
			client: client,
		})
	}
	r.mu.Lock()
	r.models = models
	r.mu.Unlock()
}

// ResolveAssistantClient 根据供应商和模型名称解析模型客户端；未指定时使用首个可用模型。
func (r *Registry) ResolveAssistantClient(providerID int64, modelName string) (*AssistantClient, error) {
	if providerID == 0 && modelName == "" {
		client := r.DefaultAssistantClient()
		if client == nil {
			return nil, errors.New("AI助手没有已启用的模型")
		}
		return client, nil
	}
	if providerID <= 0 || modelName == "" {
		return nil, errors.New("AI供应商和模型选择不完整")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, item := range r.models {
		if item.option.ProviderID == providerID && item.option.ModelName == modelName {
			return item.client, nil
		}
	}
	return nil, errors.New("AI供应商或模型未启用")
}

// DefaultAssistantClient 返回当前快照中的首个可用模型客户端。
func (r *Registry) DefaultAssistantClient() *AssistantClient {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.models) == 0 {
		return nil
	}
	return r.models[0].client
}

// DefaultChatClient 从同一快照中获取默认模型和用于业务记录的原始模型名。
func (r *Registry) DefaultChatClient() *ChatClient {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.models) == 0 {
		return nil
	}
	item := r.models[0]
	return &ChatClient{AgenticModel: item.client.AgenticModel, name: item.option.ModelName}
}

// HasEnabledAssistantClient 判断当前快照中是否存在可用模型。
func (r *Registry) HasEnabledAssistantClient() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.models) > 0
}

// ModelOptions 返回当前快照的供应商和模型名称列表。
func (r *Registry) ModelOptions() []ModelOption {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	options := make([]ModelOption, 0, len(r.models))
	for _, item := range r.models {
		options = append(options, item.option)
	}
	return options
}
