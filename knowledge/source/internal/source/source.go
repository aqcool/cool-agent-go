// Package source provides internal source utils.
// source 包提供知识源共用的内部工具。
package source

import (
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/transform"

	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/csv"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/json"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/markdown"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/proto"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/text"
)

var (
	goReaderFallbackWarnOnce     sync.Once
	pythonReaderFallbackWarnOnce sync.Once
)

// ReaderConfig holds configuration for creating readers.
// ReaderConfig 保存创建读取器所需的配置。
type ReaderConfig struct {
	chunkSize              int                     `desc:"读取器的分块大小，零值使用读取器默认设置"`
	chunkOverlap           int                     `desc:"相邻分块的重叠大小，零值使用读取器默认设置"`
	customChunkingStrategy chunking.Strategy       `desc:"自定义分块策略，未设置时使用读取器默认策略"`
	ocrExtractor           ocr.Extractor           `desc:"用于识别 PDF 图像文字的 OCR 提取器"`
	transformers           []transform.Transformer `desc:"文档处理时使用的转换器"`
}

// ReaderOption is a functional option for configuring readers.
// ReaderOption 是用于配置读取器的函数式选项。
type ReaderOption func(*ReaderConfig)

// WithChunkSize sets the chunk size for readers.
// WithChunkSize 设置读取器的分块大小。
func WithChunkSize(size int) ReaderOption {
	return func(c *ReaderConfig) {
		c.chunkSize = size
	}
}

// WithChunkOverlap sets the chunk overlap for readers.
// WithChunkOverlap 设置相邻分块的重叠大小。
func WithChunkOverlap(overlap int) ReaderOption {
	return func(c *ReaderConfig) {
		c.chunkOverlap = overlap
	}
}

// WithCustomChunkingStrategy sets a custom chunking strategy for readers.
// WithCustomChunkingStrategy 为读取器设置自定义分块策略。
func WithCustomChunkingStrategy(strategy chunking.Strategy) ReaderOption {
	return func(c *ReaderConfig) {
		c.customChunkingStrategy = strategy
	}
}

// WithOCRExtractor sets the OCR extractor for PDF reader.
// WithOCRExtractor 为 PDF 读取器设置 OCR 提取器。
func WithOCRExtractor(extractor ocr.Extractor) ReaderOption {
	return func(c *ReaderConfig) {
		c.ocrExtractor = extractor
	}
}

// WithTransformers sets the transformers for document processing.
// WithTransformers 设置文档处理时使用的转换器。
func WithTransformers(transformers ...transform.Transformer) ReaderOption {
	return func(c *ReaderConfig) {
		c.transformers = transformers
	}
}

// GetReaders returns all available readers configured with the given options.
// GetReaders 返回按给定选项配置的所有可用读取器。
func GetReaders(opts ...ReaderOption) map[string]reader.Reader {
	config := &ReaderConfig{}
	for _, opt := range opts {
		opt(config)
	}

	// Build reader options
	// 构造读取器选项。
	readerOpts := buildReaderOptions(config)

	// Get readers with options
	// 应用选项并获取读取器。
	return reader.GetAllReaders(readerOpts...)
}

// buildReaderOptions constructs reader options from config.
// buildReaderOptions 将配置转换为读取器选项。
func buildReaderOptions(config *ReaderConfig) []reader.Option {
	var opts []reader.Option

	// Pass chunking configurations to readers
	// 将分块配置传递给读取器。
	if config.chunkSize != 0 {
		opts = append(opts, reader.WithChunkSize(config.chunkSize))
	}
	if config.chunkOverlap != 0 {
		opts = append(opts, reader.WithChunkOverlap(config.chunkOverlap))
	}
	if config.customChunkingStrategy != nil {
		opts = append(opts, reader.WithCustomChunkingStrategy(config.customChunkingStrategy))
	}

	if config.ocrExtractor != nil {
		opts = append(opts, reader.WithOCRExtractor(config.ocrExtractor))
	}

	if len(config.transformers) > 0 {
		opts = append(opts, reader.WithTransformers(config.transformers...))
	}

	return opts
}

