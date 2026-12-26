// Package reader defines the interface for document readers.
// This interface allows reading from any io.Reader source, such as files or HTTP responses.
// reader 包定义文档读取器接口，可从任意 io.Reader 读取，例如文件或 HTTP 响应。
package reader

import (
	"io"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// Config holds configuration for readers.
// Config 保存读取器配置。
type Config struct {
	Chunk                  bool                    `desc:"是否对文档分块"`
	ChunkSize              int                     `desc:"分块策略使用的块大小"`
	ChunkOverlap           int                     `desc:"相邻分块的重叠大小"`
	CustomChunkingStrategy chunking.Strategy       `desc:"覆盖默认策略的自定义分块策略"`
	OCRExtractor           ocr.Extractor           `desc:"用于识别图像文字的 OCR 提取器"`
	Transformers           []transform.Transformer `desc:"分块前后运行的文档转换器"`
}

// Option is a functional option for configuring readers.
// Option 是配置读取器的函数式选项。
type Option func(*Config)

// WithChunk enables or disables document chunking.
// WithChunk 控制是否对文档分块。
func WithChunk(enabled bool) Option {
	return func(c *Config) {
		c.Chunk = enabled
	}
}

// WithChunkSize sets the chunk size for chunking strategies that support it.
// This will be passed to the reader's default chunking strategy builder.
// WithChunkSize 为支持此参数的分块策略设置块大小，并将其传给读取器的默认策略构造函数。
func WithChunkSize(size int) Option {
	return func(c *Config) {
		c.ChunkSize = size
		c.Chunk = true
	}
}

// WithChunkOverlap sets the chunk overlap for chunking strategies that support it.
// This will be passed to the reader's default chunking strategy builder.
// WithChunkOverlap 为支持此参数的策略设置相邻分块的重叠大小，并将其传给读取器的默认策略构造函数。
func WithChunkOverlap(overlap int) Option {
	return func(c *Config) {
		c.ChunkOverlap = overlap
		c.Chunk = true
	}
}

// WithCustomChunkingStrategy sets a custom chunking strategy, overriding the reader's default.
// Use this when you need full control over the chunking behavior.
// WithCustomChunkingStrategy 设置自定义分块策略，覆盖读取器的默认策略；需要完全控制分块行为时使用。
func WithCustomChunkingStrategy(strategy chunking.Strategy) Option {
	return func(c *Config) {
		c.CustomChunkingStrategy = strategy
		c.Chunk = true
	}
}

// WithOCRExtractor sets the OCR extractor (primarily for PDF reader).
// WithOCRExtractor 设置 OCR 提取器，主要用于 PDF 读取器。
func WithOCRExtractor(extractor ocr.Extractor) Option {
	return func(c *Config) {
		c.OCRExtractor = extractor
	}
}

// WithTransformers sets the transformers for document processing.
// Transformers are applied to documents before and after chunking.
// WithTransformers 设置在分块前后对文档运行的转换器。
func WithTransformers(transformers ...transform.Transformer) Option {
	return func(c *Config) {
		c.Transformers = append(c.Transformers, transformers...)
	}
}

// BuildChunkingStrategy builds a chunking strategy from config.
// If a custom strategy is set, it returns that.
// Otherwise, it calls the provided default builder with chunk size/overlap parameters.
// BuildChunkingStrategy 根据配置构造分块策略。优先返回自定义策略；未设置时，将块大小和重叠量传给默认策略构造函数。
func BuildChunkingStrategy(config *Config, defaultBuilder func(chunkSize, overlap int) chunking.Strategy) chunking.Strategy {
	// If custom strategy is provided, use it
	// 优先使用已配置的自定义策略。
	if config.CustomChunkingStrategy != nil {
		return config.CustomChunkingStrategy
	}

	// Otherwise, use the default builder with size/overlap parameters
	// 未配置自定义策略时，将块大小和重叠量传给默认构造函数。
	return defaultBuilder(config.ChunkSize, config.ChunkOverlap)
}

// Reader interface for different document readers.
// Reader 是不同文档读取器共用的接口。
type Reader interface {
	// ReadFromReader reads content from an io.Reader and returns a list of documents.
	// The name parameter is used to identify the source (e.g., filename, URL).
	// ReadFromReader 从 io.Reader 读取并返回文档列表。name 用于标识来源，例如文件名或 URL。
	ReadFromReader(name string, r io.Reader) ([]*document.Document, error)

	// ReadFromFile reads content from a file path and returns a list of documents.
	// ReadFromFile 从给定文件路径读取并返回文档列表。
	ReadFromFile(filePath string) ([]*document.Document, error)

	// ReadFromURL reads content from a URL and returns a list of documents.
	// ReadFromURL 从给定 URL 读取并返回文档列表。
	ReadFromURL(url string) ([]*document.Document, error)

	// Name returns the name of this reader.
	// Name 返回读取器的名称。
	Name() string

	// SupportedExtensions returns the file extensions this reader supports.
	// Extensions should include the dot prefix (e.g., ".pdf", ".txt").
	// SupportedExtensions 返回读取器支持的扩展名，扩展名须包含前导点，例如 .pdf 或 .txt。
	SupportedExtensions() []string
}
