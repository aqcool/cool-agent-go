// Package location defines source positions shared by parsed layouts and stored chunks.
package location

// Span identifies a normalized spatial, temporal, or text range in an original.
// Spatial coordinates use the top-left origin and values from 0 to 1 selected
// against the page named by Page. Time ranges are half-open milliseconds, and
// byte ranges are half-open UTF-8 byte offsets.
type Span struct {
	// BlockID identifies the contributing layout block on stored chunks.
	BlockID string `json:"block_id,omitempty" desc:"布局块ID"`
	// Page is the one-based page, slide, or sheet number. Zero means no page.
	Page int `json:"page,omitempty" desc:"页码，从1开始"`
	// Box is [left, top, right, bottom] relative to the page.
	Box *[4]float32 `json:"box,omitempty" desc:"归一化边界框"`
	// Polygon preserves the normalized provider polygon when one was available.
	Polygon [][2]float64 `json:"polygon,omitempty" desc:"归一化边界多边形"`
	// Range is an A1 cell range on a spreadsheet sheet.
	Range string `json:"range,omitempty" desc:"单元格范围"`
	// StartMS and EndMS delimit a media interval in milliseconds.
	StartMS *int64 `json:"start_ms,omitempty" desc:"起始时间（毫秒）"`
	EndMS   *int64 `json:"end_ms,omitempty" desc:"结束时间（毫秒）"`
	// StartByte and EndByte delimit a UTF-8 byte range.
	StartByte *int64 `json:"start_byte,omitempty" desc:"起始字节偏移"`
	EndByte   *int64 `json:"end_byte,omitempty" desc:"结束字节偏移"`
}
