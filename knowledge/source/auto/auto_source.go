// Package auto provides auto-detection knowledge source implementation.
// auto 包提供自动识别输入类型的知识源。
package auto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader/text"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	dirsource "github.com/aqcool/cool-agent-go/knowledge/source/dir"
	filesource "github.com/aqcool/cool-agent-go/knowledge/source/file"
	urlsource "github.com/aqcool/cool-agent-go/knowledge/source/url"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
	"github.com/aqcool/cool-agent-go/log"
)

const (
	defaultAutoSourceName = "Auto Source"
)

// Source represents a knowledge source that automatically detects the source type.
// Source 表示能够自动识别输入类型的知识源。
type Source struct {
	inputs                 []string                `desc:"待识别处理的文件、目录、URL 或文本输入"`
	name                   string                  `desc:"知识源名称"`
	metadata               map[string]any          `desc:"应用到文档的自定义元数据"`
	textReader             reader.Reader           `desc:"用于处理直接文本输入的读取器"`
	chunkSize              int                     `desc:"默认分块策略的分块大小"`
	chunkOverlap           int                     `desc:"默认分块策略中相邻分块的重叠大小"`
	customChunkingStrategy chunking.Strategy       `desc:"用于替换读取器默认策略的自定义分块策略"`
	ocrExtractor           ocr.Extractor           `desc:"用于识别文档内图像文字的 OCR 提取器"`
	transformers           []transform.Transformer `desc:"在分块前后应用于文档的转换器"`
	fileReaderType         source.FileReaderType   `desc:"直接处理文本时指定的读取器类型"`
	contentExtractor       extractor.Extractor     `desc:"用于提取受支持格式内容的提取器"`
}

// New creates a new auto knowledge source.
// New 创建自动识别知识源。
func New(inputs []string, opts ...Option) *Source {
	sourceObj := &Source{
		inputs:       inputs,
		name:         defaultAutoSourceName,
		metadata:     make(map[string]any),
		chunkSize:    0,
		chunkOverlap: 0,
	}

	// Apply options first so chunk config is captured.
	// 先应用选项，确保初始化读取器时能读取分块配置。
	for _, opt := range opts {
		opt(sourceObj)
	}

	// Initialize readers.
	// 初始化读取器。
	sourceObj.initializeReaders()

	return sourceObj
}

// initializeReaders initializes all available readers.
// initializeReaders 初始化可用的读取器。
func (s *Source) initializeReaders() {
	// Build reader options - pass all configurations to reader layer
	// 构造读取器选项，将配置传给读取器层。
	var opts []reader.Option
	if s.chunkSize != 0 {
		opts = append(opts, reader.WithChunkSize(s.chunkSize))
	}
	if s.chunkOverlap != 0 {
		opts = append(opts, reader.WithChunkOverlap(s.chunkOverlap))
	}
	if s.customChunkingStrategy != nil {
		opts = append(opts, reader.WithCustomChunkingStrategy(s.customChunkingStrategy))
	}
	if len(s.transformers) > 0 {
		opts = append(opts, reader.WithTransformers(s.transformers...))
	}

	// Default to text reader
	// 默认使用纯文本读取器。
	s.textReader = text.New(opts...)

	// Override with specific reader if fileReaderType is set
	// 如果设置了 fileReaderType，则改用指定类型的读取器。
	if s.fileReaderType != "" {
		readers := reader.GetAllReaders(opts...)
		if r, exists := readers[string(s.fileReaderType)]; exists {
			s.textReader = r
		} else {
			// The requested reader is not registered (its package was likely not
			// imported), so we silently kept the default text reader. Warn instead of
			// degrading quietly, since text chunking is not format-aware.
			// 所请求的读取器未注册，可能是没有导入对应的包，因此保留默认纯文本读取器。纯文本分块不能识别原格式，应记录警告而不是静默退回。
			available := make([]string, 0, len(readers))
			for t := range readers {
				available = append(available, t)
			}
			sort.Strings(available)
			log.Warnf("auto source: no reader registered for file_reader_type %q; "+
				"falling back to the text reader (chunking will not be format-aware). "+
				"Import the corresponding reader package to register it. registered types: %v",
				s.fileReaderType, available)
		}
	}
}

