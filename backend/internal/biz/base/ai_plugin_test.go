package biz

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/plugin"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/report"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/securityconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data"
	gendata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/agent"
	"github.com/liujitcn/kratos-kit/oss/local"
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

const gotenbergTestPDF = "%PDF-1.4 test"
const gotenbergTestSchema = `{"type":"object","properties":{"html_content":{"type":"string"},"filename":{"type":"string"}},"required":["html_content"],"additionalProperties":false}`
const gotenbergTestInput = `{"title":"日报","sections":[{"title":"分析","blocks":[{"type":"text","text":"业务数据"}]}]}`

// TestGotenbergReportTool 验证报告沿用原账号和审批策略，且渲染参数符合远端契约。
func TestGotenbergReportTool(t *testing.T) {
	ref := dto.AiPluginResolvedTool{Name: "mcp_one", Plugin: &models.AiPlugin{Source: "MCP", Code: "gotenberg"}, Snapshot: &models.AiPluginTool{SourceName: "html_to_pdf", InputSchema: gotenbergTestSchema}, Policy: &models.AiPluginToolPolicy{Allowed: 1, Effect: "write"}, Connection: &models.AiPluginConnection{ID: 1}}
	tool, ok := deriveGotenbergReportTool(ref)
	if !ok || !tool.ReportPDF || tool.Snapshot != ref.Snapshot || tool.Connection != ref.Connection || tool.Policy != ref.Policy || tool.Name == ref.Name || tool.Revision == ref.Revision {
		t.Fatal("报告没有绑定独立工具名和原始授权")
	}
	ref.Name = "mcp_two"
	var other dto.AiPluginResolvedTool
	other, ok = deriveGotenbergReportTool(ref)
	if !ok || other.Name == tool.Name {
		t.Fatal("不同连接的工具名重复")
	}
	err := report.Validate(gotenbergTestInput)
	if err != nil {
		t.Fatal(err)
	}
	var args string
	args, err = renderGotenbergReportArguments(gotenbergTestInput, gotenbergTestSchema)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	err = json.Unmarshal([]byte(args), &values)
	if err != nil || values["filename"] != "日报.pdf" || !strings.Contains(values["html_content"], "业务数据") {
		t.Fatalf("远端参数错误: %v", err)
	}
	ref.Snapshot.InputSchema = strings.Replace(gotenbergTestSchema, `"required":["html_content"]`, `"required":["html_content","extra"]`, 1)
	if _, ok = deriveGotenbergReportTool(ref); ok {
		t.Fatal("远端要求额外必填参数时不应派生报告工具")
	}
	ref.Snapshot.InputSchema = strings.Replace(gotenbergTestSchema, `"html_content":{"type":"string"}`, `"html_content":{"type":"string","maxLength":100}`, 1)
	if _, err = renderGotenbergReportArguments(gotenbergTestInput, ref.Snapshot.InputSchema); err == nil {
		t.Fatal("渲染后的网页超过远端长度限制时应停止调用")
	}
}

