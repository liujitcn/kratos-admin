package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/go-kratos/kratos/v3/log"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/callback"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/message"
)

const toolResultCompactionMarker = "\n[工具结果已压缩，已省略后续内容；如需完整数据请缩小查询范围或重新调用工具]"

// ToolTitleResolver 根据工具名返回展示标题。
type ToolTitleResolver func(name string) string

// ToolFilterHandler 在模型调用前按本轮候选裁剪工具定义。
type ToolFilterHandler struct {
	// ContextWindow 和 MaxOutputTokens 限制包括工具结果在内的每次模型请求。
	ContextWindow   int
	MaxOutputTokens int
	// MaxInputTokens 是模型单次请求最大输入 Token 数，0 表示不设置应用侧输入上限。
	MaxInputTokens int
	*adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]
	// BeforeModel 在模型调用前核实后台执行状态。
	BeforeModel func(context.Context) error
	// ResolveToolInfos 在模型前读取最新授权集合。
	ResolveToolInfos func(context.Context) []*schema.ToolInfo
	// AllowToolSearch 保留仅基于授权池创建的框架搜索工具。
	AllowToolSearch bool
	allowedNames    map[string]bool
	enabled         bool
}

// NewToolFilterHandler 创建工具筛选中间件。
func NewToolFilterHandler(toolInfos []*schema.ToolInfo) *ToolFilterHandler {
	allowedNames := make(map[string]bool, len(toolInfos))
	for _, info := range toolInfos {
		// 工具定义缺失名称时无法被模型稳定引用，过滤掉避免误放行。
		if info == nil || info.Name == "" {
			continue
		}
		allowedNames[info.Name] = true
	}
	return &ToolFilterHandler{
		TypedBaseChatModelAgentMiddleware: &adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]{},
		allowedNames:                      allowedNames,
		enabled:                           true,
	}
}

// NewToolMetricsHandler 创建带标题和错误本地化的工具统计中间件。
func NewToolMetricsHandler(titleResolver ToolTitleResolver, localizeMessage func(context.Context, string, map[string]any, string) string) *ToolMetricsHandler {
	return &ToolMetricsHandler{
		TypedBaseChatModelAgentMiddleware: &adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]{},
		titleResolver:                     titleResolver,
		localizeMessage:                   localizeMessage,
	}
}

// BeforeModelRewriteState 核实执行状态和当前工具权限，并在每次模型调用前检查上下文预算。
func (h *ToolFilterHandler) BeforeModelRewriteState(
	ctx context.Context,
	state *adk.TypedChatModelAgentState[*schema.AgenticMessage],
	mc *adk.TypedModelContext[*schema.AgenticMessage],
) (context.Context, *adk.TypedChatModelAgentState[*schema.AgenticMessage], error) {
	if h.BeforeModel != nil {
		if err := h.BeforeModel(ctx); err != nil {
			return ctx, state, err
		}
	}
	// 未启用筛选或状态为空时保持 ADK 原始状态，避免影响无工具的普通问答。
	if h == nil || !h.enabled || state == nil {
		return ctx, state, nil
	}
	if h.ResolveToolInfos != nil {
		current := make(map[string]bool)
		for _, info := range h.ResolveToolInfos(ctx) {
			if info != nil && h.allowedNames[info.Name] {
				current[info.Name] = true
			}
		}
		if h.AllowToolSearch {
			current["tool_search"] = true
		}
		h.allowedNames = current
	}
	state.ToolInfos = h.filter(state.ToolInfos)
	state.DeferredToolInfos = h.filter(state.DeferredToolInfos)
	// 旧模型上下文可能仍持有完整工具目录，必须与本轮实际发送的定义同步。
	if mc != nil {
		mc.Tools = state.ToolInfos
	}
	window := h.ContextWindow
	output := h.MaxOutputTokens
	infos := append(append([]*schema.ToolInfo(nil), state.ToolInfos...), state.DeferredToolInfos...)
	budget := h.MaxInputTokens
	if budget <= 0 {
		if window > 0 {
			if output > 0 && window > output+1024 {
				budget = window - output - 1024
			} else {
				budget = window
			}
		} else {
			budget = int(^uint(0) >> 1)
		}
	}
	if message.EstimateTokens(state.Messages, infos) > budget {
		var compacted []*schema.AgenticMessage
		var compactedOK bool
		compacted, compactedOK = compactToolResultMessages(state.Messages, infos, budget)
		if compactedOK {
			state.Messages = compacted
		} else {
			return ctx, state, fmt.Errorf("模型输入（含工具结果）超过上下文预算，已停止后续执行；请缩短输入或选择更大模型")
		}
	}
	if message.EstimateTokens(state.Messages, infos) > budget {
		return ctx, state, fmt.Errorf("模型输入（含工具结果）超过上下文预算，已停止后续执行；请缩短输入或选择更大模型")
	}
	return ctx, state, nil
}

