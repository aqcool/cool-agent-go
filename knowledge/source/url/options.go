// Package url provides URL-based knowledge source implementation.
// url 包提供读取 URL 的知识源。
package url

import (
	"net/http"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// Option represents a functional option for configuring Source.
// Option 是用于配置 URL 知识源的函数式选项。
type Option func(*Source)

// WithName sets a custom name for the URL source.
// WithName 为 URL 知识源设置自定义名称。
func WithName(name string) Option {
	return func(s *Source) {
		s.name = name
	}
}

// WithContentFetchingURL sets the real content fetching URL for the source.
// The real content fetching URL is used to fetch the actual content of the document.
// WithContentFetchingURL 设置用于获取实际文档内容的 URL。
func WithContentFetchingURL(url []string) Option {
	return func(s *Source) {
		s.fetchURLs = url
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

// WithHTTPClient sets a custom HTTP client for URL fetching.
// WithHTTPClient 设置抓取 URL 内容时使用的自定义 HTTP 客户端。
func WithHTTPClient(client *http.Client) Option {
	return func(s *Source) {
		s.httpClient = client
	}
}

// WithCustomChunkingStrategy sets a custom chunking strategy for document splitting.
// This overrides the reader's default chunking strategy.
// WithCustomChunkingStrategy 设置自定义文档分块策略，覆盖读取器的默认策略。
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

// WithTransformers sets transformers for document processing.
// Transformers are applied before and after chunking.
// WithTransformers 设置在分块前后运行的文档转换器。示例如下：
//
// Example:
//
//	source := url.New(urls, url.WithTransformers(
//	    transform.NewCharFilter("\n", "\t"),
//	    transform.NewCharDedup(" "),
//	))
func WithTransformers(transformers ...transform.Transformer) Option {
	return func(s *Source) {
		s.transformers = append(s.transformers, transformers...)
	}
}

// WithFileReaderType overrides the automatic file reader type detection based on content-type or URL extension.
// This forces the source to use the specified file type reader.
// Use predefined constants from source package for type safety.
// WithFileReaderType 不再根据 Content-Type 或 URL 扩展名自动选择读取器，改用指定类型。请使用 source 包的预定义常量确保类型安全。示例如下：
//
// Example:
//
//	source := url.New([]string{"https://example.com/api/data"}, url.WithFileReaderType(source.FileReaderTypeJSON))
func WithFileReaderType(fileType source.FileReaderType) Option {
	return func(s *Source) {
		s.fileReaderType = fileType
	}
}

// WithExtractor sets a content extractor for handling complex or unsupported formats.
// When configured, the extractor is used for URL content whose inferred file
// extension matches the extractor's supported formats. The source always
// fetches content through the configured HTTP client and passes the response
// body to ExtractFromReader.
// WithExtractor 设置用于处理复杂或不受支持格式的内容提取器。推断出的扩展名与支持格式匹配时才使用提取器。知识源始终通过已配置的 HTTP 客户端获取内容，并将响应体传给 ExtractFromReader。
func WithExtractor(e extractor.Extractor) Option {
	return func(s *Source) {
		s.contentExtractor = e
	}
}
