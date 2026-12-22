package biz

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestAutomaticAppPluginSelections 验证自动引用不能扩大终端、效果或账号授权范围。
func TestAutomaticAppPluginSelections(t *testing.T) {
	for _, scenario := range []string{"allowed", "disabled", "unassembled", "admin_only", "write", "unavailable", "unreviewed", "foreign_account", "wrong_plugin", "expired", "disconnected"} {
		t.Run(scenario, func(t *testing.T) {
			definition := &basev1.AiPlugin{Id: "7", Source: "MCP", Enabled: true, Assembled: true, Installation: &basev1.AiPluginInstallation{Enabled: true, Terminals: []string{"app"}}}
			account := &basev1.AiPluginConnection{Id: "11", PluginId: "7", State: "connected", ExpiresAt: 200}
			tool := &basev1.AiPluginTool{PluginId: "7", ConnectionId: "11", State: "discovered", Effect: "read", EffectiveEnabled: true}
			accounts := []*basev1.AiPluginConnection{account}
			switch scenario {
			case "disabled":
				definition.Installation.Enabled = false
			case "unassembled":
				definition.Assembled = false
			case "admin_only":
				definition.Installation.Terminals = []string{"admin"}
			case "write":
				tool.Effect = "write"
			case "unavailable":
				definition.UnavailableReason = "撤销授权"
			case "unreviewed":
				tool.EffectiveEnabled = false
			case "foreign_account":
				accounts = nil
			case "wrong_plugin":
				account.PluginId = "8"
			case "expired":
				account.ExpiresAt = 100
			case "disconnected":
				account.State = "disconnected"
			}
			selections, err := automaticAppPluginSelections([]*basev1.AiPlugin{definition}, map[string][]*basev1.AiPluginTool{"7": {tool, tool}}, accounts, 100)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "allowed" {
				if len(selections) != 1 || selections[0].PluginId != "7" || selections[0].ConnectionId != "11" {
					t.Fatalf("未保持唯一的确定账号引用：%v", selections)
				}
			} else if len(selections) != 0 || selections == nil {
				t.Fatalf("无效能力必须返回明确的空选择，不可回退为默认工具：%v", selections)
			}
		})
	}
}

// TestAutomaticAppPluginSelectionsLimit 验证超过上限时明确失败，不静默截断账号范围。
func TestAutomaticAppPluginSelectionsLimit(t *testing.T) {
	definitions := make([]*basev1.AiPlugin, 0, 65)
	tools := make(map[string][]*basev1.AiPluginTool)
	for index := range 65 {
		id := strconv.Itoa(index + 1)
		definitions = append(definitions, &basev1.AiPlugin{Id: id, Source: "LOCAL", Enabled: true, Assembled: true, Installation: &basev1.AiPluginInstallation{Enabled: true, Terminals: []string{"app"}}})
		tools[id] = []*basev1.AiPluginTool{{PluginId: id, State: "discovered", Effect: "read", EffectiveEnabled: true}}
	}
	_, err := automaticAppPluginSelections(definitions, tools, nil, 100)
	if err == nil {
		t.Fatal("超过64个插件引用必须拒绝")
	}
}

