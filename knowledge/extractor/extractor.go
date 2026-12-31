// Package extractor defines parsers and the structured document layout.
package extractor

import (
	"context"
	"io"
	"slices"
)

// AssetSaver 在返回前保存当前文档的资源，返回持久 URI。name 为文档内的相对路径。
type AssetSaver func(ctx context.Context, name string, r io.Reader) (string, error)

// Input 是一次解析的原件。Reader 由调用方关闭，Size 为字节数，未知时可为 0。
type Input struct {
	Filename    string     `desc:"文件名"`
	ContentType string     `desc:"媒体类型"`
	Reader      io.Reader  `desc:"原件内容"`
	Size        int64      `desc:"原件字节数"`
	SaveAsset   AssetSaver `json:"-" desc:"本次解析的资源保存回调"`
}

// Parser 解析原件并返回分块前的完整布局。
type Parser interface {
	Parse(ctx context.Context, input Input) (*Document, error)
	SupportedFormats() []string
}

// Supports reports whether the parser declares the given extension, including its leading dot.
func Supports(e Parser, ext string) bool {
	return slices.Contains(e.SupportedFormats(), ext)
}
