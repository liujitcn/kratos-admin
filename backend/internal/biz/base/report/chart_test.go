package report

import (
	"math/big"
	"strings"
	"testing"
)

// TestChartSVGTypes 验证六种受控图表的比例、方向及图例。
func TestChartSVGTypes(t *testing.T) {
	labels := []string{"一月", "二月", "三月", "四月"}
	values := []*big.Rat{decimal("10"), decimal("-5"), decimal("8"), decimal("0")}
	for _, tc := range []struct {
		kind   string
		values []*big.Rat
		want   []string
	}{
		{"line", values, []string{"<polyline", `cy="33.00"`, `cy="211.00"`}},
		{"bar", values, []string{`height="118.67"`, `height="59.33"`, chartColorRed}},
		{"horizontal_bar", values, []string{`width="235.33"`, `width="117.67"`}},
		{"diverging_bar", values, []string{`width="176.50"`, `width="88.25"`, chartColorTeal, chartColorRed}},
		{"donut", []*big.Rat{decimal("1"), decimal("3"), decimal("0"), decimal("0")}, []string{"25.00%", "75.00%", `stroke-dasharray="25.00000000 75.00000000"`}},
		{"waterfall", []*big.Rat{decimal("100"), decimal("20"), decimal("-10"), decimal("110")}, []string{chartColorTeal, chartColorRed, `height="29.67"`, `height="14.83"`}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			got, err := chartSVG(tc.kind, labels, tc.values, 2)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range append(tc.want, `viewBox="0 0 690 `) {
				if !strings.Contains(string(got), want) {
					t.Errorf("图形缺少 %q: %s", want, got)
				}
			}
		})
	}
}

// TestChartSVGValidation 验证长度、类型和不适合绘制的数据会被拒绝。
func TestChartSVGValidation(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		n      int
		values []*big.Rat
	}{
		{"pie", 1, []*big.Rat{decimal("1")}},
		{"bar", 1, []*big.Rat{decimal("1"), decimal("2")}},
		{"line", 1, []*big.Rat{decimal("1")}},
		{"bar", chartMaxPoints + 1, make([]*big.Rat, chartMaxPoints+1)},
		{"waterfall", 2, []*big.Rat{decimal("1"), decimal("2")}},
		{"donut", 2, []*big.Rat{decimal("1"), decimal("-1")}},
		{"donut", 2, []*big.Rat{decimal("0"), decimal("0")}},
		{"bar", 1, []*big.Rat{decimal("10000000000000")}},
	} {
		_, err := chartSVG(tc.kind, make([]string, tc.n), tc.values, 0)
		if err == nil {
			t.Errorf("%s 非法图表输入未返回错误", tc.kind)
		}
	}
}

// TestChartSVGEscapesDynamicText 验证动态标签不能插入脚本，打印时能找到长标签原文。
func TestChartSVGEscapesDynamicText(t *testing.T) {
	label := `<script>alert("x")</script>这是一个很长的中文维度标签`
	got, err := chartSVG("bar", []string{label}, []*big.Rat{decimal("12")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	output := string(got)
	if strings.Contains(output, `<script>`) || !strings.Contains(output, `&lt;script&gt;`) || !strings.Contains(output, "…") {
		t.Fatalf("动态文本未按预期转义或截断: %s", output)
	}
}
