package report

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/plugin"
)

// Description 引导模型使用紧凑数据而非手写网页。
const Description = `生成图文分析报告 PDF。经营日报、周报、月报和数据分析优先用本工具。仅用已获授权的真实查询结果，先列核心指标，再按需求组织趋势、构成、明细、结论与行动。图表和表格可引用同一个 dataset；例：datasets=[{"id":"a","columns":[{"name":"项目"},{"name":"实付","digits":2,"unit":"元"}],"rows":[["甲","12.50"],["乙","7.50"]]}]，sections=[{"title":"项目收入","blocks":[{"type":"chart","chart":"horizontal_bar","dataset":"a"},{"type":"table","dataset":"a","share":true}]}]。缺失不填零，不可按样本推断总体，不混合不同统计口径。不要传 HTML 或脚本。`

// Schema 为模型和服务端校验共用的报告参数契约。
//
//go:embed schema.json
var Schema string

//go:embed report.html
var layout string

var page = template.Must(template.New("report").Funcs(template.FuncMap{"inc": func(i int) int { return i + 1 }}).Option("missingkey=error").Parse(layout))
var number = regexp.MustCompile(`^-?[0-9]{1,18}(\.[0-9]{1,12})?$`)

// Validate 在审批之前校验结构、数据类型、引用和展开规模。
func Validate(arguments string) error {
	_, err := prepare(arguments, false)
	return err
}

// Render 仅将经过校验的数据和本地绘制的图形交给内置模板。
func Render(arguments string) (string, string, error) {
	doc, err := prepare(arguments, true)
	if err != nil {
		return "", "", err
	}
	var out strings.Builder
	err = page.Execute(&out, doc)
	if err != nil {
		return "", "", fmt.Errorf("渲染报告失败: %w", err)
	}
	return out.String(), doc.Filename, nil
}

// prepare 保留原始审批参数，不让调用者传入已渲染的模板片段。
func prepare(arguments string, render bool) (*dto.Report, error) {
	err := plugin.ValidateArguments(Schema, arguments)
	if err != nil {
		return nil, fmt.Errorf("报告参数不符合契约: %w", err)
	}
	var doc dto.Report
	err = json.Unmarshal([]byte(arguments), &doc)
	if err != nil {
		return nil, fmt.Errorf("解析报告失败: %w", err)
	}
	if doc.Filename == "" {
		doc.Filename = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || strings.ContainsRune(`\/:*?"<>|`, r) {
				return '_'
			}
			return r
		}, doc.Title)
	}
	if strings.ContainsAny(doc.Filename, `\/:*?"<>|`) || strings.IndexFunc(doc.Filename, unicode.IsControl) >= 0 || strings.Trim(doc.Filename, ". ") == "" {
		return nil, fmt.Errorf("报告文件名不能包含路径或无效字符")
	}
	if !strings.HasSuffix(strings.ToLower(doc.Filename), ".pdf") {
		doc.Filename += ".pdf"
	}
	sets := make(map[string]*dto.ReportDataset, len(doc.Datasets))
	for i := range doc.Datasets {
		set := &doc.Datasets[i]
		if sets[set.ID] != nil {
			return nil, fmt.Errorf("数据集 %s 重复", set.ID)
		}
		err = validateDataset(set)
		if err != nil {
			return nil, fmt.Errorf("数据集 %s: %w", set.ID, err)
		}
		sets[set.ID] = set
	}
	// 限制重复引用大表产生的模板展开量，实际提交时还需校验远端参数大小。
	remaining := 4000
	for _, section := range doc.Sections {
		for i := range section.Blocks {
			block := &section.Blocks[i]
			set := sets[block.Dataset]
			if set != nil {
				remaining -= len(set.Rows) * len(set.Columns)
				if remaining < 0 {
					return nil, fmt.Errorf("报告数据超过4000个单元格，请拆分报告")
				}
			}
			err = prepareBlock(block, set, render)
			if err != nil {
				return nil, fmt.Errorf("%s 第%d项: %w", section.Title, i+1, err)
			}
		}
	}
	return &doc, nil
}

