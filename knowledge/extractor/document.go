package extractor

import "github.com/aqcool/cool-agent-go/knowledge/graph"

// Document 是各解析器共用的文档布局，Blocks 按阅读顺序排列。
type Document struct {
	// Graph optionally describes relationships across blocks in the same original.
	Graph *graph.Data `json:"graph,omitempty"`
	// Pages 按原文顺序保留空白页。没有固定分页的文档可省略。
	Pages  []Page  `json:"pages,omitempty" desc:"页面列表"`
	Blocks []Block `json:"blocks" desc:"按阅读顺序排列的布局块"`
}

// Page 表示一页原文、一张幻灯片或一张工作表。页码为数组下标加一。
type Page struct {
	Name     string  `json:"name,omitempty" desc:"页面或工作表名称"`
	Width    float64 `json:"width,omitempty" desc:"页面宽度"`
	Height   float64 `json:"height,omitempty" desc:"页面高度"`
	Rotation int     `json:"rotation,omitempty" desc:"页面旋转角度（度）"`
}

// Region 表示布局块在原文中的位置。只知道页码时可省略 Box 和 Range。
type Region struct {
	Page int `json:"page" desc:"页码，从1开始"`
	// Box 以校正后页面的左上角为原点，按左、上、右、下排列，坐标归一化到 [0, 1]。
	Box *[4]float32 `json:"box,omitempty" desc:"归一化边界框"`
	// Range 使用工作表的 A1 地址，例如 A3:F28。
	Range string `json:"range,omitempty" desc:"单元格范围"`
}
