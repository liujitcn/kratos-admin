package middleware

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/message"
)

// TestToolFilterVerifiesResponseFragments 验证仅丢弃与同源完整调用逐字一致的匿名参数碎片。
func TestToolFilterVerifiesResponseFragments(t *testing.T) {
	for _, test := range []struct {
		name          string
		fragment      string
		itemID        string
		completeFirst bool
		wantErr       bool
	}{
		{name: "完整调用在后", fragment: "42}", itemID: "item-1"},
		{name: "完整调用在前", fragment: "42}", itemID: "item-1", completeFirst: true},
		{name: "碎片参数不一致", fragment: "43}", itemID: "item-1", wantErr: true},
		{name: "碎片来源不一致", fragment: "42}", itemID: "item-other", wantErr: true},
		{name: "碎片无来源", fragment: "42}", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			placeholder := schema.NewContentBlock(&schema.FunctionToolCall{CallID: "call-1", Name: "read_counter"})
			placeholder.Extra = map[string]any{"openai-item-id": "item-1"}
			first := schema.NewContentBlock(&schema.FunctionToolCall{Arguments: `{"count":`})
			first.Extra = map[string]any{"openai-item-id": test.itemID}
			last := schema.NewContentBlock(&schema.FunctionToolCall{Arguments: test.fragment})
			last.Extra = map[string]any{"openai-item-id": test.itemID}
			complete := schema.NewContentBlock(&schema.FunctionToolCall{CallID: "call-1", Name: "read_counter", Arguments: `{"count":42}`})
			complete.Extra = map[string]any{"openai-item-id": "item-1"}
			blocks := []*schema.ContentBlock{placeholder, first, last, complete}
			if test.completeFirst {
				blocks = []*schema.ContentBlock{complete, first, last, placeholder}
			}
			original := &schema.AgenticMessage{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: blocks}
			state := &adk.TypedChatModelAgentState[*schema.AgenticMessage]{Messages: []*schema.AgenticMessage{original}}
			handler := NewToolFilterHandler(nil)
			var err error
			_, state, err = handler.AfterModelRewriteState(t.Context(), state, nil)
			if (err != nil) != test.wantErr {
				t.Fatalf("wantErr=%v，err=%v", test.wantErr, err)
			}
			if test.wantErr {
				return
			}
			calls := message.ToolCalls(state.Messages[0])
			if len(calls) != 1 || calls[0].ID != "call-1" || calls[0].Function.Name != "read_counter" || calls[0].Function.Arguments != `{"count":42}` {
				t.Fatalf("匿名碎片未按同源完整调用校验: %+v", calls)
			}
			if len(original.ContentBlocks) != 4 || original.ContentBlocks[0] != blocks[0] {
				t.Fatal("校验修改了原始模型消息")
			}
		})
	}
}

// TestToolCallLoopBreaker 验证同名同参调用在历史中已执行两次后，第三次原样重发直接终止。
func TestToolCallLoopBreaker(t *testing.T) {
	handler := NewToolFilterHandler(nil)
	toolCall := func(id, arguments string) *schema.AgenticMessage {
		return &schema.AgenticMessage{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: []*schema.ContentBlock{
			schema.NewContentBlock(&schema.FunctionToolCall{CallID: id, Name: "search", Arguments: arguments}),
		}}
	}
	// 两次相同调用后第三次原样重发 → 熔断。
	state := &adk.TypedChatModelAgentState[*schema.AgenticMessage]{Messages: []*schema.AgenticMessage{
		toolCall("call-1", `{"q":"kratos"}`), toolCall("call-2", `{"q":"kratos"}`), toolCall("call-3", `{"q":"kratos"}`),
	}}
	_, _, err := handler.AfterModelRewriteState(t.Context(), state, nil)
	if err == nil || !strings.Contains(err.Error(), "已停止循环") {
		t.Fatalf("同名同参第三次调用未熔断: %v", err)
	}
	// 参数不同属于模型修正，允许执行。
	stateRevised := &adk.TypedChatModelAgentState[*schema.AgenticMessage]{Messages: []*schema.AgenticMessage{
		toolCall("call-1", `{"q":"kratos"}`), toolCall("call-2", `{"q":"kratos"}`), toolCall("call-3", `{"q":"kratos 网关"}`),
	}}
	if _, _, err = handler.AfterModelRewriteState(t.Context(), stateRevised, nil); err != nil {
		t.Fatalf("修正参数的重试不应熔断: %v", err)
	}
	// 仅一次历史调用时允许一次重发（失败回注已附带防重试指令）。
	stateOnce := &adk.TypedChatModelAgentState[*schema.AgenticMessage]{Messages: []*schema.AgenticMessage{
		toolCall("call-1", `{"q":"kratos"}`), toolCall("call-9", `{"q":"kratos"}`),
	}}
	if _, _, err = handler.AfterModelRewriteState(t.Context(), stateOnce, nil); err != nil {
		t.Fatalf("单次历史调用不应熔断: %v", err)
	}
}
