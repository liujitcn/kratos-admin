package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/message"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	modelconfig "github.com/liujitcn/kratos-kit/ai/model"
)

// countingToolChecker 记录工具配置查询次数，模拟每次查询都需要重新核验权限的检查器。
type countingToolChecker struct {
	configs int
}

// ToolConfigs 返回启用的工具配置并记录查询次数。
func (c *countingToolChecker) ToolConfigs(_ context.Context, _ string, names []string) (map[string]ToolConfig, error) {
	c.configs++
	result := make(map[string]ToolConfig, len(names))
	for _, name := range names {
		result[name] = ToolConfig{Enabled: true}
	}
	return result, nil
}

// PrepareToolCall 保留真实执行前的权限复核边界。
func (*countingToolChecker) PrepareToolCall(_ context.Context, _ string, _ string, arguments string) (string, bool, error) {
	return arguments, false, nil
}

// TestRuntimeReusesInitialToolConfigs 验证一次对话准备阶段只查询一次工具配置，并保留模型调用前的动态复核。
func TestRuntimeReusesInitialToolConfigs(t *testing.T) {
	checker := &countingToolChecker{}
	model := &contextBudgetModel{}
	client := &AssistantClient{AgenticModel: model, ContextWindow: 8192, MaxOutputTokens: 1024, DisableStreaming: true}
	info := &schema.ToolInfo{Name: "private_tool", Desc: "只读工具"}
	runtime := NewRuntime(RuntimeConfig{
		Client:  client,
		Checker: checker,
		AdminTools: []Tool{utils.NewTool(info, func(context.Context, map[string]any) (string, error) {
			return "{}", nil
		})},
	})

	response, err := runtime.RunStream(t.Context(), RuntimeInput{Terminal: "admin", Content: "你好"}, func(string) {})
	if err != nil || response == nil || response.Content != "你好" {
		t.Fatalf("运行结果异常: response=%+v err=%v", response, err)
	}
	if checker.configs != 2 {
		t.Fatalf("同一轮初始化重复查询工具配置: got=%d, want=2", checker.configs)
	}
}

// TestResolvePromptRoutesUnmatchedPrivateMetricsToBI 验证未命中直接接口时优先提示自然语言问数工具。
func TestResolvePromptRoutesUnmatchedPrivateMetricsToBI(t *testing.T) {
	prompt := (&Runtime{}).resolvePrompt(t.Context(), RuntimeInput{Terminal: "admin"})
	if !strings.Contains(prompt, "bi_query_service_ask_bi_query") {
		t.Fatalf("AI 路由提示缺少自然语言问数工具: %s", prompt)
	}
	if !strings.Contains(prompt, "preview_bi_query") {
		t.Fatalf("AI 路由提示缺少预览工具边界: %s", prompt)
	}
}

// TestResolvePromptIncludesAssistantConfiguration 验证自定义行为只出现一次，并保留工具和审批规则。
func TestResolvePromptIncludesAssistantConfiguration(t *testing.T) {
	prompt := (&Runtime{}).resolvePrompt(t.Context(), RuntimeInput{
		Terminal: "admin", AssistantName: "能源助手", AssistantInstructions: "用简体中文说明数据口径。",
	})
	for _, expected := range []string{"能源助手", "用简体中文说明数据口径。", "bi_query_service_ask_bi_query", "approval rules above"} {
		if strings.Count(prompt, expected) != 1 {
			t.Fatalf("系统提示词应恰好包含一次 %q", expected)
		}
	}
	if strings.Contains(prompt, fallbackAIInstruction) {
		t.Fatal("自定义指令不应与通用角色重复拼接")
	}
}

// TestResolvePromptSelectsInstructions 验证传入指令替换通用角色，未传入时仍使用本地化行为。
func TestResolvePromptSelectsInstructions(t *testing.T) {
	runtime := &Runtime{localizeMessage: func(_ context.Context, key string, _ map[string]any, fallback string) string {
		if key == "base.ai.prompt.instruction" {
			return "本地化通用角色"
		}
		return fallback
	}}
	for _, terminal := range []string{"admin", "app"} {
		prompt := runtime.resolvePrompt(t.Context(), RuntimeInput{Terminal: terminal})
		if strings.Count(prompt, "本地化通用角色") != 1 {
			t.Fatalf("%s 未传入行为指令时应沿用本地化角色", terminal)
		}
	}
	prompt := runtime.resolvePrompt(t.Context(), RuntimeInput{Terminal: "admin", AssistantInstructions: "先回答结论"})
	if strings.Contains(prompt, "本地化通用角色") || strings.Count(prompt, "先回答结论") != 1 {
		t.Fatal("指定行为指令后不应继续使用本地化角色")
	}
}

// TestBuildUserMessageKeepsCheckpointPDF 验证审批检查点模式仍将 PDF 内容作为可恢复的文件输入发送。
func TestBuildUserMessageKeepsCheckpointPDF(t *testing.T) {
	runtime := &Runtime{}
	client := model.NewAssistantClient(&modelconfig.ModelConfig{APIType: modelconfig.APITypeResponses})
	input := RuntimeInput{
		CheckPointID: "approval-1",
		Content:      "请阅读附件",
		Attachments: []Attachment{{
			Name:     "report.pdf",
			MIMEType: "application/pdf",
			Bytes:    []byte("%PDF-1.7"),
		}},
	}
	var cleanup func()
	input, cleanup = runtime.prepareAttachments(t.Context(), input, client)
	if cleanup != nil {
		t.Fatal("检查点输入不应依赖需要清理的供应商临时文件")
	}
	userMessage := runtime.buildUserMessage(t.Context(), input, client)
	for _, block := range userMessage.ContentBlocks {
		if file := block.UserInputFile; file != nil {
			if file.Name != "report.pdf" || file.FileID != "" || file.Base64Data != "JVBERi0xLjc=" {
				t.Fatalf("PDF 文件输入未保留名称与内联内容: %+v", file)
			}
			return
		}
	}
	t.Fatal("审批检查点模式丢失 PDF 文件内容")
}

// TestBuildUserMessageSkipsUnuploadedPDFBytes 验证供应商文件上传失败时不发送无效的 PDF 原始文件输入。
func TestBuildUserMessageSkipsUnuploadedPDFBytes(t *testing.T) {
	runtime := &Runtime{}
	client := model.NewAssistantClient(&modelconfig.ModelConfig{APIType: modelconfig.APITypeResponses})
	userMessage := runtime.buildUserMessage(context.Background(), RuntimeInput{
		Content: "请阅读附件",
		Attachments: []Attachment{{
			Name:     "report.pdf",
			MIMEType: "application/pdf",
			Bytes:    []byte("%PDF-1.7"),
		}},
	}, client)

	for _, block := range userMessage.ContentBlocks {
		if block.UserInputFile != nil {
			t.Fatal("未上传成功的 PDF 不应生成 UserInputFile")
		}
	}
}

func TestHasUnparsedToolCall(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		content string
		want    bool
	}{
		{name: "标准标签", content: "<tool_calls>{\"name\":\"list\"}</tool_calls>", want: true},
		{name: "DeepSeek标签", content: "<｜tool▁calls▁begin｜>", want: true},
		{name: "普通文本", content: "已完成统计", want: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := hasUnparsedToolCall(message.AIText(testCase.content)); got != testCase.want {
				t.Fatalf("hasUnparsedToolCall() = %v, want %v", got, testCase.want)
			}
		})
	}
}
