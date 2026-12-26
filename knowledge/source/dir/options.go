// Package dir provides directory-based knowledge source implementation.
// dir 包提供读取本地目录的知识源。
package dir

import (
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// Option represents a functional option for configuring directory sources.
// Option 是用于配置目录知识源的函数式选项。
type Option func(*Source)

// WithName sets the name of the directory source.
// WithName 设置目录知识源名称。
func WithName(name string) Option {
	return func(s *Source) {
		s.name = name
	}
}

// WithMetadata sets the metadata for the directory source.
// WithMetadata 设置目录知识源元数据。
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

// WithFileExtensions sets the file extensions to filter by.
// WithFileExtensions 指定用于筛选文件的扩展名。
func WithFileExtensions(extensions []string) Option {
	return func(s *Source) {
		s.fileExtensions = extensions
	}
}

// WithRecursive sets whether to process subdirectories recursively.
// WithRecursive 设置是否递归处理子目录。
func WithRecursive(recursive bool) Option {
	return func(s *Source) {
		s.recursive = recursive
	}
}

// WithCustomChunkingStrategy sets a custom chunking strategy for document splitting.
// This overrides the reader's default chunking strategy.
// Note: Most readers have their own optimal chunking strategy.
// WithCustomChunkingStrategy 为文档配置自定义分块策略，覆盖读取器的默认策略。多数读取器已有适合相应格式的默认策略。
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
//	source := dir.New(paths, dir.WithTransformers(
//	    transform.NewCharFilter("\n", "\t"),
//	    transform.NewCharDedup(" "),
//	))
func WithTransformers(transformers ...transform.Transformer) Option {
	return func(s *Source) {
		s.transformers = append(s.transformers, transformers...)
	}
}

// WithFileReaderType overrides the automatic file type detection for all files in the directory.
// This forces all files to be processed using the specified file type reader.
// Use predefined constants from source package for type safety.
// WithFileReaderType 关闭该目录所有文件的自动类型检测，改用指定类型的读取器。请使用 source 包的预定义常量确保类型安全。示例如下：
//
// Example:
//
//	source := dir.New([]string{"./data"}, dir.WithFileReaderType(source.FileReaderTypeJSON))
func WithFileReaderType(fileType source.FileReaderType) Option {
	return func(s *Source) {
		s.fileReaderType = fileType
	}
}

// WithExtractor sets a content extractor for handling complex or unsupported formats.
// When configured, the extractor is used for files whose extension matches
// the extractor's supported formats.
// WithExtractor 设置用于处理复杂或不受支持格式的内容提取器。启用后，扩展名与提取器支持格式匹配的文件会交给提取器处理。示例如下：
//
// Example:
//
//	source := dir.New(paths, dir.WithExtractor(myVisionExtractor))
func WithExtractor(e extractor.Extractor) Option {
	return func(s *Source) {
		s.contentExtractor = e
	}
}