// AfterModelRewriteState 在工具执行和审批前合并同编号的重复或占位块，冲突编号直接终止。
func (h *ToolFilterHandler) AfterModelRewriteState(ctx context.Context, state *adk.TypedChatModelAgentState[*schema.AgenticMessage], _ *adk.TypedModelContext[*schema.AgenticMessage]) (context.Context, *adk.TypedChatModelAgentState[*schema.AgenticMessage], error) {
	if len(state.Messages) == 0 {
		return ctx, state, nil
	}
	value := state.Messages[len(state.Messages)-1]
	if value == nil || value.Role != schema.AgenticRoleTypeAssistant {
		return ctx, state, nil
	}
	previousIDs := make(map[string]bool)
	for _, history := range state.Messages[:len(state.Messages)-1] {
		for _, call := range message.ToolCalls(history) {
			if call.ID != "" {
				previousIDs[call.ID] = true
			}
		}
	}
	seen := make(map[string]int)
	blocks := make([]*schema.ContentBlock, 0, len(value.ContentBlocks))
	for _, block := range value.ContentBlocks {
		if block != nil && block.FunctionToolCall != nil && block.FunctionToolCall.CallID != "" {
			call := block.FunctionToolCall
			if previousIDs[call.CallID] {
				return ctx, state, fmt.Errorf("模型重复使用已处理的工具调用编号 %q，已停止执行", call.CallID)
			}
			if index, ok := seen[call.CallID]; ok {
				previous := blocks[index].FunctionToolCall
				// 部分网关先发送同名空参数占位块，完整块到达后仅保留一次可执行调用。
				if previous.Name != "" && previous.Name == call.Name && (previous.Arguments == "" || call.Arguments == "") {
					if previous.Arguments == "" {
						blocks[index] = block
					}
					continue
				}
				if previous.Name != call.Name || previous.Arguments != call.Arguments {
					return ctx, state, fmt.Errorf("模型返回冲突的工具调用编号 %q，已停止执行", call.CallID)
				}
				continue
			}
			seen[call.CallID] = len(blocks)
		}
		blocks = append(blocks, block)
	}
	var err error
	blocks, err = removeVerifiedToolCallFragments(blocks)
	if err != nil {
		return ctx, state, err
	}
	// 统计历史中同名同参的调用次数，阻断模型对同一调用的循环重发（审批循环防护）。
	identical := make(map[string]int)
	for _, history := range state.Messages[:len(state.Messages)-1] {
		for _, call := range message.ToolCalls(history) {
			if call.Function.Name == "" {
				continue
			}
			identical[call.Function.Name+"\x00"+call.Function.Arguments]++
		}
	}
	for _, block := range blocks {
		call := block.FunctionToolCall
		if call == nil || call.Name == "" {
			continue
		}
		// 首次失败后附有防重试指令仍原样重发时，这里兜底终止，避免反复弹出审批卡。
		if prior := identical[call.Name+"\x00"+call.Arguments]; prior >= 2 {
			return ctx, state, fmt.Errorf("工具 %q 已用相同参数执行 %d 次仍未得到可用结果，已停止循环；请基于已有结果总结或改用其他信息来源", call.Name, prior)
		}
	}
	// 仅复制消息外壳，不改模型回调仍可能读取的原消息。
	cloned := *value
	cloned.ContentBlocks = blocks
	state.Messages[len(state.Messages)-1] = &cloned
	return ctx, state, nil
}

