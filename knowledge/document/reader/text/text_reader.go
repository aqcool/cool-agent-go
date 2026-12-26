// Package text provides text document reader implementation.
// text 包实现纯文本文档读取器。
package text

import (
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
	supportedExtensions = []string{".txt", ".text"}
)

// init registers the text reader with the global registry.
// 向全局注册表注册纯文本读取器。
func init() {
	reader.RegisterReader(supportedExtensions, New)
}

// Reader reads text documents and applies chunking strategies.
// 读取纯文本文档并应用分块策略。
type Reader struct {
	chunk            bool                    `desc:"文档分块"`
	chunkingStrategy chunking.Strategy       `desc:"分块策略"`
	transformers     []transform.Transformer `desc:"文档转换器列表"`
}

// New creates a new text reader with the given options.
// Text reader uses FixedSizeChunking by default.
// 按选项创建文本读取器，默认采用定长分块。
func New(opts ...reader.Option) reader.Reader {
	// Build config from options
	// 根据选项构造配置。
	config := &reader.Config{
		Chunk: true,
	}
	for _, opt := range opts {
		opt(config)
	}

	// Build chunking strategy using the default builder for text
	// 使用纯文本默认构造函数创建分块策略。
	strategy := reader.BuildChunkingStrategy(config, buildDefaultChunkingStrategy)

	// Create reader from config
	// 按配置创建读取器。
	return &Reader{
		chunk:            config.Chunk,
		chunkingStrategy: strategy,
		transformers:     config.Transformers,
	}
}

// buildDefaultChunkingStrategy builds the default chunking strategy for text reader.
// Text uses FixedSizeChunking with configurable size and overlap.
// 构造可配置块大小和重叠量的定长分块策略。
func buildDefaultChunkingStrategy(chunkSize, overlap int) chunking.Strategy {
	var opts []chunking.Option
	if chunkSize != 0 {
		opts = append(opts, chunking.WithChunkSize(chunkSize))
	}
	if overlap != 0 {
		opts = append(opts, chunking.WithOverlap(overlap))
	}
	return chunking.NewFixedSizeChunking(opts...)
}

// ReadFromReader reads text content from an io.Reader and returns a list of documents.
// 从输入流读取文本并返回文档列表。
func (r *Reader) ReadFromReader(name string, rd io.Reader) ([]*document.Document, error) {
	// Read content from reader.
	// 从输入流读取内容。
	content, err := io.ReadAll(rd)
	if err != nil {
		return nil, err
	}

	// Create document.
	// 创建文档。
	doc := idocument.CreateDocument(string(content), name)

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

// ReadFromFile reads text content from a file path and returns a list of documents.
// 按文件路径读取文本并返回文档列表。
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

	// Create document.
	// 创建文档。
	doc := idocument.CreateDocument(string(content), fileName)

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

// ReadFromURL reads text content from a URL and returns a list of documents.
// 从 URL 读取文本并返回文档列表。
func (r *Reader) ReadFromURL(urlStr string) ([]*document.Document, error) {
	// Validate URL to prevent potential security issues.
	// 验证 URL 以降低安全风险。
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("invalid URL scheme: %s", urlStr)
	}

	// Download text from URL.
	// 从指定地址下载文本。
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

// chunkDocuments applies chunking to documents.
// 按分块策略处理文档。
func (r *Reader) chunkDocuments(docs []*document.Document) ([]*document.Document, error) {
	if r.chunkingStrategy == nil {
		r.chunkingStrategy = chunking.NewFixedSizeChunking()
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
		fileName = strings.TrimSuffix(fileName, ".txt")
		return fileName
	}
	return "text_document"
}

// Name returns the name of this reader.
// 返回读取器名称。
func (r *Reader) Name() string {
	return "TextReader"
}

// SupportedExtensions returns the file extensions this reader supports.
// 返回读取器支持的文件扩展名。
func (r *Reader) SupportedExtensions() []string {
	return supportedExtensions
}