// validateDataset 按列约束值域；只接受有界的十进制数，避免指数展开和浮点舍入。
func validateDataset(set *dto.ReportDataset) error {
	names := make(map[string]bool)
	for _, col := range set.Columns {
		if names[col.Name] {
			return fmt.Errorf("列名 %s 重复", col.Name)
		}
		names[col.Name] = true
		if col.Digits == nil && (col.Unit != "" || col.Total != nil) {
			return fmt.Errorf("列 %s 未指定数值精度 digits", col.Name)
		}
		if col.Total != nil && !number.MatchString(*col.Total) {
			return fmt.Errorf("列 %s 合计无效", col.Name)
		}
	}
	for i, row := range set.Rows {
		if len(row) != len(set.Columns) {
			return fmt.Errorf("第%d行与列数不一致", i+1)
		}
		for j, raw := range row {
			if set.Columns[j].Digits != nil && raw != nil && !number.MatchString(*raw) {
				return fmt.Errorf("第%d行 %s 应为十进制数或 null", i+1, set.Columns[j].Name)
			}
		}
	}
	return nil
}

// prepareBlock 校验各组件的组合条件，图形不适用时保留可复核的原表。
func prepareBlock(b *dto.ReportBlock, set *dto.ReportDataset, render bool) error {
	if (b.Chart != "") != (b.Type == "chart") || (b.Share || b.Previous != "") && b.Type != "table" || b.Value != "" && b.Type != "chart" && b.Type != "table" {
		return fmt.Errorf("图表或计算参数与组件类型不匹配")
	}
	switch b.Type {
	case "text", "insight", "alert", "note":
		if b.Text == "" || b.Dataset != "" {
			return fmt.Errorf("文字组件只需正文，不引用数据集")
		}
		return nil
	}
	if set == nil {
		return fmt.Errorf("缺少有效的数据集引用")
	}
	if b.Type == "kpi" {
		if len(set.Rows) > 2 || slices.ContainsFunc(set.Columns, func(c dto.ReportColumn) bool { return c.Digits == nil }) {
			return fmt.Errorf("指标卡只接受数值列，首行本期，次行上期")
		}
	}
	value, previous := 1, -1
	if b.Value != "" {
		value = slices.IndexFunc(set.Columns, func(c dto.ReportColumn) bool { return c.Name == b.Value })
	}
	if b.Type == "chart" || b.Value != "" || b.Share || b.Previous != "" {
		if value < 0 || value >= len(set.Columns) || set.Columns[value].Digits == nil || b.Type == "chart" && value == 0 {
			return fmt.Errorf("请指定有效的数值列，图表首列仅作标签")
		}
		b.Unit = set.Columns[value].Unit
	}
	if b.Previous != "" {
		previous = slices.IndexFunc(set.Columns, func(c dto.ReportColumn) bool { return c.Name == b.Previous })
		if previous < 0 || previous == value || set.Columns[previous].Digits == nil || set.Columns[previous].Unit != b.Unit {
			return fmt.Errorf("上期列必须是另一列同单位数值")
		}
	}
	columns := len(set.Columns)
	if previous >= 0 {
		columns += 2
	}
	if b.Share {
		columns++
	}
	if columns > 8 {
		return fmt.Errorf("表格含计算列不能超过8列，请拆分")
	}
	if !render {
		return nil
	}
	if len(set.Rows) == 0 {
		b.Warning = "未返回数据，无法进行比较。"
		return nil
	}
	if set.Truncated {
		b.Warning = "数据未取全，仅列出已返回的样本，不计算总体占比或排名。"
	}
	for j, col := range set.Columns {
		header := col.Name
		if col.Unit != "" {
			header += "（" + col.Unit + "）"
		}
		b.Headers = append(b.Headers, header)
		if col.Total != nil && !set.Truncated {
			sum := new(big.Rat)
			complete := true
			for _, row := range set.Rows {
				if row[j] == nil {
					complete = false
					break
				}
				sum.Add(sum, decimal(*row[j]))
			}
			if !complete || sum.Cmp(decimal(*col.Total)) != 0 {
				b.Warning = col.Name + "分项缺失或与合计不符，请核对原始数据。"
			}
		}
	}
	for _, row := range set.Rows {
		cells := make([]dto.ReportCell, len(row))
		for j, raw := range row {
			cells[j].Numeric = set.Columns[j].Digits != nil
			switch {
			case raw == nil:
				cells[j].Text = "—"
			case cells[j].Numeric:
				cells[j].Text = decimal(*raw).FloatString(*set.Columns[j].Digits)
			default:
				cells[j].Text = *raw
			}
		}
		if previous >= 0 {
			cells = append(cells, comparison(row[value], row[previous], *set.Columns[value].Digits)...)
		}
		b.Cells = append(b.Cells, cells)
	}
	if previous >= 0 {
		b.Headers = append(b.Headers, "差额", "环比")
	}
	if b.Type == "kpi" && len(set.Rows) == 2 {
		for j, col := range set.Columns {
			b.Cells[1][j] = comparison(set.Rows[0][j], set.Rows[1][j], *col.Digits)[1]
		}
	}
	if b.Warning == "" && (b.Type == "chart" || b.Share) {
		plot(b, set, value)
	}
	return nil
}