// GetFileType determines the file type based on the file extension.
// GetFileType 根据文件扩展名确定文件类型。
func GetFileType(filePath string) string {
	ext := filepath.Ext(filePath)
	switch ext {
	case ".txt", ".text":
		return "text"
	case ".pdf":
		return "pdf"
	case ".md", ".markdown":
		return "markdown"
	case ".json":
		return "json"
	case ".csv":
		return "csv"
	case ".docx", ".doc":
		return "docx"
	case ".proto":
		return "proto"
	case ".go":
		return getGoFileType()
	case ".py":
		return getPythonFileType()
	default:
		return "text"
	}
}

// GetFileTypeFromContentType determines the file type based on content type or file extension.
// GetFileTypeFromContentType 根据内容类型或文件扩展名确定文件类型。
func GetFileTypeFromContentType(contentType, fileName string) string {
	// First try content type.
	// 先尝试根据内容类型判断。
	if contentType != "" {
		parts := strings.Split(contentType, ";")
		mainType := strings.TrimSpace(parts[0])

		switch {
		case strings.Contains(mainType, "text/html"):
			return "text"
		case strings.Contains(mainType, "text/plain"):
			return "text"
		case strings.Contains(mainType, "application/json"):
			return "json"
		case strings.Contains(mainType, "text/csv"):
			return "csv"
		case strings.Contains(mainType, "application/pdf"):
			return "pdf"
		case strings.Contains(mainType, "text/x-go"), strings.Contains(mainType, "application/x-go"):
			return getGoFileType()
		case strings.Contains(mainType, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"):
			return "docx"
		}
	}

	// Fall back to file extension.
	// 无法根据内容类型判断时，改用文件扩展名。
	ext := filepath.Ext(fileName)
	switch ext {
	case ".txt", ".text", ".html", ".htm":
		return "text"
	case ".pdf":
		return "pdf"
	case ".md", ".markdown":
		return "markdown"
	case ".json":
		return "json"
	case ".csv":
		return "csv"
	case ".docx", ".doc":
		return "docx"
	case ".proto":
		return "proto"
	case ".go":
		return getGoFileType()
	case ".py":
		return getPythonFileType()
	default:
		// Unknown extension, fallback to text reader
		// 无法识别扩展名时，退回纯文本读取器。
		return "text"
	}
}

func getGoFileType() string {
	for _, ext := range reader.GetRegisteredExtensions() {
		if ext == ".go" {
			return "go"
		}
	}
	goReaderFallbackWarnOnce.Do(func() {
		slog.Warn("go AST reader is not registered; falling back to text reader",
			"import", "github.com/aqcool/cool-agent-go/knowledge/document/reader/golang")
	})
	return "text"
}

func getPythonFileType() string {
	for _, ext := range reader.GetRegisteredExtensions() {
		if ext == ".py" {
			return "python"
		}
	}
	pythonReaderFallbackWarnOnce.Do(func() {
		slog.Warn("python AST reader is not registered; falling back to text reader",
			"import", "github.com/aqcool/cool-agent-go/knowledge/document/reader/python")
	})
	return "text"
}

// GetReadersWithChunkConfig is deprecated. Use GetReaders with functional options instead.
//
// Deprecated: Use GetReaders(WithChunkSize(size), WithChunkOverlap(overlap)) instead.
// GetReadersWithChunkConfig 已弃用，请改用带函数式选项的 GetReaders。
// 请改用 GetReaders(WithChunkSize(size), WithChunkOverlap(overlap))。
func GetReadersWithChunkConfig(chunkSize, overlap int) map[string]reader.Reader {
	return GetReaders(WithChunkSize(chunkSize), WithChunkOverlap(overlap))
}

// ResolveFileType returns the file type to use, considering any override.
// If overrideType is non-empty, it returns the override; otherwise returns detectedType.
// This provides a unified way to handle fileReaderType override logic across all sources.
// ResolveFileType 返回考虑了显式覆盖设置后的文件类型。
// overrideType 非空时返回覆盖值，否则返回 detectedType。
// 各类知识源统一使用此逻辑处理 fileReaderType 的覆盖设置。
func ResolveFileType(overrideType, detectedType string) string {
	if overrideType != "" {
		return overrideType
	}
	return detectedType
}