// ReadDocuments automatically detects the source type and reads documents.
// ReadDocuments 自动识别输入类型并读取文档。
func (s *Source) ReadDocuments(ctx context.Context) ([]*document.Document, error) {
	if len(s.inputs) == 0 {
		// Skip if no inputs provided.
		// 未提供任何输入时跳过。
		return nil, nil
	}
	var allDocuments []*document.Document
	for _, input := range s.inputs {
		documents, err := s.processInput(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("failed to process input %s: %w", input, err)
		}
		allDocuments = append(allDocuments, documents...)
	}
	return allDocuments, nil
}

// Name returns the name of this source.
// Name 返回此知识源的名称。
func (s *Source) Name() string {
	return s.name
}

// Type returns the type of this source.
// Type 返回此知识源的类型。
func (s *Source) Type() string {
	return source.TypeAuto
}

// processInput determines the input type and processes it accordingly.
// processInput 识别输入类型，并选用相应的处理方式。
func (s *Source) processInput(ctx context.Context, input string) ([]*document.Document, error) {
	// Check if it's a URL.
	// 判断输入是否为 URL。
	if s.isURL(input) {
		return s.processAsURL(ctx, input)
	}
	// Check if it's a directory.
	// 判断输入是否为目录。
	if s.isDirectory(input) {
		return s.processAsDirectory(ctx, input)
	}
	// Check if it's a file.
	// 判断输入是否为文件。
	if s.isFile(input) {
		return s.processAsFile(ctx, input)
	}
	// If none of the above, treat as text content.
	// 以上类型均不匹配时，将输入当作纯文本内容。
	return s.processAsText(input)
}

// isURL checks if the input is a valid URL.
// isURL 判断输入是否为有效 URL。
func (s *Source) isURL(input string) bool {
	parsedURL, err := url.Parse(input)
	return err == nil && parsedURL.Scheme != "" && parsedURL.Host != ""
}

// isDirectory checks if the input is a directory.
// isDirectory 判断输入是否为目录。
func (s *Source) isDirectory(input string) bool {
	info, err := os.Stat(input)
	return err == nil && info.IsDir()
}

// isFile checks if the input is a file.
// isFile 判断输入是否为文件。
func (s *Source) isFile(input string) bool {
	info, err := os.Stat(input)
	return err == nil && info.Mode().IsRegular()
}

// processAsURL processes the input as a URL.
// processAsURL 将输入作为 URL 处理。
func (s *Source) processAsURL(ctx context.Context, input string) ([]*document.Document, error) {
	var opts []urlsource.Option
	opts = append(opts, urlsource.WithChunkSize(s.chunkSize))
	opts = append(opts, urlsource.WithChunkOverlap(s.chunkOverlap))
	if len(s.transformers) > 0 {
		opts = append(opts, urlsource.WithTransformers(s.transformers...))
	}
	if s.contentExtractor != nil {
		opts = append(opts, urlsource.WithExtractor(s.contentExtractor))
	}

	urlSource := urlsource.New([]string{input}, opts...)
	// Copy metadata.
	// 复制元数据。
	for k, v := range s.metadata {
		urlSource.SetMetadata(k, v)
	}
	return urlSource.ReadDocuments(ctx)
}

