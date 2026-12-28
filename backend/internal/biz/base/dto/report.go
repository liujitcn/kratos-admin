package dto

import "html/template"

// ReportReference 是模型可提交的本轮报告引用和分节定性补充。
type ReportReference struct {
	Ref      string `json:"report_ref"`
	Insights []struct {
		Evidence string `json:"evidence"`
		Text     string `json:"text"`
	} `json:"insights"`
}

// ReportSnapshot 仅在本轮工具池内保存完整原文和宿主授权依据。
type ReportSnapshot struct {
	Document string
	Grant    string
}

// Report 描述单份分析报告，数据集仅在本次渲染内共享。
type Report struct {
	Title    string          `json:"title"`
	Period   string          `json:"period"`
	Source   string          `json:"source"`
	Filename string          `json:"filename"`
	Datasets []ReportDataset `json:"datasets"`
	Sections []ReportSection `json:"sections"`
}

// ReportDataset 按列顺序存储原始值，空指针表示缺失而不是零。
type ReportDataset struct {
	ID        string         `json:"id"`
	Columns   []ReportColumn `json:"columns"`
	Rows      [][]*string    `json:"rows"`
	Truncated bool           `json:"truncated"`
}

// ReportColumn 声明列口径，可提供独立合计核对可加总的指标。
type ReportColumn struct {
	Name   string  `json:"name"`
	Unit   string  `json:"unit"`
	Digits *int    `json:"digits"`
	Total  *string `json:"total"`
}

// ReportSection 按阅读次序编排组件。
type ReportSection struct {
	Title   string        `json:"title"`
	Summary string        `json:"summary"`
	NewPage bool          `json:"new_page"`
	Blocks  []ReportBlock `json:"blocks"`
}

// ReportBlock 仅引用当前报告内的数据列，渲染结果不接受外部赋值。
type ReportBlock struct {
	Type        string         `json:"type"`
	Title       string         `json:"title"`
	Text        string         `json:"text"`
	Dataset     string         `json:"dataset"`
	Chart       string         `json:"chart"`
	Value       string         `json:"value"`
	Previous    string         `json:"previous"`
	Share       bool           `json:"share"`
	Headers     []string       `json:"-"`
	Cells       [][]ReportCell `json:"-"`
	Graphic     template.HTML  `json:"-"`
	ShowDetails bool           `json:"-"` // 图中省略标签时保留完整明细供打印核对。
	Warning     string         `json:"-"`
	Unit        string         `json:"-"`
}

// ReportCell 保存已格式化的展示值与程序计算的数据条宽度。
type ReportCell struct {
	Text    string
	Numeric bool
	Percent string
}
