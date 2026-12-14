package biz

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
)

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
