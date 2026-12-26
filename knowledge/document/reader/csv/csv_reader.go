// Package csv provides CSV document reader implementation.
// csv 包实现 CSV 文档读取器。
package csv

import (
	"encoding/csv"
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
)

var (
	// supportedExtensions defines the file extensions supported by this reader.
	// 当前读取器支持的文件扩展名。
	supportedExtensions = []string{".csv"}
)

// init registers the CSV reader with the global registry.
// 将 CSV 读取器注册到全局注册表。
func init() {
	reader.RegisterReader(supportedExtensions, New)
}

// Reader reads CSV documents and applies chunking strategies.
// 读取 CSV 文档并应用分块策略。
type Reader struct {
	chunk            bool                    `desc:"文档分块"`
	chunkingStrategy chunking.Strategy       `desc:"分块策略"`
	transformers     []transform.Transformer `desc:"文档转换器列表"`
}

// New creates a new CSV reader with the given options.
// CSV reader uses line-preserving FixedSizeChunking by default.
// 按给定选项创建 CSV 读取器，默认采用保留完整行的定长分块策略。
func New(opts ...reader.Option) reader.Reader {
	// Build config from options
	// 根据选项构造配置。
	config := &reader.Config{
		Chunk: true,
	}
	for _, opt := range opts {
		opt(config)
	}

	// Build chunking strategy using the default builder for CSV
	// 通过 CSV 默认构造函数创建分块策略。
	strategy := reader.BuildChunkingStrategy(config, buildDefaultChunkingStrategy)

	// Create reader from config
	// 按配置创建读取器。
	return &Reader{
		chunk:            config.Chunk,
		chunkingStrategy: strategy,
		transformers:     config.Transformers,
	}
}

// buildDefaultChunkingStrategy builds the default chunking strategy for CSV reader.
// Newlines keep complete records together whenever one record fits the budget.
// Oversized records are refined by natural text boundaries.
// 构造 CSV 默认分块策略。单条记录能放下时按换行保留整条记录，超长记录则按自然文本边界继续拆分。
func buildDefaultChunkingStrategy(chunkSize, overlap int) chunking.Strategy {
	opts := []chunking.Option{chunking.WithPreserveLines()}
	if chunkSize != 0 {
		opts = append(opts, chunking.WithChunkSize(chunkSize))
	}
	if overlap != 0 {
		opts = append(opts, chunking.WithOverlap(overlap))
	}
	return chunking.NewFixedSizeChunking(opts...)
}

// ReadFromReader reads CSV content from an io.Reader and returns a list of documents.
// 从输入流读取 CSV 并返回文档列表。
func (r *Reader) ReadFromReader(name string, rd io.Reader) ([]*document.Document, error) {
	// Read content from reader.
	// 从输入流读取内容。
	content, err := io.ReadAll(rd)
	if err != nil {
		return nil, err
	}
	// Convert CSV to text.
	// 将 CSV 转为文本。
	textContent, err := r.csvToText(string(content))
	if err != nil {
		return nil, err
	}
	// Create document.
	// 创建文档。
	doc := idocument.CreateDocument(textContent, name)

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

// ReadFromFile reads CSV content from a file path and returns a list of documents.
// 按文件路径读取 CSV 并返回文档列表。
func (r *Reader) ReadFromFile(filePath string) ([]*document.Document, error) {
	// Read file content.
	// 读取文件内容。
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	// Get file name without extension.
	// 去掉文件名的扩展名。
	fileName := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	// Convert CSV to text.
	// 将 CSV 转为文本。
	textContent, err := r.csvToText(string(content))
	if err != nil {
		return nil, err
	}
	// Create document.
	// 创建文档。
	doc := idocument.CreateDocument(textContent, fileName)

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

// ReadFromURL reads CSV content from a URL and returns a list of documents.
// 从 URL 读取 CSV 并返回文档列表。
func (r *Reader) ReadFromURL(urlStr string) ([]*document.Document, error) {
	// Validate URL before making HTTP request.
	// 发送 HTTP 请求前验证 URL。
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme: %s", parsedURL.Scheme)
	}

	// Download CSV from URL.
	// 从指定地址下载 CSV。
	resp, err := http.Get(parsedURL.String())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// Get file name from URL.
	// 从 URL 提取文件名。
	fileName := r.extractFileNameFromURL(urlStr)
	return r.ReadFromReader(fileName, resp.Body)
}

// csvToText converts CSV records to one normalized text line per record.
// 将每条 CSV 记录转换成一行格式统一的文本。
func (r *Reader) csvToText(csvContent string) (string, error) {
	csvReader := csv.NewReader(strings.NewReader(csvContent))
	csvReader.FieldsPerRecord = -1
	records, err := csvReader.ReadAll()
	if err != nil {
		return "", fmt.Errorf("parse csv: %w", err)
	}

	processedLines := make([]string, 0, len(records))
	for _, record := range records {
		if len(record) == 0 {
			continue
		}
		fields := make([]string, len(record))
		for i, field := range record {
			field = strings.ReplaceAll(field, "\r\n", "\n")
			field = strings.ReplaceAll(field, "\r", "\n")
			field = strings.ReplaceAll(field, "\n", " ")
			fields[i] = strings.TrimSpace(field)
		}
		processedLines = append(processedLines, strings.Join(fields, " | "))
	}
	return strings.Join(processedLines, "\n"), nil
}

// chunkDocuments applies chunking to documents.
// 按分块策略处理文档。
func (r *Reader) chunkDocuments(docs []*document.Document) ([]*document.Document, error) {
	if r.chunkingStrategy == nil {
		r.chunkingStrategy = buildDefaultChunkingStrategy(0, 0)
	}

	var result []*document.Document
	for _, doc := range docs {
		chunks, err := r.chunkingStrategy.Chunk(doc)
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
		fileName = strings.TrimSuffix(fileName, ".csv")
		return fileName
	}
	return "csv_document"
}

// Name returns the name of this reader.
// 返回读取器名称。
func (r *Reader) Name() string {
	return "CSVReader"
}

// SupportedExtensions returns the file extensions this reader supports.
// 返回读取器支持的文件扩展名。
func (r *Reader) SupportedExtensions() []string {
	return supportedExtensions
}
