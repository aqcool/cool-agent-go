package extractor

// Table 使用 Rows 保存单元格，无法用行列表示的复杂表格改用 HTML。
type Table struct {
	// Rows 保留单元格显示文本、前导零和重复值。合并区域只在左上角存值。
	Rows       [][]string `json:"rows,omitempty" desc:"单元格内容"`
	HeaderRows int        `json:"header_rows,omitempty" desc:"表头行数"`
	// Merges 每项依次为起始行、起始列、跨行数、跨列数。行列下标从 0 开始。
	Merges [][4]int `json:"merges,omitempty" desc:"合并单元格范围"`
	HTML   string   `json:"html,omitempty" desc:"复杂表格HTML"`
}
