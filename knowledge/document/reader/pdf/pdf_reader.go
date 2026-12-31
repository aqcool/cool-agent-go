// Package pdf provides PDF document reader implementation.
// pdf 包实现 PDF 文档读取器。
package pdf

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	idocument "github.com/aqcool/cool-agent-go/knowledge/document/internal/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	itransform "github.com/aqcool/cool-agent-go/knowledge/internal/transform"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
	"github.com/ledongthuc/pdf"
)

var (
	// supportedExtensions defines the file extensions supported by this reader.
	// 当前读取器支持的文件扩展名。
	supportedExtensions = []string{".pdf"}
)

// init registers the PDF reader with the global registry.
// 在全局注册表注册 PDF 读取器。
func init() {
	reader.RegisterReader(supportedExtensions, New)
}

// Reader reads PDF documents and applies chunking strategies.
// 读取 PDF 文档并应用分块策略。
type Reader struct {
	chunk            bool                    `desc:"文档分块"`
	chunkingStrategy chunking.Splitter       `desc:"分块策略"`
	transformers     []transform.Transformer `desc:"文档转换器列表"`
}

// New creates a new PDF reader with the given options.
// PDF reader uses FixedSizeChunking by default.
// 按选项创建 PDF 读取器，默认使用定长分块。
func New(opts ...reader.Option) reader.Reader {
	// Build config from options
	// 根据选项构造配置。
	config := &reader.Config{Chunk: true}
	for _, opt := range opts {
		opt(config)
	}

	// Build chunking strategy using the default builder for PDF
	// 用 PDF 的默认构造函数创建分块策略。
	strategy := reader.BuildChunkingStrategy(config, buildDefaultChunkingStrategy)

	// Create reader from config
	// 按配置创建读取器。
	return &Reader{
		chunk:            config.Chunk,
		chunkingStrategy: strategy,
		transformers:     config.Transformers,
	}
}

// buildDefaultChunkingStrategy builds the default chunking strategy for PDF reader.
// PDF uses FixedSizeChunking with configurable size and overlap.
// 为 PDF 创建可配置块大小和重叠量的定长分块策略。
func buildDefaultChunkingStrategy(chunkSize, overlap int) chunking.Splitter {
	var opts []chunking.Option
	if chunkSize != 0 {
		opts = append(opts, chunking.WithChunkSize(chunkSize))
	}
	if overlap != 0 {
		opts = append(opts, chunking.WithOverlap(overlap))
	}
	return chunking.NewFixedSizeChunking(opts...)
}

// Close 保留关闭接口，文件已在每次读取结束时关闭。
func (r *Reader) Close() error { return nil }

// ReadFromReader reads PDF content from an io.Reader and returns a list of documents.
// 从输入流读取 PDF 并返回文档列表。
func (r *Reader) ReadFromReader(name string, rd io.Reader) ([]*document.Document, error) {
	return r.readFromReaderWithContext(context.Background(), rd, name)
}

// ReadFromFile reads PDF content from a file path and returns a list of documents.
// 从文件路径读取 PDF 并返回文档列表。
func (r *Reader) ReadFromFile(filePath string) ([]*document.Document, error) {
	return r.ReadFromFileWithContext(context.Background(), filePath)
}

// ReadFromFileWithContext reads PDF content from a file path with context support.
// 使用调用方传入的上下文读取 PDF 文件。
func (r *Reader) ReadFromFileWithContext(ctx context.Context, filePath string) ([]*document.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open PDF file: %w", err)
	}
	defer file.Close()

	fileInfo, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}
	fileName := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	return r.readPDF(ctx, fileName, file, fileInfo.Size())
}

// ReadFromURL reads PDF content from a URL and returns a list of documents.
// 从 URL 读取 PDF 并返回文档列表。
func (r *Reader) ReadFromURL(urlStr string) ([]*document.Document, error) {
	return r.ReadFromURLWithContext(context.Background(), urlStr)
}