// processAsDirectory processes the input as a directory.
// processAsDirectory 将输入作为目录处理。
func (s *Source) processAsDirectory(ctx context.Context, input string) ([]*document.Document, error) {
	var opts []dirsource.Option

	// If a custom chunking strategy is set, use it
	// 优先使用已配置的自定义分块策略。
	if s.customChunkingStrategy != nil {
		opts = append(opts, dirsource.WithCustomChunkingStrategy(s.customChunkingStrategy))
	} else {
		// Otherwise, pass chunk size/overlap
		// 未配置自定义策略时，传递分块大小和重叠大小。
		if s.chunkSize != 0 {
			opts = append(opts, dirsource.WithChunkSize(s.chunkSize))
		}
		if s.chunkOverlap != 0 {
			opts = append(opts, dirsource.WithChunkOverlap(s.chunkOverlap))
		}
	}

	if s.ocrExtractor != nil {
		opts = append(opts, dirsource.WithOCRExtractor(s.ocrExtractor))
	}
	if len(s.transformers) > 0 {
		opts = append(opts, dirsource.WithTransformers(s.transformers...))
	}
	if s.contentExtractor != nil {
		opts = append(opts, dirsource.WithExtractor(s.contentExtractor))
	}
	dirSource := dirsource.New([]string{input}, opts...)
	// Copy metadata.
	// 复制元数据。
	for k, v := range s.metadata {
		dirSource.SetMetadata(k, v)
	}
	return dirSource.ReadDocuments(ctx)
}

// processAsFile processes the input as a file.
// processAsFile 将输入作为文件处理。
func (s *Source) processAsFile(ctx context.Context, input string) ([]*document.Document, error) {
	var opts []filesource.Option

	// If a custom chunking strategy is set, use it
	// 优先使用已配置的自定义分块策略。
	if s.customChunkingStrategy != nil {
		opts = append(opts, filesource.WithCustomChunkingStrategy(s.customChunkingStrategy))
	} else {
		// Otherwise, pass chunk size/overlap
		// 未配置自定义策略时，传递分块大小和重叠大小。
		if s.chunkSize != 0 {
			opts = append(opts, filesource.WithChunkSize(s.chunkSize))
		}
		if s.chunkOverlap != 0 {
			opts = append(opts, filesource.WithChunkOverlap(s.chunkOverlap))
		}
	}

	if s.ocrExtractor != nil {
		opts = append(opts, filesource.WithOCRExtractor(s.ocrExtractor))
	}
	if len(s.transformers) > 0 {
		opts = append(opts, filesource.WithTransformers(s.transformers...))
	}
	if s.contentExtractor != nil {
		opts = append(opts, filesource.WithExtractor(s.contentExtractor))
	}
	fileSource := filesource.New([]string{input}, opts...)

	// Copy metadata.
	// 复制元数据。
	for k, v := range s.metadata {
		fileSource.SetMetadata(k, v)
	}
	return fileSource.ReadDocuments(ctx)
}

// processAsText processes the input as text content.
// processAsText 将输入作为文本内容处理。
func (s *Source) processAsText(input string) ([]*document.Document, error) {
	// Create a text reader and process the input as text.
	// 使用文本读取器处理输入。
	docs, err := s.textReader.ReadFromReader("text_input", strings.NewReader(input))
	// calc 256 hash of input
	// 计算输入的 SHA-256 哈希。
	sha256Hash := sha256.Sum256([]byte(input))

	if err != nil {
		return nil, err
	}
	metadata := make(map[string]any)
	for k, v := range s.metadata {
		metadata[k] = v
	}
	metadata[source.MetaSource] = source.TypeAuto

	metadata[source.MetaURI] = fmt.Sprintf("text://%s", hex.EncodeToString(sha256Hash[:]))
	metadata[source.MetaSourceName] = s.name

	// Add metadata for each document
	// 补充各文档的元数据。
	for _, doc := range docs {
		if doc.Metadata == nil {
			doc.Metadata = make(map[string]any)
		}
		for k, v := range metadata {
			doc.Metadata[k] = v
		}
	}

	return docs, nil
}

// SetMetadata sets metadata for this source.
// SetMetadata 设置此知识源的元数据。
func (s *Source) SetMetadata(key string, value any) {
	if s.metadata == nil {
		s.metadata = make(map[string]any)
	}
	s.metadata[key] = value
}

// GetMetadata returns the metadata associated with this source.
// GetMetadata 返回此知识源的元数据。
func (s *Source) GetMetadata() map[string]any {
	result := make(map[string]any)
	for k, v := range s.metadata {
		result[k] = v
	}
	return result
}
