package docbolt

// Box 保留 DocBolt 原始四边形的像素坐标。
type Box [][2]float32

// Word 是单词及其在原图上的位置。
type Word struct {
	Text       string   `json:"text" desc:"文字"`
	Confidence *float32 `json:"confidence,omitempty" desc:"识别置信度"`
	Box        Box      `json:"bounding_box,omitempty" desc:"文字坐标"`
}

// Line 是一行原始 OCR 或 PDF 文本层结果。
type Line struct {
	Word
	ID       int    `json:"id" desc:"行编号"`
	LayoutID *int   `json:"layout_id,omitempty" desc:"所属版面区域"`
	Source   string `json:"source,omitempty" desc:"识别来源"`
	Words    []Word `json:"words,omitempty" desc:"词级识别结果"`
}

// Layout 是版面检测区域，可能没有任何文字。
type Layout struct {
	ID         int      `json:"id" desc:"区域编号"`
	Class      string   `json:"class" desc:"区域类别"`
	ClassID    int      `json:"class_id" desc:"类别编号"`
	Box        Box      `json:"bounding_box" desc:"区域坐标"`
	Confidence *float32 `json:"confidence,omitempty" desc:"检测置信度"`
}

// Block 是 DocBolt 按阅读顺序聚合的段落。
type Block struct {
	ID         int    `json:"id" desc:"段落编号"`
	LayoutID   int    `json:"layout_id" desc:"区域编号"`
	Class      string `json:"class" desc:"段落类别"`
	Content    string `json:"content" desc:"段落内容"`
	Box        Box    `json:"bounding_box" desc:"段落坐标"`
	OrderIndex int    `json:"order_index" desc:"阅读顺序"`
}

// Region 是表格或公式识别结果。
type Region struct {
	LayoutID   int      `json:"layout_id" desc:"区域编号"`
	Box        Box      `json:"bounding_box" desc:"区域坐标"`
	Confidence *float32 `json:"confidence,omitempty" desc:"识别置信度"`
	HTML       string   `json:"html,omitempty" desc:"表格 HTML"`
	LaTeX      string   `json:"latex,omitempty" desc:"公式 LaTeX"`
}

// Page 保存单图或一页 PDF 的原生识别结果。
type Page struct {
	Number           int      `json:"page,omitempty" desc:"页码"`
	PageIndex        int      `json:"page_index" desc:"页下标"`
	Width            int      `json:"width,omitempty" desc:"像素宽度"`
	Height           int      `json:"height,omitempty" desc:"像素高度"`
	Orientation      int      `json:"orientation_deg,omitempty" desc:"方向校正角度"`
	DPI              int      `json:"dpi,omitempty" desc:"分辨率"`
	Mode             string   `json:"mode,omitempty" desc:"实际识别模式"`
	TextLayerQuality string   `json:"text_layer_quality,omitempty" desc:"文本层质量"`
	Results          []Line   `json:"results" desc:"文本行"`
	Layout           []Layout `json:"layout,omitempty" desc:"版面区域"`
	ReadingOrder     []int    `json:"reading_order,omitempty" desc:"文本行阅读顺序"`
	Blocks           []Block  `json:"blocks,omitempty" desc:"聚合段落"`
	Tables           []Region `json:"tables,omitempty" desc:"表格"`
	Formulas         []Region `json:"formulas,omitempty" desc:"公式"`
	ImageBase64      string   `json:"image_b64,omitempty" desc:"页面图像"`
	ImageContentType string   `json:"image_content_type,omitempty" desc:"页面图像类型"`
	Markdown         string   `json:"markdown,omitempty" desc:"单页 Markdown"`
	TextDegraded     bool     `json:"text_degraded,omitempty" desc:"文字识别降级"`
	TableDegraded    bool     `json:"table_degraded,omitempty" desc:"表格识别降级"`
	FormulaDegraded  bool     `json:"formula_degraded,omitempty" desc:"公式识别降级"`
}

// PDFResult 包含按页结果或整份 Markdown。
type PDFResult struct {
	Pages    []Page `json:"pages,omitempty" desc:"页面列表"`
	Markdown string `json:"markdown,omitempty" desc:"完整 Markdown"`
}

// BatchResult 按输入顺序保留成功项和失败项。
type BatchResult struct {
	Results []*Page   `json:"batch_results" desc:"识别结果"`
	Errors  []*string `json:"errors" desc:"逐图错误"`
}

// Event 是流式识别事件。page 事件可能乱序，按 PageIndex 定位。
type Event struct {
	Page
	Event   string `json:"event" desc:"事件类型"`
	Kind    string `json:"kind,omitempty" desc:"输入类型"`
	Pages   int    `json:"pages,omitempty" desc:"总页数"`
	Failed  int    `json:"failed,omitempty" desc:"失败页数"`
	Code    string `json:"code,omitempty" desc:"错误代码"`
	Message string `json:"message,omitempty" desc:"错误消息"`
}