// BeforeAgent 将本轮可执行工具池同步限制到允许暴露的集合内。
func (h *ToolFilterHandler) BeforeAgent(
	ctx context.Context,
	runCtx *adk.ChatModelAgentContext,
) (context.Context, *adk.ChatModelAgentContext, error) {
	// runCtx 为空时没有可执行工具池，保持原始上下文。
	if h == nil || !h.enabled || runCtx == nil {
		return ctx, runCtx, nil
	}
	tools := make([]tool.BaseTool, 0, len(runCtx.Tools))
	for _, item := range runCtx.Tools {
		// 空工具没有执行能力，跳过即可。
		if item == nil {
			continue
		}
		info, err := item.Info(ctx)
		// 读取工具定义失败时不能确认名称，出于安全边界不暴露给本轮 Agent。
		if err != nil || info == nil || info.Name == "" {
			continue
		}
		// 只保留本轮候选工具，避免模型绕过业务层筛选直接调用完整工具池。
		if h.allowedNames[info.Name] {
			tools = append(tools, item)
		}
	}
	runCtx.Tools = tools
	return ctx, runCtx, nil
}

// ToolMetricsHandler 统一记录函数工具调用、耗时、入参、出参和错误 JSON。
type ToolMetricsHandler struct {
	*adk.TypedBaseChatModelAgentMiddleware[*schema.AgenticMessage]
	titleResolver   ToolTitleResolver
	localizeMessage func(context.Context, string, map[string]any, string) string
}

// filter 收紧普通和延迟工具定义。
func (h *ToolFilterHandler) filter(infos []*schema.ToolInfo) []*schema.ToolInfo {
	// 没有工具定义时直接返回原切片，减少无意义分配。
	if len(infos) == 0 {
		return infos
	}
	result := make([]*schema.ToolInfo, 0, len(infos))
	for _, info := range infos {
		// 空名称工具无法被模型调用，也不能进入候选描述。
		if info == nil || info.Name == "" {
			continue
		}
		// allowedNames 是业务层挑选出的本轮工具白名单。
		if h.allowedNames[info.Name] {
			result = append(result, info)
		}
	}
	return result
}

// WrapInvokableToolCall 关联调用编号并记录工具结果，超时或网络结果未知时终止循环。
func (h *ToolMetricsHandler) WrapInvokableToolCall(
	ctx context.Context,
	endpoint adk.InvokableToolCallEndpoint,
	tCtx *adk.ToolContext,
) (adk.InvokableToolCallEndpoint, error) {
	return func(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
		startedAt := time.Now()
		name := toolContextName(tCtx)
		title := h.toolTitle(name)
		callback.EmitActivity(ctx, callback.Activity{
			ID:        toolActivityID(tCtx, name),
			Phase:     "tool",
			Status:    "running",
			ToolName:  name,
			ToolTitle: title,
		})
		err := context.Cause(ctx)
		if err != nil {
			return "", err
		}
		var output string
		output, err = endpoint(ctx, argumentsInJSON, opts...)
		if _, interrupted := compose.IsInterruptRerunError(err); interrupted {
			return output, err
		}
		call := callback.ToolCall{
			ID:       toolActivityID(tCtx, name),
			Type:     "function",
			Name:     name,
			Title:    title,
			Status:   "success",
			Input:    argumentsInJSON,
			Output:   output,
			Duration: time.Since(startedAt),
		}
		// 普通业务错误允许模型修正；取消、超时和网络结果未知必须终止，不能自动重放。
		if err != nil {
			call.Status = "error"
			log.Error(fmt.Sprintf("Agent tool execution failed name=%s err=%v", name, err))
			call.Error, call.Output = describeToolFailure(err, toolFailureMessage(ctx, name, h.localizeMessage))
			callback.EmitActivity(ctx, callback.Activity{
				ID:        toolActivityID(tCtx, name),
				Phase:     "tool",
				Status:    "failed",
				Summary:   call.Error,
				ToolName:  name,
				ToolTitle: title,
			})
			recordToolCall(ctx, call)
			_, networkError := errors.AsType[net.Error](err)
			if errors.Is(err, ErrToolOutcomeUnknown) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || networkError {
				return call.Output, fmt.Errorf("已停止后续调用，请先核实外部结果: %w: %w", ErrToolOutcomeUnknown, err)
			}
			return call.Output, nil
		}
		// 空输出会让模型难以判断工具是否成功，统一使用空 JSON 对象表示成功但无数据。
		if call.Output == "" {
			call.Output = "{}"
		}
		callback.EmitActivity(ctx, callback.Activity{
			ID:        toolActivityID(tCtx, name),
			Phase:     "tool",
			Status:    "completed",
			ToolName:  name,
			ToolTitle: title,
		})
		recordToolCall(ctx, call)
		return call.Output, nil
	}, nil
}

