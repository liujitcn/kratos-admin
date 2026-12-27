package report

import (
	"strings"
	"testing"
)

const example = `{"title":"支出分析","datasets":[{"id":"cost","columns":[{"name":"类别"},{"name":"本月","digits":2,"unit":"元","total":"0.30"},{"name":"上月","digits":2,"unit":"元"}],"rows":[["A","0.10","0"],["B","0.20","0.16"]]}],"sections":[{"title":"成本","blocks":[{"type":"chart","title":"费用","dataset":"cost","chart":"donut"},{"type":"table","dataset":"cost","previous":"上月","share":true},{"type":"insight","text":"<b>提示</b>"}]}]}`

// TestReportValidation 核对缺失数据、非法列和截断时的处理方式。
func TestReportValidation(t *testing.T) {
	for _, tc := range []struct{ from, to, want string }{
		{`"total":"0.30"`, `"total":"0.31"`, "合计不符"},
		{`"id":"cost"`, `"id":"cost","truncated":true`, "数据未取全"},
		{`"0.20"`, `null`, "分项缺失"},
		{`"donut"`, `"waterfall"`, "核平"},
		{`"unit":"元"`, `"unit":"人"`, ""},
		{`"dataset":"cost"`, `"dataset":"other"`, ""},
		{`"A","0.10"`, `"A"`, ""},
		{`"0.10"`, `"1e9999"`, ""},
		{`"title":"成本"`, `"title":"成本","html":"外部模板"`, ""},
	} {
		html, _, err := Render(strings.Replace(example, tc.from, tc.to, 1))
		if tc.want == "" {
			if err == nil {
				t.Errorf("误接受 %s", tc.to)
			}
			continue
		}
		if err != nil || !strings.Contains(html, tc.want) || !strings.Contains(html, "<table>") || strings.Contains(html, "<svg") {
			t.Errorf("未按预期降级 %s: %v", tc.want, err)
		}
	}
}

// TestReportPrintedLabels 确认被省略的长标签在打印明细中可见，且不会重复输出已有的短标签图表。
func TestReportPrintedLabels(t *testing.T) {
	const label = "跨区域公共文化服务中心联合出版项目第十七分部"
	input := strings.Replace(example, `"A"`, `"`+label+`"`, 1)
	html, _, err := Render(input)
	if err != nil || !strings.Contains(html, "…") || strings.Count(html, "<td>"+label+"</td>") != 2 {
		t.Fatalf("长标签未在图下保留完整明细: %v", err)
	}
	html, _, err = Render(example)
	if err != nil || strings.Count(html, "<table>") != 1 {
		t.Fatalf("短标签图表不应附加多余明细: %v", err)
	}
}

// TestReportShareRounding 验证环形图与表格按十进制原值处理恰好半分位的占比。
func TestReportShareRounding(t *testing.T) {
	input := strings.NewReplacer(`"0.10"`, `"201"`, `"0.20"`, `"19799"`, `"0.30"`, `"20000"`).Replace(example)
	html, _, err := Render(input)
	if err != nil || !strings.Contains(html, ">1.01%</text>") || !strings.Contains(html, `width:1.01%`) {
		t.Fatalf("图例或表格对 1.005%% 的舍入有误: %v", err)
	}
}

// TestReportRender 验证共享数据集、派生列和正文转义。
func TestReportRender(t *testing.T) {
	html, name, err := Render(example)
	if err != nil || name != "支出分析.pdf" {
		t.Fatalf("报告生成失败：%s %v", name, err)
	}
	for _, want := range []string{"<svg", "<thead>", "差额", "0.04", "25.00%", "width:33.33%", "66.67%", "—", "&lt;b&gt;", "table-header-group"} {
		if !strings.Contains(html, want) {
			t.Errorf("未找到 %q", want)
		}
	}
}