// decimal 将已通过数值格式校验的十进制原值精确转换为有理数。
func decimal(s string) *big.Rat {
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("报告数值未经校验")
	}
	return v
}

// comparison 只有两期原值都存在时才计算差额，上期为零时不计算环比。
func comparison(current, previous *string, digits int) []dto.ReportCell {
	cells := []dto.ReportCell{{Text: "—", Numeric: true}, {Text: "—", Numeric: true}}
	if current == nil || previous == nil {
		return cells
	}
	base := decimal(*previous)
	diff := new(big.Rat).Sub(decimal(*current), base)
	cells[0].Text = diff.FloatString(digits)
	if base.Sign() != 0 {
		cells[1].Text = diff.Quo(diff, base).Mul(diff, big.NewRat(100, 1)).FloatString(2) + "%"
	}
	return cells
}

// plot 按完整数据计算占比和瀑布图平衡，只有绘制坐标时使用浮点数。
func plot(b *dto.ReportBlock, set *dto.ReportDataset, value int) {
	labels := make([]string, len(set.Rows))
	values := make([]*big.Rat, len(set.Rows))
	sum := new(big.Rat)
	for i, row := range set.Rows {
		if row[value] == nil || b.Type == "chart" && (row[0] == nil || *row[0] == "") {
			b.Warning = "标签或数值缺失，仅列出原始数据。"
			return
		}
		v := decimal(*row[value])
		if (b.Share || b.Chart == "donut") && v.Sign() < 0 {
			b.Warning = "含负数，不计算构成占比。"
			return
		}
		if b.Chart == "waterfall" && i == len(set.Rows)-1 {
			if i < 2 || sum.Cmp(v) != 0 {
				b.Warning = "期初和各项增减未能与期末核平，请核对明细及舍入差异。"
				return
			}
		}
		sum.Add(sum, v)
		labels[i] = b.Cells[i][0].Text
		values[i] = v
	}
	if b.Share || b.Chart == "donut" {
		if sum.Sign() == 0 {
			b.Warning = "合计为零，不计算构成占比。"
			return
		}
	}
	if b.Share {
		b.Headers = append(b.Headers, "占比")
		for i, v := range values {
			pct := percentage(v, sum).FloatString(2)
			b.Cells[i] = append(b.Cells[i], dto.ReportCell{Text: pct + "%", Percent: pct, Numeric: true})
		}
		return
	}
	var err error
	b.Graphic, err = chartSVG(b.Chart, labels, values, *set.Columns[value].Digits)
	if err != nil {
		b.Warning = err.Error() + "，改用明细表展示。"
		return
	}
	// PDF 不支持悬停查看 SVG 标题，长标签和抽样标注的序列需附完整明细。
	limit := chartLabelLimit(b.Chart, len(labels))
	b.ShowDetails = len(labels) > 8 && (b.Chart == "line" || b.Chart == "bar" || b.Chart == "waterfall") || slices.ContainsFunc(labels, func(label string) bool {
		return len([]rune(label)) > limit
	})
}

// percentage 让图例和表格用相同的原值计算百分比，仅在展示时舍入。
func percentage(part, total *big.Rat) *big.Rat {
	pct := new(big.Rat).Quo(part, total)
	return pct.Mul(pct, big.NewRat(100, 1))
}