// TestGotenbergReportMCP 验证结构化报告须先审批，确认后仅转换一次并转存一份中文附件。
func TestGotenbergReportMCP(t *testing.T) {
	previous := securityconfig.Current()
	t.Cleanup(func() { securityconfig.Set(previous) })
	config := securityconfig.Default()
	config.AIAllowedCIDRs = []string{"127.0.0.1/32"}
	securityconfig.Set(config)
	for _, decision := range []string{"拒绝", "撤销授权", "确认"} {
		t.Run(decision, func(t *testing.T) {
			var conversions, downloads atomic.Int32
			files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				downloads.Add(1)
				if r.URL.RequestURI() != "/files/report?sig=test" {
					t.Errorf("临时链接错误: %s", r.URL)
				}
				if _, err := w.Write([]byte(gotenbergTestPDF)); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(files.Close)
			url := files.URL + "/files/report?sig=test"
			client := newGotenbergMCPClient(t, url, &conversions)
			c, ctx, ref := newGotenbergReportPool(t, client)
			c.OSS = local.NewOSS(t.TempDir())
			checkpoints, err := data.NewAiCheckPointStore(c.aiApprovalRepo)
			if err != nil {
				t.Fatal(err)
			}
			run := &models.AiToolApproval{ID: 301, TenantID: 7, UserID: 3, SessionID: 101, MessageID: 201, ApprovalID: decision, Status: aiRunRunning, ExpiresAt: time.Now().Add(time.Minute), CheckpointData: []byte{}}
			err = c.aiApprovalRepo.Create(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			model := &approvalTestModel{toolName: ref.Name, arguments: gotenbergTestInput}
			runtime := agent.NewRuntime(agent.RuntimeConfig{Client: &agent.AssistantClient{AgenticModel: model, ContextWindow: 32768, MaxOutputTokens: 1024, DisableStreaming: true}, CheckPointStore: checkpoints})
			input := agent.RuntimeInput{CheckPointID: "301", Terminal: "admin", Content: "生成日报"}
			var reply *agent.Response
			reply, err = runtime.Run(ctx, input)
			if err != nil || reply.Pending == nil || len(reply.Pending.Calls) != 1 || conversions.Load() != 0 {
				t.Fatalf("审批前应冻结一次调用且未转换: %v %+v", err, reply)
			}
			pending := reply.Pending
			if call := pending.Calls[0]; call.Name != ref.Name || call.Arguments != gotenbergTestInput {
				t.Fatalf("审批未冻结结构化原参: %+v", call)
			}
			if decision == "撤销授权" {
				policy := c.aiPluginCase.policyRepo.Query(ctx).AiPluginToolPolicy
				if _, err = policy.WithContext(ctx).Where(policy.ID.Eq(ref.Policy.ID)).UpdateSimple(policy.Allowed.Value(0)); err != nil {
					t.Fatal(err)
				}
			}
			reply, err = runtime.Resume(ctx, input.CheckPointID, pending.State, pending.Calls, decision != "拒绝")
			if decision != "确认" {
				if (err != nil) != (decision == "撤销授权") || conversions.Load() != 0 || downloads.Load() != 0 {
					t.Fatalf("拒绝或撤销后不应执行: %v 转换=%d 下载=%d", err, conversions.Load(), downloads.Load())
				}
				return
			}
			if err != nil || conversions.Load() != 1 || len(reply.Tools) != 1 || reply.Tools[0].Name != ref.Name {
				t.Fatalf("审批后应仅调用一次 html_to_pdf: %v 转换=%d %+v", err, conversions.Load(), reply)
			}
			var parts []schema.ToolOutputPart
			err = json.Unmarshal([]byte(reply.Tools[0].Output), &parts)
			if err != nil || len(parts) != 2 {
				t.Fatalf("应保留结构化和文本两类结果: %v %+v", err, reply.Tools)
			}
			for _, part := range parts {
				var result map[string]any
				err = json.Unmarshal([]byte(part.Text), &result)
				if err != nil || result["filename"] != "日报.pdf" || result["download_url"] != url || result["bytes"] != float64(len(gotenbergTestPDF)) || result["expires_at"] != "2030-01-01T00:00:00Z" {
					t.Fatalf("文件名或原始元数据错误: %v %s", err, part.Text)
				}
			}
			reply.Content = "下载：" + url
			c.persistGeneratedToolFiles(ctx, 7, reply, nil)
			if downloads.Load() != 1 || len(reply.Attachments) != 1 {
				t.Fatalf("同一链接应只转存一次: 下载=%d 附件=%+v", downloads.Load(), reply.Attachments)
			}
			file := reply.Attachments[0]
			if file.Name != "日报.pdf" || file.MimeType != "application/pdf" || !strings.HasPrefix(file.Url, "/data/ai/generated/") || reply.Content != "下载："+file.Url {
				t.Fatalf("附件或持久链接错误: %+v %s", file, reply.Content)
			}
			var stored []byte
			stored, err = c.OSS.GetFileByte(strings.TrimPrefix(file.Url, "/data/"))
			if err != nil || string(stored) != gotenbergTestPDF {
				t.Fatalf("转存内容错误: %q %v", stored, err)
			}
			var page *basev1.PageAiFileResponse
			page, err = c.aiFileCase.PageAiFile(ctx, &basev1.PageAiFileRequest{PageNum: 1, PageSize: 10})
			if err != nil || page.Total != 1 || page.Files[0].FileName != file.Name || page.Files[0].SourceType != aiFileSourceGenerated {
				t.Fatalf("生成文件登记错误: %v %+v", err, page)
			}
		})
	}
}

// newGotenbergReportPool 在独立内存库建立两个账号的工具快照，验证授权前后派生范围。
func newGotenbergReportPool(t *testing.T, client *mcp.ClientSession) (*AiMessageCase, context.Context, dto.AiPluginResolvedTool) {
	t.Helper()
	c, ctx, _, _ := newAiEventTestCase(t, &models.AiPlugin{}, &models.AiPluginInstallation{}, &models.AiPluginConnection{}, &models.AiPluginTool{}, &models.AiPluginToolPolicy{})
	store := c.tx.(*gendata.Data)
	plugins := NewAiPluginCase(c.BaseCase, store, gendata.NewAiPluginRepository(store), gendata.NewAiPluginInstallationRepository(store), gendata.NewAiPluginToolRepository(store), gendata.NewAiPluginToolPolicyRepository(store), gendata.NewAiPluginConnectionRepository(store), nil, nil, nil)
	c.aiPluginCase = plugins
	hash, err := plugin.ContractHash("html_to_pdf", "转换", gotenbergTestSchema)
	if err != nil {
		t.Fatal(err)
	}
	if err = plugins.Create(ctx, &models.AiPlugin{ID: 5, TenantID: 7, Code: "gotenberg", Source: "MCP", Visibility: "system", Enabled: 1}); err != nil {
		t.Fatal(err)
	}
	if err = plugins.installationRepo.Create(ctx, &models.AiPluginInstallation{ID: 6, TenantID: 7, PluginID: 5, Enabled: 1, Terminals: "admin,app"}); err != nil {
		t.Fatal(err)
	}
	var selections []*basev1.AiPluginSelection
	for _, id := range []int64{11, 12} {
		scope := strconv.FormatInt(id, 10)
		selections = append(selections, &basev1.AiPluginSelection{PluginId: "5", ConnectionId: scope})
		if err = plugins.connectionRepo.Create(ctx, &models.AiPluginConnection{ID: id, InstallationID: 6, PluginID: 5, TenantID: 7, OwnerUserID: 3, State: "connected", AuthType: "none"}); err != nil {
			t.Fatal(err)
		}
		if err = plugins.toolRepo.Create(ctx, &models.AiPluginTool{ID: id, PluginID: 5, DiscoveryScope: scope, SourceName: "html_to_pdf", Description: "转换", InputSchema: gotenbergTestSchema, ContractHash: hash, State: "discovered"}); err != nil {
			t.Fatal(err)
		}
	}
	var pool agent.ToolPool
	pool, err = plugins.ResolveToolPool(ctx, "admin", selections)
	if err != nil || len(pool.Tools) != 0 {
		t.Fatalf("未授权时工具应不可见: %v %+v", err, pool.Tools)
	}
	if err = plugins.policyRepo.Create(ctx, &models.AiPluginToolPolicy{ID: 8, InstallationID: 6, ToolKey: "html_to_pdf", ContractHash: hash, Effect: "write", Allowed: 1}); err != nil {
		t.Fatal(err)
	}
	pool, err = plugins.ResolveToolPool(ctx, "admin", selections)
	if err != nil || len(pool.Tools) != 4 {
		t.Fatalf("两个账号应各有原始和派生工具: %v %+v", err, pool.Tools)
	}
	var refs []dto.AiPluginResolvedTool
	refs, err = plugins.resolveToolRefs(ctx, "admin", selections)
	if err != nil || len(refs) != 4 || !refs[1].ReportPDF || !refs[3].ReportPDF || refs[1].Connection.ID != 11 || refs[3].Connection.ID != 12 || refs[1].Name == refs[3].Name {
		t.Fatalf("派生工具未绑定独立账号: %v %+v", err, refs)
	}
	ref := refs[3]
	remote := pool.Tools[3].(*plugin.RemoteTool)
	if remote.Name != ref.Name || remote.InputSchema != report.Schema || remote.Description != report.Description {
		t.Fatal("报告工具未发布结构化契约")
	}
	// 仅替换远端连接，审批、调用参数转换和返回结果处理沿用生产实现。
	remote.Invoke = func(ctx context.Context, arguments string) (*mcp.CallToolResult, error) {
		return callResolvedMCPTool(ctx, client, ref, arguments)
	}
	return c, agent.ContextWithToolPool(ctx, pool), ref
}

// newGotenbergMCPClient 用 SDK 内存会话接收真实工具请求，模拟远端清洗中文文件名。
func newGotenbergMCPClient(t *testing.T, url string, conversions *atomic.Int32) *mcp.ClientSession {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "gotenberg", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "html_to_pdf", InputSchema: json.RawMessage(gotenbergTestSchema)}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		conversions.Add(1)
		var args map[string]string
		err := json.Unmarshal(req.Params.Arguments, &args)
		if err != nil || req.Params.Name != "html_to_pdf" || len(args) != 2 || args["filename"] != "日报.pdf" || !strings.Contains(args["html_content"], "业务数据") {
			t.Errorf("远端应只收到渲染后的 HTML 和中文文件名: %v %s", err, req.Params.Name)
		}
		result := map[string]any{"download_url": url, "filename": "report.pdf", "bytes": len(gotenbergTestPDF), "expires_at": "2030-01-01T00:00:00Z"}
		var raw []byte
		raw, err = json.Marshal(result)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{StructuredContent: result, Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
	})
	st, ct := mcp.NewInMemoryTransports()
	remote, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := remote.Close(); err != nil {
			t.Error(err)
		}
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	var session *mcp.ClientSession
	session, err = client.Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	return session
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