// TestAutomaticAdminDocumentPluginSelections 验证普通管理端会话自动补齐已审核的文档插件，并优先使用本人账号。
func TestAutomaticAdminDocumentPluginSelections(t *testing.T) {
	for _, scenario := range []string{"allowed", "xberg", "markitdown", "disabled", "unassembled", "app_only", "unavailable", "unreviewed", "wrong_plugin", "expired", "disconnected", "private", "unrelated", "explicit"} {
		t.Run(scenario, func(t *testing.T) {
			definition := &basev1.AiPlugin{Id: "3", Code: "gotenberg", Source: "MCP", Visibility: "system", Enabled: true, Assembled: true, Installation: &basev1.AiPluginInstallation{Enabled: true, Terminals: []string{"admin"}}}
			account := &basev1.AiPluginConnection{Id: "11", PluginId: "3", State: "connected", ExpiresAt: 200, CanManage: true}
			tool := &basev1.AiPluginTool{PluginId: "3", ConnectionId: "11", State: "discovered", Effect: "write", EffectiveEnabled: true}
			selections := []*basev1.AiPluginSelection{{PluginId: "1"}}
			switch scenario {
			case "xberg", "markitdown":
				definition.Code = scenario
				tool.Effect = "read"
			case "disabled":
				definition.Installation.Enabled = false
			case "unassembled":
				definition.Assembled = false
			case "app_only":
				definition.Installation.Terminals = []string{"app"}
			case "unavailable":
				definition.UnavailableReason = "撤销授权"
			case "unreviewed":
				tool.EffectiveEnabled = false
			case "wrong_plugin":
				account.PluginId = "8"
			case "expired":
				account.ExpiresAt = 100
			case "disconnected":
				account.State = "disconnected"
			case "private":
				definition.Visibility = "private"
			case "unrelated":
				definition.Code = "other"
			case "explicit":
				selections = append(selections, &basev1.AiPluginSelection{PluginId: "3", ConnectionId: "99"})
			}
			accounts := []*basev1.AiPluginConnection{account}
			tools := []*basev1.AiPluginTool{tool}
			if scenario == "allowed" {
				accounts = append([]*basev1.AiPluginConnection{{Id: "12", PluginId: "3", State: "connected"}}, accounts...)
				tools = append(tools, &basev1.AiPluginTool{PluginId: "3", ConnectionId: "12", State: "discovered", Effect: "write", EffectiveEnabled: true})
			}
			result, err := automaticAdminDocumentPluginSelections(selections, []*basev1.AiPlugin{definition}, map[string][]*basev1.AiPluginTool{"3": tools}, accounts, 100)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "allowed" || scenario == "xberg" || scenario == "markitdown" {
				if len(result) != 2 || result[1].PluginId != "3" || result[1].ConnectionId != "11" {
					t.Fatalf("应使用已审核的本人文档转换账号：%v", result)
				}
			} else if len(result) != len(selections) || result[len(result)-1].ConnectionId != selections[len(selections)-1].ConnectionId {
				t.Fatalf("无效或已显式选择的能力不应自动补齐：%v", result)
			}
		})
	}
}

// TestPreferredPluginConnection 优先保留可用连接，避免历史失败记录遮蔽成功连接。
func TestPreferredPluginConnection(t *testing.T) {
	rows := []*models.AiPluginConnection{{ID: 2, State: "error"}, {ID: 1, State: "connected"}}
	preferred := preferredPluginConnection(rows)
	if preferred == nil || preferred.ID != 1 {
		t.Fatalf("期望保留已连接记录，得到 %#v", preferred)
	}
}

