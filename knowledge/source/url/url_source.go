// Package url provides URL-based knowledge source implementation.
// url 包提供读取 URL 的知识源。
package url

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	isource "github.com/aqcool/cool-agent-go/knowledge/source/internal/source"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

const (
	defaultURLSourceName = "URL Source"
)

var defaultClient = &http.Client{Timeout: 30 * time.Second}

// Source represents a knowledge source for URL-based content.
// Source 表示以 URL 为输入的知识源。
type Source struct {
	// url, used to generate document ID and check update of document.
	// 用于生成文档 ID 和检查更新的标识 URL。
	identifierURLs []string `desc:"用于生成文档 ID 和检查更新的标识 URL"`
	// fetching url , the actual used to fetch content.
	// 实际用来获取文档内容的 URL。
	fetchURLs              []string                 `desc:"用于实际获取内容的 URL"`
	name                   string                   `desc:"知识源名称"`
	metadata               map[string]any           `desc:"应用到文档的自定义元数据"`
	readers                map[string]reader.Reader `desc:"按文件类型索引的读取器"`
	httpClient             *http.Client             `desc:"下载 URL 内容使用的 HTTP 客户端"`
	chunkSize              int                      `desc:"默认分块策略的分块大小"`
	chunkOverlap           int                      `desc:"默认分块策略中相邻分块的重叠大小"`
	customChunkingStrategy chunking.Strategy        `desc:"用于替换读取器默认策略的自定义分块策略"`
	transformers           []transform.Transformer  `desc:"在分块前后应用于文档的转换器"`
	fileReaderType         source.FileReaderType    `desc:"指定的读取器类型，为空时使用默认类型检测"`
	contentExtractor       extractor.Extractor      `desc:"用于提取受支持格式内容的提取器"`
}

// New creates a new URL knowledge source.
// New 创建 URL 知识源。
func New(urls []string, opts ...Option) *Source {
	s := &Source{
		identifierURLs: urls,
		name:           defaultURLSourceName,
		metadata:       make(map[string]any),
		httpClient:     defaultClient,
		chunkSize:      0,
		chunkOverlap:   0,
	}

	// Apply options first (capture configuration).
	// 先应用选项，取得初始化所需的配置。
	for _, opt := range opts {
		opt(s)
	}

	// Build reader options - pass all configurations to internal source layer
	// 构造读取器选项，将配置传给内部知识源工具。
	var readerOpts []isource.ReaderOption
	if s.chunkSize != 0 {
		readerOpts = append(readerOpts, isource.WithChunkSize(s.chunkSize))
	}
	if s.chunkOverlap != 0 {
		readerOpts = append(readerOpts, isource.WithChunkOverlap(s.chunkOverlap))
	}
	if s.customChunkingStrategy != nil {
		readerOpts = append(readerOpts, isource.WithCustomChunkingStrategy(s.customChunkingStrategy))
	}
	if len(s.transformers) > 0 {
		readerOpts = append(readerOpts, isource.WithTransformers(s.transformers...))
	}

	// Initialize readers with configuration
	// 按配置初始化读取器。
	s.readers = isource.GetReaders(readerOpts...)
	return s
}

