package model

import (
	"github.com/cloudwego/eino-ext/components/model/agenticopenai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/openai/openai-go/v3/responses"
)

// ReasoningConfig 表示 Responses 模型的思考请求配置。
type ReasoningConfig struct {
	// Effort 是思考强度，空值表示沿用供应商默认值。
	Effort string
	// Summary 是思考摘要级别，off 或空值表示不返回思考摘要。
	Summary string
}

// WithTools 构造携带工具定义的模型调用选项。
func WithTools(toolInfos []*schema.ToolInfo) Option {
	return model.WithTools(toolInfos)
}

// ResponsesServerToolOptions 构造 Responses 内置服务端工具选项。
func ResponsesServerToolOptions() []Option {
	return []Option{
		agenticopenai.WithResponsesServerTools([]*agenticopenai.ResponsesServerToolConfig{
			{
				// 目前只开放联网搜索，其他 Responses 服务端工具后续按业务需求逐个接入。
				WebSearch: &responses.WebSearchToolParam{
					Type: responses.WebSearchToolTypeWebSearch,
				},
			},
		}),
	}
}

// ResponsesReasoningOptions 根据模型级配置构造 Responses 思考请求选项。
func ResponsesReasoningOptions(config ReasoningConfig) []Option {
	if config.Effort == "" && (config.Summary == "" || config.Summary == "off") {
		return nil
	}
	param := &responses.ReasoningParam{}
	if config.Effort != "" && config.Effort != "none" {
		param.Effort = responses.ReasoningEffort(config.Effort)
	}
	switch config.Summary {
	case "auto":
		param.Summary = responses.ReasoningSummaryAuto
	case "concise":
		param.Summary = responses.ReasoningSummaryConcise
	case "detailed":
		param.Summary = responses.ReasoningSummaryDetailed
	}
	if param.Effort == "" && param.Summary == "" {
		return nil
	}
	return []Option{agenticopenai.WithResponsesReasoning(param)}
}
