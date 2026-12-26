// Package extractor provides content extraction interfaces for converting
// various document formats (PDF, images, presentations, etc.) to text or markdown.
//
// An Extractor converts raw file content into a readable text stream along with
// a format hint (e.g., "markdown" or "text"). The extracted content is then fed
// into the appropriate document reader for chunking and further processing.
//
// Processing flow:
//
//	raw file → Extractor.Extract() → (io.Reader, format) → Reader.ReadFromReader() → []*Document
//
// Example usage:
//
//	import "github.com/aqcool/cool-agent-go/knowledge/extractor"
//
//	// Use with file source
//	source := file.New(paths, file.WithExtractor(myExtractor))
//
// extractor 包定义内容提取接口，可将 PDF、图像、演示文稿等转换为纯文本或 Markdown。提取器返回可读取的内容流和格式提示，后者用于选择进行分块和后续处理的读取器。处理流程及与文件知识源配合使用的示例见上方。
package extractor

import (
	"context"
	"io"
)

// FormatText indicates the extracted content is plain text.
// FormatText 表示提取结果为纯文本。
const FormatText = "text"

// FormatMarkdown indicates the extracted content is markdown.
// FormatMarkdown 表示提取结果为 Markdown。
const FormatMarkdown = "markdown"

// Result holds the output of an extraction operation.
// Result 保存一次提取操作的结果。
type Result struct {
	// Reader provides the extracted content as a stream.
	// 以输入流的形式提供提取后的内容。
	Reader io.Reader `desc:"以输入流的形式提供提取后的内容"`

	// Format indicates the output format, which maps to a reader type.
	// Typically "text" or "markdown".
	// 提取结果的格式，用于选择后续读取器，通常为 text 或 markdown。
	Format string `desc:"提取结果的格式，用于选择后续读取器，通常为 text 或 markdown"`
}

// Extractor defines the interface for content extraction from various formats.
// Implementations may call external services (e.g., LLM vision APIs, document
// parsing services) to convert files into text or markdown.
// Extractor 定义多格式内容提取接口。实现可借助外部服务（如视觉模型或文档解析服务）将文件转为文本或 Markdown。
type Extractor interface {
	// Extract converts the given data into text or markdown.
	// The returned Result contains an io.Reader for the extracted content
	// and a Format field indicating which reader should process it next.
	// Extract 将给定的数据转换为文本或 Markdown。结果中的 io.Reader 提供提取内容，Format 指示后续所用的读取器。
	Extract(ctx context.Context, data []byte, opts ...Option) (*Result, error)

	// ExtractFromReader converts content from a reader.
	// ExtractFromReader 转换从输入流读取的内容。
	ExtractFromReader(ctx context.Context, r io.Reader, opts ...Option) (*Result, error)

	// SupportedFormats returns the file extensions this extractor handles.
	// Extensions should include the dot prefix (e.g., ".pdf", ".png", ".pptx").
	// SupportedFormats 返回提取器支持的文件扩展名。扩展名应带点号前缀，例如 .pdf、.png 或 .pptx。
	SupportedFormats() []string

	// Close releases any resources held by the extractor.
	// Close 释放提取器占用的资源。
	Close() error
}

// Option defines a function type for configuring extraction operations.
// Option 是配置提取操作的函数类型。
type Option func(*Options)

// Options holds runtime options for extraction operations.
// Options 保存提取操作的运行时选项。
type Options struct {
	// OutputFormat specifies the desired output format ("text" or "markdown").
	// If empty, the extractor chooses its default format.
	// 期望的输出格式（text 或 markdown）；为空时由提取器选择默认格式。
	OutputFormat string `desc:"期望的输出格式（text 或 markdown）；为空时由提取器选择默认格式"`
}

// WithOutputFormat sets the desired output format for extraction.
// WithOutputFormat 设置期望的提取输出格式。
func WithOutputFormat(format string) Option {
	return func(o *Options) {
		o.OutputFormat = format
	}
}

// ApplyOptions applies the given options to an Options struct and returns it.
// ApplyOptions 将给定选项应用到 Options 并返回结果。
func ApplyOptions(opts ...Option) *Options {
	o := &Options{}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// Supports checks if the extractor supports the given file extension.
// Supports 判断提取器是否支持指定的文件扩展名。
func Supports(e Extractor, ext string) bool {
	for _, f := range e.SupportedFormats() {
		if f == ext {
			return true
		}
	}
	return false
}