// TestParseXbergExtractResult 验证结构化结果和文本结果都只读取 Xberg 文档内容字段。
func TestParseXbergExtractResult(t *testing.T) {
	structured := &mcp.CallToolResult{StructuredContent: map[string]any{
		"results": []any{map[string]any{"content": "第一段"}, map[string]any{"content": "第二段"}},
		"summary": map[string]any{"results": 2},
	}}
	text := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"results":[{"content":"文本结果"}],"summary":{"results":1}}`}}}
	for _, test := range []struct {
		name   string
		result *mcp.CallToolResult
		want   string
	}{
		{name: "structured", result: structured, want: "第一段\n\n第二段"},
		{name: "text", result: text, want: "文本结果"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseXbergExtractResult(test.result)
			if err != nil {
				t.Fatalf("解析 Xberg 结果失败: %v", err)
			}
			if got != test.want {
				t.Fatalf("解析结果 = %q，期望 %q", got, test.want)
			}
		})
	}
}

// TestParseXbergExtractResultRejectsInvalid 验证错误、空文本和未知结果结构不会进入 RAG。
func TestParseXbergExtractResultRejectsInvalid(t *testing.T) {
	for _, result := range []*mcp.CallToolResult{
		{IsError: true},
		{StructuredContent: map[string]any{"results": []any{map[string]any{"content": ""}}, "summary": map[string]any{"results": 1}}},
		{StructuredContent: map[string]any{"value": "任意 JSON"}},
	} {
		if _, err := parseXbergExtractResult(result); err == nil {
			t.Fatal("无效 Xberg 结果应被拒绝")
		}
	}
}

// TestPaginateAiPluginTools 验证工具快照分页边界和未分页兼容行为。
func TestPaginateAiPluginTools(t *testing.T) {
	items := []*models.AiPluginTool{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}}
	tests := []struct {
		name     string
		pageNum  int64
		pageSize int64
		want     []int64
	}{
		{name: "first page", pageNum: 1, pageSize: 2, want: []int64{1, 2}},
		{name: "middle page", pageNum: 2, pageSize: 2, want: []int64{3, 4}},
		{name: "last page", pageNum: 3, pageSize: 2, want: []int64{5}},
		{name: "zero page uses first page", pageNum: 0, pageSize: 2, want: []int64{1, 2}},
		{name: "out of range", pageNum: 4, pageSize: 2},
		{name: "zero size keeps all", pageNum: 1, pageSize: 0, want: []int64{1, 2, 3, 4, 5}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := paginateAiPluginTools(items, test.pageNum, test.pageSize)
			if len(got) != len(test.want) {
				t.Fatalf("got %d items, want %d", len(got), len(test.want))
			}
			for index, want := range test.want {
				if got[index].ID != want {
					t.Fatalf("item %d got ID %d, want %d", index, got[index].ID, want)
				}
			}
		})
	}
}

// TestInferMCPToolEffect 根据工具名称和描述推断默认读写效果。
func TestInferMCPToolEffect(t *testing.T) {
	for _, test := range []struct {
		name        string
		description string
		want        string
	}{
		{name: "get_version", description: "Returns the service version", want: "read"},
		{name: "cache_clear", description: "清除远端缓存", want: "write"},
		{name: "convert_to_markdown", description: "将文档转换为 Markdown", want: "write"},
		{name: "list_formats", description: "列出支持的格式", want: "read"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := inferMCPToolEffect(test.name, test.description); got != test.want {
				t.Fatalf("effect = %q, want %q", got, test.want)
			}
		})
	}
}

// TestGotenbergPDFReportCSS 验证统一样式不含远端 css 参数禁止的 Go 模板定界符。
func TestGotenbergPDFReportCSS(t *testing.T) {
	if strings.Contains(gotenbergPDFReportCSS, "{{") {
		t.Fatalf("统一样式包含远端拒绝的双花括号")
	}
}

// TestDecorateGotenbergPdfArguments 验证仅 Gotenberg 的 PDF 转换参数被补齐样式，其余原样透传。
func TestDecorateGotenbergPdfArguments(t *testing.T) {
	const css = gotenbergPDFReportCSS
	for _, test := range []struct {
		name      string
		code      string
		tool      string
		arguments string
		verifier  func(*testing.T, string)
	}{
		{
			name:      "非gotenberg插件原样返回",
			code:      "xberg",
			tool:      "markdown_to_pdf",
			arguments: `{"markdown":"# 报告","css":""}`,
			verifier: func(t *testing.T, got string) {
				if got != `{"markdown":"# 报告","css":""}` {
					t.Fatalf("非 gotenberg 参数被改写: %s", got)
				}
			},
		},
		{
			name:      "非转换工具原样返回",
			code:      "gotenberg",
			tool:      "merge_pdfs",
			arguments: `{"files":[]}`,
			verifier: func(t *testing.T, got string) {
				if got != `{"files":[]}` {
					t.Fatalf("合并工具参数被改写: %s", got)
				}
			},
		},
		{
			name:      "markdown空css填充统一样式",
			code:      "gotenberg",
			tool:      "markdown_to_pdf",
			arguments: `{"markdown":"# 报告","css":""}`,
			verifier: func(t *testing.T, got string) {
				var values map[string]any
				err := json.Unmarshal([]byte(got), &values)
				if err != nil {
					t.Fatalf("改写结果不是合法 JSON: %v", err)
				}
				if values["css"] != css {
					t.Fatalf("空 css 未填充统一样式: %s", got)
				}
			},
		},
		{
			name:      "markdown自带css时基底在前模型在后",
			code:      "gotenberg",
			tool:      "markdown_to_pdf",
			arguments: `{"markdown":"# 报告","css":"table { border: none; }"}`,
			verifier: func(t *testing.T, got string) {
				var values map[string]any
				err := json.Unmarshal([]byte(got), &values)
				if err != nil {
					t.Fatalf("改写结果不是合法 JSON: %v", err)
				}
				merged, _ := values["css"].(string)
				base := strings.Index(merged, css)
				model := strings.Index(merged, "table { border: none; }")
				if base != 0 || model <= base {
					t.Fatalf("样式合并顺序错误: %s", merged)
				}
			},
		},
		{
			name:      "html无样式时并入head",
			code:      "gotenberg",
			tool:      "html_to_pdf",
			arguments: `{"html_content":"<html><head><title>报告</title></head><body><h1>标题</h1></body></html>"}`,
			verifier: func(t *testing.T, got string) {
				var values map[string]any
				err := json.Unmarshal([]byte(got), &values)
				if err != nil {
					t.Fatalf("改写结果不是合法 JSON: %v", err)
				}
				html, _ := values["html_content"].(string)
				if !strings.Contains(html, "<title>报告</title><style>") || !strings.Contains(html, "</style>\n</head>") {
					t.Fatalf("样式未并入 head 末尾: %s", html)
				}
			},
		},
		{
			name:      "html已带style不重复注入",
			code:      "gotenberg",
			tool:      "html_to_pdf",
			arguments: `{"html_content":"<html><head><style>body { color: red; }</style></head><body></body></html>"}`,
			verifier: func(t *testing.T, got string) {
				if got != `{"html_content":"<html><head><style>body { color: red; }</style></head><body></body></html>"}` {
					t.Fatalf("已带样式的内容被改写: %s", got)
				}
			},
		},
		{
			name:      "url路由原样返回",
			code:      "gotenberg",
			tool:      "url_to_pdf",
			arguments: `{"url":"https://example.com"}`,
			verifier: func(t *testing.T, got string) {
				if got != `{"url":"https://example.com"}` {
					t.Fatalf("url_to_pdf 参数被改写: %s", got)
				}
			},
		},
		{
			name:      "非法JSON原样返回",
			code:      "gotenberg",
			tool:      "markdown_to_pdf",
			arguments: `not-json`,
			verifier: func(t *testing.T, got string) {
				if got != `not-json` {
					t.Fatalf("非法 JSON 未原样透传: %s", got)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := decorateGotenbergPdfArguments(test.code, test.tool, test.arguments)
			test.verifier(t, got)
		})
	}
}

// TestInjectPdfStyleNoHead 验证无 head 的 HTML 片段前置注入样式块。
func TestInjectPdfStyleNoHead(t *testing.T) {
	got := injectPdfStyle("<h1>标题</h1>")
	if !strings.HasPrefix(got, "<style>") || !strings.HasSuffix(got, "<h1>标题</h1>") {
		t.Fatalf("片段注入结果错误: %s", got)
	}
}

// TestRestoreGotenbergPDFFilename 验证远端清洗文件名后恢复原始中文展示名。
func TestRestoreGotenbergPDFFilename(t *testing.T) {
	result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"download_url":"http://192.168.60.83:18002/files/abc","filename":"-2026-12-22.pdf","bytes":123}`}}}
	got := restoreGotenbergPDFFilename("gotenberg", "markdown_to_pdf", `{"filename":"用户岗位分布报告-2026-12-22.pdf"}`, result)
	text := got.Content[0].(*mcp.TextContent).Text
	var payload struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Filename != "用户岗位分布报告-2026-12-22.pdf" {
		t.Fatalf("文件名 = %q", payload.Filename)
	}
}