// WrapEnhancedInvokableToolCall 为结构化工具复用标准调用的错误处理和度量。
func (h *ToolMetricsHandler) WrapEnhancedInvokableToolCall(ctx context.Context, endpoint adk.EnhancedInvokableToolCallEndpoint, tCtx *adk.ToolContext) (adk.EnhancedInvokableToolCallEndpoint, error) {
	return func(ctx context.Context, arguments *schema.ToolArgument, opts ...tool.Option) (*schema.ToolResult, error) {
		var result *schema.ToolResult
		wrapped, err := h.WrapInvokableToolCall(ctx, func(callCtx context.Context, input string, options ...tool.Option) (output string, err error) {
			result, err = endpoint(callCtx, &schema.ToolArgument{Text: input}, options...)
			if err != nil {
				result = nil
				return "", err
			}
			return ToolResultSummary(result)
		}, tCtx)
		if err != nil {
			return nil, err
		}
		var output string
		output, err = wrapped(ctx, arguments.Text, opts...)
		if err != nil {
			return nil, err
		}
		if result == nil {
			result = &schema.ToolResult{Parts: []schema.ToolOutputPart{{Type: schema.ToolPartTypeText, Text: output}}}
		}
		return result, nil
	}, nil
}

// ToolResultSummary 只序列化文本摘要与媒体类型，避免审计重复保存二进制。
func ToolResultSummary(result *schema.ToolResult) (string, error) {
	var summary []schema.ToolOutputPart
	if result != nil {
		for _, part := range result.Parts {
			summary = append(summary, schema.ToolOutputPart{Type: part.Type, Text: part.Text[:min(len(part.Text), 2000)]})
		}
	}
	raw, err := json.Marshal(summary)
	return string(raw), err
}

// toolTitle 返回工具调用展示标题。
func (h *ToolMetricsHandler) toolTitle(name string) string {
	if h != nil && h.titleResolver != nil {
		return h.titleResolver(name)
	}
	return name
}

// recordToolCall 将工具调用写入统一记录器。
func recordToolCall(ctx context.Context, call callback.ToolCall) {
	recorder := callback.FromContext(ctx)
	// 没有 recorder 时说明当前调用不需要展示统计，工具结果仍正常返回给模型。
	if recorder == nil {
		return
	}
	recorder.RecordTool(call)
}

// toolFailureMessage 按请求语言生成工具执行失败提示。
func toolFailureMessage(ctx context.Context, name string, localize func(context.Context, string, map[string]any, string) string) string {
	fallback := fmt.Sprintf("Tool %s failed. Check the service logs.", name)
	if localize == nil {
		return fallback
	}
	return localize(ctx, "system.ai.chat.error.tool_failed", map[string]any{"Name": name}, fallback)
}

// toolContextName 读取 ADK 工具上下文中的工具名。
func toolContextName(tCtx *adk.ToolContext) string {
	// 工具上下文缺失时无法定位工具名，返回空字符串让 recorder 自行过滤。
	if tCtx == nil {
		return ""
	}
	return tCtx.Name
}

