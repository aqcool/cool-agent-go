package extractor

// BlockType 表示原文中的布局块类型。
type BlockType string

// 布局块类型由各解析器映射到统一的语义类别。
const (
	BlockTitle      BlockType = "title"       // 文档标题
	BlockHeading    BlockType = "heading"     // 章节标题
	BlockText       BlockType = "text"        // 正文
	BlockList       BlockType = "list"        // 列表项
	BlockTable      BlockType = "table"       // 表格
	BlockImage      BlockType = "image"       // 图片
	BlockChart      BlockType = "chart"       // 统计图表
	BlockCaption    BlockType = "caption"     // 图表说明
	BlockFormula    BlockType = "formula"     // 数学公式
	BlockCode       BlockType = "code"        // 代码
	BlockHeader     BlockType = "header"      // 页眉
	BlockFooter     BlockType = "footer"      // 页脚
	BlockFootnote   BlockType = "footnote"    // 脚注
	BlockPageNumber BlockType = "page_number" // 页码
	BlockNote       BlockType = "note"        // 备注
	BlockSeal       BlockType = "seal"        // 印章
)

const (
	// BlockFAQ holds an indivisible FAQ entry with one or more searchable questions.
	BlockFAQ BlockType = "faq"
	// BlockTranscript marks a timed speech or subtitle segment.
	BlockTranscript BlockType = "transcript"
	// BlockAudioEvent marks a timed sound description.
	BlockAudioEvent BlockType = "audio_event"
	// BlockVideoScene marks an explicit scene interval with an optional caption.
	BlockVideoScene BlockType = "video_scene"
	// BlockKeyframe marks a frame description with a short display interval.
	BlockKeyframe BlockType = "keyframe"
)

// FAQ groups positive questions and ordered answers. Negative questions are
// exact exclusions for this entry, never text to embed or return.
type FAQ struct {
	StandardQuestion  string   `json:"standard_question"`
	SimilarQuestions  []string `json:"similar_questions,omitempty"`
	NegativeQuestions []string `json:"negative_questions,omitempty"`
	Answers           []string `json:"answers"`
}