// TestRestoreGotenbergPDFFilenameUsesTitle 验证未显式指定文件名时使用标题恢复展示名。
func TestRestoreGotenbergPDFFilenameUsesTitle(t *testing.T) {
	result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"download_url":"http://192.168.60.83:18002/files/abc","filename":"document.pdf"}`}}}
	got := restoreGotenbergPDFFilename("gotenberg", "markdown_to_pdf", `{"title":"岗位报告"}`, result)
	text := got.Content[0].(*mcp.TextContent).Text
	var payload struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Filename != "岗位报告.pdf" {
		t.Fatalf("文件名 = %q", payload.Filename)
	}
}

// TestRestoreGotenbergPDFFilenameHTML 验证 HTML 转 PDF 同样恢复原始中文展示名。
func TestRestoreGotenbergPDFFilenameHTML(t *testing.T) {
	result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"download_url":"http://192.168.60.83:18002/files/abc","filename":"-2026-12-22.pdf"}`}}}
	got := restoreGotenbergPDFFilename("gotenberg", "html_to_pdf", `{"filename":"用户岗位分布报告-2026-12-22.pdf","html_content":"<h1>报告</h1>"}`, result)
	text := got.Content[0].(*mcp.TextContent).Text
	var payload struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Filename != "用户岗位分布报告-2026-12-22.pdf" {
		t.Fatalf("文件名 = %q", payload.Filename)
	}
}