// ReadFromURLWithContext reads PDF content from a URL with context support.
// 使用调用方传入的上下文从 URL 读取 PDF。
func (r *Reader) ReadFromURLWithContext(ctx context.Context, urlStr string) ([]*document.Document, error) {
	// Validate URL before making HTTP request.
	// 发送 HTTP 请求前验证 URL。
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme: %s", parsedURL.Scheme)
	}

	// Create HTTP request with context
	// 用上下文创建 HTTP 请求。
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Download PDF from URL with timeout
	// 设置超时并从 URL 下载 PDF。
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download PDF: %w", err)
	}
	defer resp.Body.Close()

	// Check HTTP status code
	// 检查 HTTP 状态码。
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP request failed with status: %d", resp.StatusCode)
	}

	// Get file name from URL.
	// 从 URL 提取文件名。
	fileName := r.extractFileNameFromURL(urlStr)
	return r.readFromReaderWithContext(ctx, resp.Body, fileName)
}

// readFromReaderWithContext reads PDF content from an io.Reader with context support.
// 在指定上下文中从输入流读取 PDF。
func (r *Reader) readFromReaderWithContext(ctx context.Context, rd io.Reader, name string) ([]*document.Document, error) {
	content, err := io.ReadAll(rd)
	if err != nil {
		return nil, fmt.Errorf("failed to read PDF content: %w", err)
	}
	return r.readPDF(ctx, name, bytes.NewReader(content), int64(len(content)))
}

// readPDF 按页读取 PDF 文本层，再对整篇文档进行预处理和分块。
func (r *Reader) readPDF(ctx context.Context, name string, src io.ReaderAt, size int64) ([]*document.Document, error) {
	pdfReader, err := pdf.NewReader(src, size)
	if err != nil {
		return nil, fmt.Errorf("failed to create PDF reader: %w", err)
	}

	var allText strings.Builder
	totalPage := pdfReader.NumPage()

	for pageIndex := 1; pageIndex <= totalPage; pageIndex++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page := pdfReader.Page(pageIndex)
		if page.V.IsNull() {
			continue
		}

		text, err := page.GetPlainText(nil)
		if err == nil && text != "" {
			allText.WriteString(text)
			allText.WriteString("\n")
		}
	}

	doc := idocument.CreateDocument(allText.String(), name)
	// Apply preprocess.
	// 执行预处理。
	docs, err := itransform.ApplyPreprocess([]*document.Document{doc}, r.transformers...)
	if err != nil {
		return nil, fmt.Errorf("failed to apply preprocess: %w", err)
	}

	// Apply chunking if enabled.
	// 启用分块时对文档分块。
	if r.chunk {
		docs, err = r.chunkDocuments(docs)
		if err != nil {
			return nil, err
		}
	}

	// Apply postprocess.
	// 执行后处理。
	docs, err = itransform.ApplyPostprocess(docs, r.transformers...)
	if err != nil {
		return nil, fmt.Errorf("failed to apply postprocess: %w", err)
	}

	return docs, nil
}

// chunkDocuments applies chunking to documents.
// 按分块策略处理文档。
func (r *Reader) chunkDocuments(docs []*document.Document) ([]*document.Document, error) {
	if r.chunkingStrategy == nil {
		r.chunkingStrategy = chunking.NewFixedSizeChunking()
	}

	var result []*document.Document
	for _, doc := range docs {
		chunks, err := r.chunkingStrategy.Split(doc)
		if err != nil {
			return nil, err
		}
		result = append(result, chunks...)
	}
	return result, nil
}

// extractFileNameFromURL extracts a file name from a URL.
// 从 URL 中提取文件名。
func (r *Reader) extractFileNameFromURL(url string) string {
	// Extract the last part of the URL as the file name.
	// 取 URL 最后一段作为文件名。
	parts := strings.Split(url, "/")
	if len(parts) > 0 {
		fileName := parts[len(parts)-1]
		// Remove query parameters and fragments.
		// 去除查询参数和片段标识。
		if idx := strings.Index(fileName, "?"); idx != -1 {
			fileName = fileName[:idx]
		}
		if idx := strings.Index(fileName, "#"); idx != -1 {
			fileName = fileName[:idx]
		}
		// Remove file extension.
		// 去除文件扩展名。
		fileName = strings.TrimSuffix(fileName, ".pdf")
		return fileName
	}
	return "pdf_document"
}

// Name returns the name of this reader.
// 返回读取器名称。
func (r *Reader) Name() string {
	return "PDFReader"
}

// SupportedExtensions returns the file extensions this reader supports.
// 返回读取器支持的文件扩展名。
func (r *Reader) SupportedExtensions() []string {
	return supportedExtensions
}
