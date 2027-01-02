package extractor

import (
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

// Document is the shared layout for paged documents and media originals.
// Blocks are ordered for reading or processing.
type Document struct {
	// Graph optionally describes relationships across blocks in the same original.
	Graph *graph.Data `json:"graph,omitempty"`
	// Pages describes paged originals and preserves blank pages.
	Pages []Page `json:"pages,omitempty" desc:"页面列表"`
	// Media describes audio and video originals.
	Media  *Media  `json:"media,omitempty" desc:"媒体信息"`
	Blocks []Block `json:"blocks" desc:"按阅读顺序排列的布局块"`
}

// Page describes one document page, slide, or worksheet. Page numbers are
// one-based and match the array index plus one.
type Page struct {
	Name     string  `json:"name,omitempty" desc:"页面或工作表名称"`
	Hidden   bool    `json:"hidden,omitempty" desc:"隐藏工作表"`
	Width    float64 `json:"width,omitempty" desc:"页面宽度"`
	Height   float64 `json:"height,omitempty" desc:"页面高度"`
	Rotation int     `json:"rotation,omitempty" desc:"页面旋转角度（度）"`
}

// Media describes an audio or video original.
type Media struct {
	DurationMS int64  `json:"duration_ms,omitempty" desc:"媒体时长（毫秒）"`
	Width      int    `json:"width,omitempty" desc:"显示宽度"`
	Height     int    `json:"height,omitempty" desc:"显示高度"`
	Rotation   int    `json:"rotation,omitempty" desc:"显示旋转角度（度）"`
	AudioCodec string `json:"audio_codec,omitempty" desc:"音频编码"`
	VideoCodec string `json:"video_codec,omitempty" desc:"视频编码"`
	SampleRate int    `json:"sample_rate,omitempty" desc:"采样率"`
	Channels   int    `json:"channels,omitempty" desc:"声道数"`
}

// Block is one layout unit in a document or media original. IDs are unique
// within the original. Locations may contain spatial, temporal, or byte spans.
type Block struct {
	// FAQ contains the structured payload of a BlockFAQ.
	FAQ *FAQ `json:"faq,omitempty"`
	// Metadata carries optional extension attributes. It never carries layout coordinates.
	Metadata map[string]any `json:"metadata,omitempty"`
	// EmbeddingText optionally supplies context for an unsplit block.
	EmbeddingText string    `json:"embedding_text,omitempty"`
	ID            string    `json:"id" desc:"布局块ID"`
	Type          BlockType `json:"type" desc:"布局块类型"`
	// Text may contain inline Markdown; standalone formulas use LaTeX.
	Text  string `json:"text,omitempty" desc:"文本内容"`
	Level int    `json:"level,omitempty" desc:"标题或列表层级"`
	URI   string `json:"uri,omitempty" desc:"图片或其他资源地址"`
	Table *Table `json:"table,omitempty" desc:"表格数据"`
	// Locations holds page, time, or byte positions of this block.
	Locations []location.Span `json:"locations,omitempty" desc:"原文位置"`
	// Confidence is nil when the parser did not provide one; zero is valid.
	Confidence *float32 `json:"confidence,omitempty" desc:"识别置信度"`
	// Speaker identifies the speaker of a transcript block.
	Speaker string `json:"speaker,omitempty" desc:"说话人"`
	// Language is the detected or requested language of a media block.
	Language string `json:"language,omitempty" desc:"语言"`
	// Label names an audio event or other typed media annotation.
	Label    string `json:"label,omitempty" desc:"事件标签"`
	TargetID string `json:"target_id,omitempty" desc:"说明或脚注对应的布局块ID"`
	// ContinuedFrom is set only when the parser reports a continuation of another block.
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
