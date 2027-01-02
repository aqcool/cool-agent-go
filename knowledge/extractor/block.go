package extractor

import "strings"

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

// Block 是文档中的一个布局块，同一文档内的 ID 唯一。
type Block struct {
	// FAQ contains the structured payload of a BlockFAQ.
	FAQ *FAQ `json:"faq,omitempty"`
	// Metadata carries searchable attributes such as language and symbol name.
	Metadata map[string]any `json:"metadata,omitempty"`
	// EmbeddingText optionally supplies context for an unsplit block.
	EmbeddingText string    `json:"embedding_text,omitempty"`
	ID            string    `json:"id" desc:"布局块ID"`
	Type          BlockType `json:"type" desc:"布局块类型"`
	// Text 可包含行内 Markdown，独立公式使用 LaTeX。
	Text  string `json:"text,omitempty" desc:"文本内容"`
	Level int    `json:"level,omitempty" desc:"标题或列表层级"`
	URI   string `json:"uri,omitempty" desc:"图片或其他资源地址"`
	Table *Table `json:"table,omitempty" desc:"表格数据"`
	// StartMS and EndMS give a half-open interval on the original media timeline.
	// Timed blocks require both values, with 0 <= StartMS < EndMS.
	StartMS *int64 `json:"start_ms,omitempty"`
	EndMS   *int64 `json:"end_ms,omitempty"`
	// Regions 可覆盖多页。没有可靠页码时省略。
	Regions []Region `json:"regions,omitempty" desc:"原文位置"`
	// Confidence 为 nil 表示解析器没有提供置信度，0 是有效值。
	Confidence *float32 `json:"confidence,omitempty" desc:"识别置信度"`
	TargetID   string   `json:"target_id,omitempty" desc:"说明或脚注对应的布局块ID"`
	// ContinuedFrom 仅在解析器明确给出续段或续表关系时填写。
	ContinuedFrom string `json:"continued_from,omitempty" desc:"续接的上一布局块ID"`
}

// Content returns the block text, falling back to table content or a resource URI.
func (block Block) Content() string {
	content := block.Text
	if block.Table != nil && content == "" {
		content = block.Table.HTML
		if content == "" {
			rows := make([]string, len(block.Table.Rows))
			for i, row := range block.Table.Rows {
				rows[i] = strings.Join(row, "\t")
			}
			content = strings.Join(rows, "\n")
		}
	}
	if content == "" {
		content = block.URI
	}
	return content
}
