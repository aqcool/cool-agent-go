// Package json provides JSON document reader implementation.
// json 包实现 JSON 文档读取器。
package json

import (
	"encoding/json"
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
	ijson "github.com/aqcool/cool-agent-go/knowledge/internal/json"
	itransform "github.com/aqcool/cool-agent-go/knowledge/internal/transform"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

var (
	// supportedExtensions defines the file extensions supported by this reader.
	// 当前读取器支持的文件扩展名。
	supportedExtensions = []string{".json"}
)

// init registers the JSON reader with the global registry.
// 将 JSON 读取器注册到全局注册表。
func init() {
	reader.RegisterReader(supportedExtensions, New)
}

// Reader reads JSON documents and applies chunking strategies.
// 读取 JSON 文档并应用分块策略。
type Reader struct {
	chunk            bool                    `desc:"文档分块"`
	chunkingStrategy chunking.Strategy       `desc:"分块策略"`
	chunkingErr      error                   `desc:"分块错误"`
	transformers     []transform.Transformer `desc:"文档转换器列表"`
}

// New creates a new JSON reader with the given options.
// JSON reader uses JSONChunking by default.
// 按选项创建 JSON 读取器，默认按 JSON 结构分块。
func New(opts ...reader.Option) reader.Reader {
	// Build config from options
	// 根据选项构造配置。
	config := &reader.Config{
		Chunk: true,
	}
	for _, opt := range opts {
		opt(config)
	}

	// Build chunking strategy using the default builder for JSON
	// 使用 JSON 默认构造函数创建分块策略。
	strategy := reader.BuildChunkingStrategy(config, buildDefaultChunkingStrategy)
	var chunkingErr error
	if config.CustomChunkingStrategy == nil && config.ChunkOverlap < 0 {
		chunkingErr = chunking.ErrInvalidOverlap
	}

	// Create reader from config
	// 按配置创建读取器。
	return &Reader{
		chunk:            config.Chunk,
		chunkingStrategy: strategy,
		chunkingErr:      chunkingErr,
		transformers:     config.Transformers,
	}
}

// buildDefaultChunkingStrategy builds the default chunking strategy for JSON reader.
// JSON uses JSONChunking with configurable chunk size.
// 构造可指定块大小的 JSON 专用分块策略。
func buildDefaultChunkingStrategy(chunkSize, overlap int) chunking.Strategy {
	var opts []chunking.JSONOption
	if chunkSize != 0 {
		opts = append(opts, chunking.WithJSONChunkSize(chunkSize))
	}
	// Note: JSONChunking doesn't support overlap parameter
	// JSON 分块策略不支持重叠参数。
	return chunking.NewJSONChunking(opts...)
}

// ReadFromReader reads JSON content from an io.Reader and returns a list of documents.
// 从输入流读取 JSON 并返回文档列表。
func (r *Reader) ReadFromReader(name string, rd io.Reader) ([]*document.Document, error) {
	// Read content from reader.
	// 从输入流读取内容。
	content, err := io.ReadAll(rd)
	if err != nil {
		return nil, err
	}

	// Convert JSON to text.
	// 将 JSON 转为文本。
	textContent, err := r.jsonToText(string(content))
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

// ReadFromFile reads JSON content from a file path and returns a list of documents.
// 按文件路径读取 JSON 并返回文档列表。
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

	// Convert JSON to text.
	// 将 JSON 转为文本。
	textContent, err := r.jsonToText(string(content))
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

// ReadFromURL reads JSON content from a URL and returns a list of documents.
// 从 URL 读取 JSON 并返回文档列表。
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

	// Download JSON from URL.
	// 从指定地址下载 JSON。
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

// jsonToText converts JSON content to a readable text format.
// 将 JSON 内容转换为易读的文本。
func (r *Reader) jsonToText(jsonContent string) (string, error) {
	var data any
	if err := ijson.Unmarshal([]byte(jsonContent), &data); err != nil {
		return "", err
	}

	// Convert to pretty-printed JSON for better readability.
	// 为方便阅读，对 JSON 进行缩进排版。
	prettyJSON, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", err
	}

	return string(prettyJSON), nil
}

// chunkDocuments applies chunking to documents.
// 按分块策略处理文档。
func (r *Reader) chunkDocuments(docs []*document.Document) ([]*document.Document, error) {
	if r.chunkingErr != nil {
		return nil, r.chunkingErr
	}
	if r.chunkingStrategy == nil {
		r.chunkingStrategy = chunking.NewJSONChunking()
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
		fileName = strings.TrimSuffix(fileName, ".json")
		return fileName
	}
	return "json_document"
}

// Name returns the name of this reader.
// 返回读取器名称。
func (r *Reader) Name() string {
	return "JSONReader"
}

// SupportedExtensions returns the file extensions this reader supports.
// 返回读取器支持的文件扩展名。
func (r *Reader) SupportedExtensions() []string {
	return supportedExtensions
}