// toolActivityID 返回工具活动的稳定编号。
func toolActivityID(tCtx *adk.ToolContext, name string) string {
	if tCtx != nil && tCtx.CallID != "" {
		return tCtx.CallID
	}
	return "tool:" + name
}

// compactToolResultMessages 在不改变用户正文的前提下，按模型预算压缩工具结果文本。
func compactToolResultMessages(messages []*schema.AgenticMessage, tools []*schema.ToolInfo, budget int) ([]*schema.AgenticMessage, bool) {
	maxRunes := maxToolResultRunes(messages)
	if budget <= 0 || maxRunes == 0 {
		return messages, false
	}
	low, high := 0, maxRunes
	var best []*schema.AgenticMessage
	for low <= high {
		limit := (low + high) / 2
		candidate, changed := cloneToolResultMessages(messages, limit)
		if !changed {
			high = limit - 1
			continue
		}
		if message.EstimateTokens(candidate, tools) <= budget {
			best = candidate
			low = limit + 1
			continue
		}
		high = limit - 1
	}
	if best == nil {
		return messages, false
	}
	return best, true
}

// maxToolResultRunes 返回当前消息中最长文本工具结果的字符数。
func maxToolResultRunes(messages []*schema.AgenticMessage) int {
	maxRunes := 0
	for _, item := range messages {
		if item == nil {
			continue
		}
		for _, block := range item.ContentBlocks {
			if block == nil || block.FunctionToolResult == nil {
				continue
			}
			for _, content := range block.FunctionToolResult.Content {
				if content == nil || content.Text == nil {
					continue
				}
				maxRunes = max(maxRunes, len([]rune(content.Text.Text)))
			}
		}
	}
	return maxRunes
}

// cloneToolResultMessages 复制并限制文本工具结果，保留调用编号和非文本媒体块。
func cloneToolResultMessages(messages []*schema.AgenticMessage, maxRunes int) ([]*schema.AgenticMessage, bool) {
	candidate := append([]*schema.AgenticMessage(nil), messages...)
	changed := false
	for messageIndex, item := range messages {
		if item == nil {
			continue
		}
		blocks := append([]*schema.ContentBlock(nil), item.ContentBlocks...)
		messageChanged := false
		for blockIndex, block := range item.ContentBlocks {
			if block == nil || block.FunctionToolResult == nil {
				continue
			}
			var resultCopy *schema.FunctionToolResult
			for contentIndex, content := range block.FunctionToolResult.Content {
				if content == nil || content.Text == nil || len([]rune(content.Text.Text)) <= maxRunes {
					continue
				}
				if resultCopy == nil {
					value := *block.FunctionToolResult
					value.Content = append([]*schema.FunctionToolResultContentBlock(nil), block.FunctionToolResult.Content...)
					resultCopy = &value
				}
				contentCopy := *content
				textCopy := *content.Text
				textCopy.Text = compactToolResultText(textCopy.Text, maxRunes)
				contentCopy.Text = &textCopy
				resultCopy.Content[contentIndex] = &contentCopy
			}
			if resultCopy == nil {
				continue
			}
			blockCopy := *block
			blockCopy.FunctionToolResult = resultCopy
			blocks[blockIndex] = &blockCopy
			messageChanged = true
		}
		if !messageChanged {
			continue
		}
		messageCopy := *item
		messageCopy.ContentBlocks = blocks
		candidate[messageIndex] = &messageCopy
		changed = true
	}
	return candidate, changed
}

// compactToolResultText 截断工具结果文本并保留明确的压缩提示。
func compactToolResultText(content string, maxRunes int) string {
	contentRunes := []rune(content)
	if len(contentRunes) <= maxRunes {
		return content
	}
	markerRunes := []rune(toolResultCompactionMarker)
	if maxRunes <= len(markerRunes) {
		return toolResultCompactionMarker
	}
	return string(contentRunes[:maxRunes-len(markerRunes)]) + toolResultCompactionMarker
}
