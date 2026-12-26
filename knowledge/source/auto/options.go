// Package auto provides auto-detection knowledge source implementation.
// auto 包提供自动识别输入类型的知识源。
package auto

import (
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// Option represents a functional option for configuring auto sources.
// Option 是用于配置自动识别知识源的函数式选项。
type Option func(*Source)

// WithName sets the name of the auto source.
// WithName 设置知识源名称。
func WithName(name string) Option {
	return func(s *Source) {
		s.name = name
	}
}

// WithMetadata sets the metadata for the auto source.
// WithMetadata 设置知识源元数据。
func WithMetadata(metadata map[string]any) Option {
	return func(s *Source) {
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
// This option will be passed to directory and file sources when auto-detecting the source type.
// WithCustomChunkingStrategy 设置文档分块策略；自动识别为目录或文件时，将此选项传给对应的子源。
func WithCustomChunkingStrategy(strategy chunking.Strategy) Option {
	return func(s *Source) {
		s.customChunkingStrategy = strategy
	}
}

// WithChunkSize sets the chunk size for the reader's default chunking strategy.
// WithChunkSize 设置读取器默认分块策略的分块大小。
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
// This option will be passed to directory and file sources when auto-detecting the source type.
// WithOCRExtractor 设置用于识别文档图像文字的 OCR 提取器，例如用于 PDF；自动识别为目录或文件时会将此选项传给子源。
func WithOCRExtractor(extractor ocr.Extractor) Option {
	return func(s *Source) {
		s.ocrExtractor = extractor
	}
}

// WithTransformers sets transformers for document processing.
// Transformers are applied before and after chunking.
// This option will be passed to all sub-sources when auto-detecting the source type.
// WithTransformers 设置文档转换器。转换器会在分块前后运行，此选项会传给所有自动识别出的子源。示例如下：
//
// Example:
//
//	source := auto.New(inputs, auto.WithTransformers(
//	    transform.NewCharFilter("\n", "\t"),
//	    transform.NewCharDedup(" "),
//	))
func WithTransformers(transformers ...transform.Transformer) Option {
	return func(s *Source) {
		s.transformers = append(s.transformers, transformers...)
	}
}

// WithFileReaderType sets the file type to use for text input processing.
// This is useful when you want to control which reader is used for text content.
// Use predefined constants from source package for type safety.
// This only affects direct text content processing, not file/URL/directory sources.
// WithFileReaderType 指定直接处理文本输入时使用的读取器类型。请使用 source 包的预定义常量确保类型安全。此选项不影响文件、URL 或目录子源。示例如下：
//
// Example:
//
//	source := auto.New([]string{"# Title\nContent"}, auto.WithFileReaderType(source.FileReaderTypeMarkdown))
func WithFileReaderType(fileType source.FileReaderType) Option {
	return func(s *Source) {
		s.fileReaderType = fileType
	}
}

// WithExtractor sets a content extractor for handling complex or unsupported formats.
// This option will be passed to URL, directory, and file sources when auto-detecting the source type.
// WithExtractor 设置用于处理复杂或不受支持格式的内容提取器。自动识别为 URL、目录或文件时，此选项会传给对应的子源。示例如下：
//
// Example:
//
//	source := auto.New(inputs, auto.WithExtractor(myVisionExtractor))
func WithExtractor(e extractor.Extractor) Option {
	return func(s *Source) {
		s.contentExtractor = e
	}
}
