package report

import (
	"fmt"
	"html/template"
	"math"
	"math/big"
	"slices"
	"strings"
)

const (
	chartMaxPoints = 18
	chartColorBlue = "#1156b3"
	chartColorRed  = "#b03932"
	chartColorTeal = "#007569"
)

// chartSVG 只在绘图时转换坐标，标签和图例保留原始数据的精度。
func chartSVG(kind string, labels []string, raw []*big.Rat, digits int) (template.HTML, error) {
	n := len(raw)
	if n == 0 || n != len(labels) {
		return "", fmt.Errorf("图表数据不完整")
	}
	limit, height := chartMaxPoints, 270
	switch kind {
	case "line":
		if n < 2 {
			return "", fmt.Errorf("趋势图至少需要两个点")
		}
		limit = 31
	case "horizontal_bar", "diverging_bar":
		height = 16 + n*34
	case "donut":
		limit, height = 10, max(225, n*26+18)
	case "waterfall":
		if n < 3 {
			return "", fmt.Errorf("瀑布图缺少增减项")
		}
	case "bar":
	default:
		return "", fmt.Errorf("未知图表类型")
	}
	if n > limit {
		return "", fmt.Errorf("数据点超过可打印上限")
	}
	values := make([]float64, n)
	display := make([]string, n)
	for i, v := range raw {
		values[i], _ = v.Float64()
		display[i] = v.FloatString(digits)
		if len(display[i]) > 13 {
			return "", fmt.Errorf("数值超出可打印范围")
		}
	}
	var svg strings.Builder
	fmt.Fprintf(&svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 690 %d" role="img" font-size="14" font-family="Arial, 'PingFang SC', 'Microsoft YaHei', sans-serif" fill="#102d4d"><title>数据图表</title>`, height)
	switch kind {
	case "donut":
		err := drawDonut(&svg, labels, raw, display, height, digits)
		if err != nil {
			return "", err
		}
	case "horizontal_bar", "diverging_bar":
		drawRows(&svg, kind, labels, values, display)
	default:
		drawSeries(&svg, kind, labels, values, display)
	}
	svg.WriteString(`</svg>`)
	return template.HTML(svg.String()), nil
}

// chartLabelLimit 根据图例和坐标轴可用宽度限制标签长度，打印明细使用相同的判断。
func chartLabelLimit(kind string, n int) int {
	switch kind {
	case "horizontal_bar", "diverging_bar":
		return 14
	case "donut":
		return 12
	}
	if n > 8 {
		return 6
	}
	return min(10, 658/n/16)
}

// drawSeries 统一折线、柱状和瀑布图的横轴中心及数值比例。
func drawSeries(svg *strings.Builder, kind string, labels []string, values []float64, display []string) {
	n := len(values)
	starts := make([]float64, n)
	ends := slices.Clone(values)
	if kind == "waterfall" {
		for i := 1; i < n-1; i++ {
			starts[i] = ends[i-1]
			ends[i] += starts[i]
		}
	}
	lo, hi := min(0, slices.Min(ends)), max(0, slices.Max(ends))
	if hi == lo {
		hi = 1
	}
	y := func(v float64) float64 { return 211 - (v-lo)*178/(hi-lo) }
	step := 658 / float64(n)
	width := min(76, step*.6)
	x := func(i int) float64 { return 16 + step*(float64(i)+.5) }
	fmt.Fprintf(svg, `<path d="M16 %.2fh658" stroke="#bdccdc"/>`, y(0))
	if kind == "line" {
		svg.WriteString(`<polyline fill="none" stroke="#1156b3" stroke-width="3" points="`)
		for i, v := range values {
			fmt.Fprintf(svg, "%.2f,%.2f ", x(i), y(v))
		}
		svg.WriteString(`"/>`)
	}
	stride := (n + 5) / 6
	for i, v := range values {
		a, b := y(starts[i]), y(ends[i])
		color := chartColorBlue
		if kind == "line" {
			fmt.Fprintf(svg, `<circle cx="%.2f" cy="%.2f" r="4" fill="%s"/>`, x(i), b, color)
		} else {
			if kind == "waterfall" && i > 0 {
				link := y(ends[i-1])
				fmt.Fprintf(svg, `<path d="M%.2f %.2fH%.2f" stroke="#879eb5" stroke-dasharray="3 3"/>`, x(i-1)+width/2, link, x(i)-width/2)
				if i < n-1 {
					color = chartColorTeal
				}
			}
			if v < 0 {
				color = chartColorRed
			}
			fmt.Fprintf(svg, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="2" fill="%s"/>`, x(i)-width/2, min(a, b), width, math.Abs(b-a), color)
		}
		if n > 8 && i != n-1 && (i%stride != 0 || n-1-i < stride) {
			continue
		}
		pos := min(a, b) - 10
		if kind == "line" {
			pos = b - 10
		}
		if v < 0 {
			pos = b + 18
		}
		center := max(55.0, min(635.0, x(i)))
		labelText(svg, center, pos, display[i], "middle", 13)
		labelText(svg, center, 251, labels[i], "middle", chartLabelLimit(kind, n))
	}
}

// labelText 限制中文维度显示宽度，在图元标题中保留完整文本。
func labelText(svg *strings.Builder, x, y float64, text, anchor string, limit int) {
	chars := []rune(text)
	full := template.HTMLEscapeString(text)
	if len(chars) > limit {
		text = string(chars[:limit-1]) + "…"
	}
	fmt.Fprintf(svg, `<text x="%.2f" y="%.2f" text-anchor="%s"><title>%s</title>%s</text>`, x, y, anchor, full, template.HTMLEscapeString(text))
}

// drawRows 将正负条形图对齐到同一零点，数值列与绘图区分离。
func drawRows(svg *strings.Builder, kind string, labels []string, values []float64, display []string) {
	lo, hi := min(0, slices.Min(values)), max(0, slices.Max(values))
	if hi == lo {
		hi = 1
	}
	if kind == "diverging_bar" {
		hi = max(hi, -lo)
		lo = -hi
	}
	scale := 353 / (hi - lo)
	zero := 210 - lo*scale
	fmt.Fprintf(svg, `<path d="M%.2f 4v%d" stroke="#adbfd2"/>`, zero, len(values)*34+8)
	for i, v := range values {
		y := float64(25 + i*34)
		color := chartColorBlue
		if v < 0 {
			color = chartColorRed
		} else if kind == "diverging_bar" {
			color = chartColorTeal
		}
		labelText(svg, 0, y+5, labels[i], "start", chartLabelLimit(kind, len(values)))
		fmt.Fprintf(svg, `<rect x="%.2f" y="%.2f" width="%.2f" height="18" rx="2" fill="%s"/>`, zero+min(v, 0)*scale, y-9, math.Abs(v)*scale, color)
		labelText(svg, 686, y+5, display[i], "end", 13)
	}
}

// drawDonut 使用独立图例，避免小扇区的标签互相遮盖。
func drawDonut(svg *strings.Builder, labels []string, values []*big.Rat, display []string, height, digits int) error {
	palette := []string{chartColorBlue, chartColorTeal, "#619ad4", "#795b9d", "#be721b", "#28445f", "#50a8ab", "#926440", "#aa5068", "#6e843b"}
	total := new(big.Rat)
	for _, v := range values {
		if v.Sign() < 0 {
			return fmt.Errorf("环形图不能含负数")
		}
		total.Add(total, v)
	}
	if total.Sign() == 0 {
		return fmt.Errorf("合计为零无法计算占比")
	}
	center := float64(height) / 2
	offset := 0.0
	for i, v := range values {
		share := percentage(v, total)
		pct, _ := share.Float64()
		fmt.Fprintf(svg, `<circle cx="124" cy="%.2f" r="83" fill="none" stroke="%s" stroke-width="32" pathLength="100" stroke-dasharray="%.8f %.8f" stroke-dashoffset="%.8f" transform="rotate(-90 124 %.2f)"/>`, center, palette[i], pct, 100-pct, -offset, center)
		offset += pct
		y := center + float64(2*i-len(values)+1)*13 + 5
		fmt.Fprintf(svg, `<rect x="264" y="%.2f" width="11" height="11" fill="%s"/>`, y-11, palette[i])
		labelText(svg, 284, y, labels[i], "start", chartLabelLimit("donut", len(values)))
		labelText(svg, 590, y, display[i], "end", 13)
		labelText(svg, 684, y, share.FloatString(2)+"%", "end", 8)
	}
	labelText(svg, 124, center-8, "合计", "middle", 8)
	labelText(svg, 124, center+16, total.FloatString(digits), "middle", 14)
	return nil
}