// ReadDocuments downloads content from all URLs and returns documents using appropriate readers.
// ReadDocuments 下载所有 URL 的内容，并用相应的读取器生成文档。
func (s *Source) ReadDocuments(ctx context.Context) ([]*document.Document, error) {
	if len(s.identifierURLs) == 0 {
		// Skip if no URLs provided.
		// 未提供 URL 时跳过。
		return nil, nil
	}

	if len(s.fetchURLs) > 0 && len(s.identifierURLs) != len(s.fetchURLs) {
		return nil, fmt.Errorf("fetchURLs and urls must have the same count")
	}

	var allDocuments []*document.Document

	for i, identifierURL := range s.identifierURLs {
		fetchingURL := identifierURL
		if len(s.fetchURLs) > 0 {
			fetchingURL = s.fetchURLs[i]
		}
		documents, err := s.processURL(ctx, fetchingURL, identifierURL)
		if err != nil {
			return nil, fmt.Errorf("failed to process URL %s: %w", identifierURL, err)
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
	return source.TypeURL
}

// processURL downloads content from a URL and returns its documents.
// processURL 下载一个 URL 的内容并返回生成的文档。
func (s *Source) processURL(ctx context.Context, fetchingURL string, identifierURL string) ([]*document.Document, error) {
	// Parse the URL.
	// 解析 URL。
	_, err := url.Parse(fetchingURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse fetching URL: %w", err)
	}

	// Parse and validate the identifier URL.
	// 解析并验证用于标识文档的 URL。
	parsedIdentifierURL, err := url.Parse(identifierURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse identifier URL: %w", err)
	}

	fileName := s.getFileName(parsedIdentifierURL, "")
	documents, _, err := s.fetchAndRead(ctx, fetchingURL, parsedIdentifierURL, fileName)
	if err != nil {
		return nil, err
	}

	// Create metadata for this URL.
	// 为当前 URL 构造元数据。
	metadata := make(map[string]any)
	for k, v := range s.metadata {
		metadata[k] = v
	}
	metadata[source.MetaSource] = source.TypeURL
	metadata[source.MetaURL] = identifierURL
	metadata[source.MetaURLHost] = parsedIdentifierURL.Host
	metadata[source.MetaURLPath] = parsedIdentifierURL.Path
	metadata[source.MetaURLScheme] = parsedIdentifierURL.Scheme
	metadata[source.MetaURI] = identifierURL
	metadata[source.MetaSourceName] = s.name

	// Add metadata to all documents.
	// 为所有生成的文档补充元数据。
	for _, doc := range documents {
		if doc.Metadata == nil {
			doc.Metadata = make(map[string]any)
		}
		for k, v := range metadata {
			doc.Metadata[k] = v
		}
	}

	return documents, nil
}

// fetchAndRead performs the HTTP download and reads the content using the appropriate reader or extractor.
// It returns the documents, the resolved file name, and any error.
// fetchAndRead 通过 HTTP 下载内容，再交由适当的读取器或提取器处理。返回文档、解析出的文件名以及可能的错误。
func (s *Source) fetchAndRead(ctx context.Context, fetchingURL string, parsedIdentifierURL *url.URL, fileName string) ([]*document.Document, string, error) {
	// Create HTTP request with context.
	// 使用调用方的上下文构造 HTTP 请求。
	req, err := http.NewRequestWithContext(ctx, "GET", fetchingURL, nil)
	if err != nil {
		return nil, fileName, fmt.Errorf("failed to create request: %w", err)
	}

	// Set user agent to avoid being blocked.
	// 设置 User-Agent，降低请求被拒绝的可能性。
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; KnowledgeSource/1.0)")

	// Make the request.
	// 发送请求。
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fileName, fmt.Errorf("failed to download URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fileName, fmt.Errorf("HTTP error: %d", resp.StatusCode)
	}

	// Determine the content type and file name.
	// 确定内容类型和文件名。
	contentType := resp.Header.Get("Content-Type")
	fileName = s.getFileName(parsedIdentifierURL, contentType)

	ext := strings.ToLower(filepath.Ext(fileName))
	if s.contentExtractor != nil && !extractor.Supports(s.contentExtractor, ext) {
		if inferredExt := extractorExtFromContentType(contentType); inferredExt != "" {
			ext = inferredExt
		}
	}
	if s.contentExtractor != nil && extractor.Supports(s.contentExtractor, ext) {
		docs, err := s.extractFromResponse(ctx, resp.Body, fileName)
		return docs, fileName, err
	}

	// Determine file type and get appropriate reader.
	// 确定文件类型并选用相应的读取器。
	fileType := isource.ResolveFileType(string(s.fileReaderType), isource.GetFileTypeFromContentType(contentType, fileName))
	r, exists := s.readers[fileType]
	if !exists {
		return nil, fileName, fmt.Errorf("no reader available for file type: %s", fileType)
	}

	// Read the content using the reader's ReadFromReader method.
	// 通过读取器的 ReadFromReader 方法读取内容。
	documents, err := r.ReadFromReader(fileName, resp.Body)
	if err != nil {
		return nil, fileName, fmt.Errorf("failed to read content with reader: %w", err)
	}
	return documents, fileName, nil
}

// extractFromResponse uses the content extractor to process the HTTP response body.
// extractFromResponse 使用内容提取器处理 HTTP 响应体。
func (s *Source) extractFromResponse(ctx context.Context, body io.Reader, fileName string) ([]*document.Document, error) {
	result, err := s.contentExtractor.ExtractFromReader(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("content extraction failed: %w", err)
	}
	r, exists := s.readers[result.Format]
	if !exists {
		return nil, fmt.Errorf("no reader available for extracted format: %s", result.Format)
	}
	documents, err := r.ReadFromReader(fileName, result.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to read extracted content with reader: %w", err)
	}
	return documents, nil
}

func extractorExtFromContentType(contentType string) string {
	if contentType == "" {
		return ""
	}
	parts := strings.Split(contentType, ";")
	mainType := strings.TrimSpace(parts[0])

	switch {
	case strings.Contains(mainType, "text/html"):
		return ".html"
	case strings.Contains(mainType, "application/pdf"):
		return ".pdf"
	case strings.Contains(mainType, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"):
		return ".docx"
	case strings.Contains(mainType, "application/vnd.openxmlformats-officedocument.presentationml.presentation"):
		return ".pptx"
	case strings.Contains(mainType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"):
		return ".xlsx"
	case strings.Contains(mainType, "text/csv"):
		return ".csv"
	case strings.Contains(mainType, "image/png"):
		return ".png"
	case strings.Contains(mainType, "image/jpeg"):
		return ".jpg"
	case strings.Contains(mainType, "image/tiff"):
		return ".tiff"
	case strings.Contains(mainType, "image/bmp"):
		return ".bmp"
	default:
		return ""
	}
}

// getFileName extracts a file name from the URL or content type.
// getFileName 从 URL 或内容类型推断文件名。
func (s *Source) getFileName(parsedURL *url.URL, contentType string) string {
	// Try to get file name from URL path.
	// 尝试从 URL 路径获取文件名。
	if parsedURL.Path != "" && parsedURL.Path != "/" {
		fileName := filepath.Base(parsedURL.Path)
		if fileName != "" && fileName != "." {
			return fileName
		}
	}
	// Try to get file name from content type.
	// 尝试根据内容类型确定文件名。
	if contentType != "" {
		parts := strings.Split(contentType, ";")
		mainType := strings.TrimSpace(parts[0])

		switch {
		case strings.Contains(mainType, "text/html"):
			return "index.html"
		case strings.Contains(mainType, "text/plain"):
			return "document.txt"
		case strings.Contains(mainType, "application/json"):
			return "document.json"
		case strings.Contains(mainType, "text/csv"):
			return "document.csv"
		case strings.Contains(mainType, "application/pdf"):
			return "document.pdf"
		default:
			return "document"
		}
	}
	// Fall back to host name.
	// 无法确定时退回到主机名。
	if parsedURL.Host != "" {
		return parsedURL.Host + ".txt"
	}
	return "document.txt"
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
