// Package repo provides repository-based knowledge source implementation.
// repo 包提供读取代码仓库的知识源。
package repo

import (
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// Option represents a functional option for configuring repository sources.
// Option 是用于配置仓库知识源的函数式选项。
type Option func(*Source)

// WithRepository sets the repository handled by this Source.
// WithRepository 指定此知识源要处理的仓库。
func WithRepository(repository Repository) Option {
	return func(s *Source) {
		s.repository = repository
	}
}

// WithName sets the source name.
// WithName 设置知识源名称。
func WithName(name string) Option {
	return func(s *Source) {
		s.name = name
	}
}

// WithMetadata sets custom metadata for the source.
// WithMetadata 设置知识源的自定义元数据。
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

// WithFileExtensions limits processing to the given file extensions.
// WithFileExtensions 限制处理的文件扩展名。
func WithFileExtensions(extensions []string) Option {
	return func(s *Source) {
		s.fileExtensions = append([]string(nil), extensions...)
	}
}

// WithSkipDirs configures directory names to skip during scanning.
// WithSkipDirs 指定扫描时应跳过的目录名称。
func WithSkipDirs(dirs []string) Option {
	return func(s *Source) {
		s.skipDirs = append([]string(nil), dirs...)
	}
}

// WithSkipSuffixes configures file suffixes to skip during scanning.
// WithSkipSuffixes 指定扫描时应跳过的文件后缀。
func WithSkipSuffixes(suffixes []string) Option {
	return func(s *Source) {
		s.skipSuffixes = append([]string(nil), suffixes...)
	}
}

// WithTransformers sets document transformers.
// WithTransformers 设置文档转换器。
func WithTransformers(transformers ...transform.Transformer) Option {
	return func(s *Source) {
		s.transformers = append(s.transformers, transformers...)
	}
}

// WithDocExtensions sets the file extensions (e.g. ".md", ".txt") that will be
// included as document nodes when ReadGraph is called.
// By default no document files are included in graph output.
// WithDocExtensions 指定调用 ReadGraph 时可作为文档节点导入的文件扩展名，例如 .md 和 .txt。默认不在图输出中包含任何文档文件。
func WithDocExtensions(extensions []string) Option {
	return func(s *Source) {
		s.docExtensions = append([]string(nil), extensions...)
	}
}

// WithParseConcurrency sets the concurrency for code AST parsing in ReadGraph.
// Zero or negative values mean use the parser's default.
// WithParseConcurrency 设置 ReadGraph 解析代码 AST 时的并发数；小于或等于零时采用解析器默认值。
func WithParseConcurrency(n int) Option {
	return func(s *Source) {
		s.parseConcurrency = n
	}
}
