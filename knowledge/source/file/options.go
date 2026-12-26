// Package file provides file-based knowledge source implementation.
// file 包提供读取本地文件的知识源。
package file

import (
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// Option represents a functional option for configuring FileSource.
// Option 是用于配置文件知识源的函数式选项。
type Option func(*Source)

// WithName sets a custom name for the file source.
// WithName 为文件知识源设置自定义名称。
func WithName(name string) Option {
	return func(s *Source) {
		s.name = name
	}
}

// WithMetadata sets additional metadata for the source.
// WithMetadata 设置知识源的附加元数据。
func WithMetadata(metadata map[string]any) Option {
	return func(s *Source) {
		if s.metadata == nil {
			s.metadata = make(map[string]any)
		}
		for k, v := range metadata {
			s.metadata[k] = v
		}
	}
}

// WithMetadataValue adds a single metadata key-value pair.
// WithMetadataValue 添加一对元数据键值。
func WithMetadataValue(key string, value any) Option {
	return func(s *Source) {
		if s.metadata == nil {
			s.metadata = make(map[string]any)
		}
		s.metadata[key] = value
	}
}

// WithCustomChunkingStrategy sets a custom chunking strategy for document splitting.
// This overrides the reader's default chunking strategy.
// For example: WithCustomChunkingStrategy(chunking.NewRecursiveChunking())
// Note: Most readers have their own optimal chunking strategy (JSON->JSONChunking, Markdown->MarkdownChunking, etc.)
// WithCustomChunkingStrategy 设置自定义分块策略，覆盖读取器的默认策略，例如 WithCustomChunkingStrategy(chunking.NewRecursiveChunking())。多数读取器已有针对格式的默认策略，例如 JSONChunking 和 MarkdownChunking。
func WithCustomChunkingStrategy(strategy chunking.Strategy) Option {
	return func(s *Source) {
		s.customChunkingStrategy = strategy
	}
}

// WithChunkSize sets the chunk size for the reader's default chunking strategy.
// Each reader will use its own optimal chunking strategy with this size parameter.
// WithChunkSize 设置读取器默认策略使用的分块大小；具体策略仍由各读取器决定。
func WithChunkSize(size int) Option {
	return func(s *Source) {
		s.chunkSize = size
	}
}

// WithChunkOverlap sets the chunk overlap for the reader's default chunking strategy.
// WithChunkOverlap 设置读取器默认分块策略中相邻分块的重叠大小。
func WithChunkOverlap(overlap int) Option {
	return func(s *Source) {
		s.chunkOverlap = overlap
	}
}

// WithOCRExtractor sets an OCR extractor for processing images in documents (e.g., PDFs).
// WithOCRExtractor 设置用于识别文档图像文字的 OCR 提取器，例如用于 PDF。
func WithOCRExtractor(extractor ocr.Extractor) Option {
	return func(s *Source) {
		s.ocrExtractor = extractor
	}
}

// WithTransformers sets transformers for document processing.
// Transformers are applied before and after chunking.
// WithTransformers 设置在分块前后运行的文档转换器。示例如下：
//
// Example:
//
//	source := file.New(paths, file.WithTransformers(
//	    transform.NewCharFilter("\n", "\t"),
//	    transform.NewCharDedup(" "),
//	))
func WithTransformers(transformers ...transform.Transformer) Option {
	return func(s *Source) {
		s.transformers = append(s.transformers, transformers...)
	}
}

// WithFileReaderType overrides the automatic file type detection and forces using the specified file type.
// This is useful when file extensions don't match the actual content format.
// Use predefined constants from source package for type safety.
// WithFileReaderType 用指定类型的读取器替代自动检测，适用于扩展名与实际内容格式不一致的文件。请使用 source 包的预定义常量确保类型安全。示例如下：
//
// Example:
//
//	source := file.New([]string{"data.txt"}, file.WithFileReaderType(source.FileReaderTypeJSON))
func WithFileReaderType(fileType source.FileReaderType) Option {
	return func(s *Source) {
		s.fileReaderType = fileType
	}
}

// WithExtractor sets a content extractor for handling complex or unsupported formats.
// When configured, the extractor is used for files whose extension matches
// the extractor's supported formats. The extracted content (text or markdown)
// is then passed to the appropriate reader for chunking and further processing.
// WithExtractor 设置用于处理复杂或不受支持格式的内容提取器。配置后，扩展名与支持格式匹配的文件由提取器处理，再将所得文本或 Markdown 传给相应读取器做分块等后续处理。示例如下：
//
// Example:
//
//	source := file.New(paths, file.WithExtractor(myVisionExtractor))
func WithExtractor(e extractor.Extractor) Option {
	return func(s *Source) {
		s.contentExtractor = e
	}
}
