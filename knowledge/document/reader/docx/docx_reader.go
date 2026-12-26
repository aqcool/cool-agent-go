// Package docx provides DOCX document reader implementation.
// docx 包实现 DOCX 文档读取器。
package docx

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
	"github.com/gonfva/docxlib"
)

var (
	// supportedExtensions defines the file extensions supported by this reader.
	// 当前读取器支持的文件扩展名。
	supportedExtensions = []string{".docx", ".doc"}
)

// init registers the DOCX reader with the global registry.
// 将 DOCX 读取器注册到全局注册表。
func init() {
	reader.RegisterReader(supportedExtensions, New)
}

// Reader reads DOCX documents and applies chunking strategies.
// 读取 DOCX 文档并应用分块策略。
type Reader struct {
	chunk            bool                    `desc:"文档分块"`
	chunkingStrategy chunking.Strategy       `desc:"分块策略"`
	transformers     []transform.Transformer `desc:"文档转换器列表"`
}

// New creates a new DOCX reader with the given options.
// DOCX reader uses FixedSizeChunking by default.
// 按给定选项创建 DOCX 读取器，默认采用定长分块。
func New(opts ...reader.Option) reader.Reader {
	// Build config from options
	// 根据选项构造配置。
	config := &reader.Config{
		Chunk: true,
	}
	for _, opt := range opts {
		opt(config)
	}

	// Build chunking strategy using the default builder for DOCX
	// 调用 DOCX 默认构造函数创建分块策略。
	strategy := reader.BuildChunkingStrategy(config, buildDefaultChunkingStrategy)

	// Create reader from config
	// 按配置创建读取器。
	return &Reader{
		chunk:            config.Chunk,
		chunkingStrategy: strategy,
		transformers:     config.Transformers,
	}
}

// buildDefaultChunkingStrategy builds the default chunking strategy for DOCX reader.
// DOCX uses FixedSizeChunking with configurable size and overlap.
// 构造 DOCX 默认定长分块策略，可指定块大小与重叠量。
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

// ReadFromReader reads DOCX content from an io.Reader and returns a list of documents.
// 从输入流读取 DOCX 并返回文档列表。
func (r *Reader) ReadFromReader(name string, rd io.Reader) ([]*document.Document, error) {
	return r.readFromReader(rd, name)
}

// ReadFromFile reads DOCX content from a file path and returns a list of documents.
// 按文件路径读取 DOCX 并返回文档列表。
func (r *Reader) ReadFromFile(filePath string) ([]*document.Document, error) {
	// Open the file.
	// 打开文件。
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// Get file size.
	// 获取文件大小。
	stat, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}

	// Parse the DOCX document.
	// 解析 DOCX 文档。
	doc, err := docxlib.Parse(file, stat.Size())
	if err != nil {
		return nil, fmt.Errorf("failed to parse DOCX: %w", err)
	}

	// Extract text content.
	// 提取文本内容。
	textContent := r.extractTextFromDoc(doc)

	// Get file name without extension.
	// 去掉文件名的扩展名。
	fileName := strings.TrimSuffix(
		filepath.Base(filePath), filepath.Ext(filePath),
	)

	// Create document.
	// 创建文档。
	docResult := idocument.CreateDocument(textContent, fileName)

	// Apply preprocess.
	// 执行预处理。
	docs, err := itransform.ApplyPreprocess([]*document.Document{docResult}, r.transformers...)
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

// ReadFromURL reads DOCX content from a URL and returns a list of documents.
// 从 URL 读取 DOCX 并返回文档列表。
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

	// Download DOCX from URL.
	// 从指定地址下载 DOCX。
	resp, err := http.Get(parsedURL.String())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// Get file name from URL.
	// 从 URL 提取文件名。
	fileName := r.extractFileNameFromURL(urlStr)
	return r.readFromReader(resp.Body, fileName)
}

// readFromReader reads DOCX content from an io.Reader and returns a list of documents.
// 从输入流读取 DOCX 内容并返回文档列表。
func (r *Reader) readFromReader(rd io.Reader, name string) ([]*document.Document, error) {
	// Read all data from the reader.
	// 读完输入流中的全部数据。
	data, err := io.ReadAll(rd)
	if err != nil {
		return nil, fmt.Errorf("failed to read data: %w", err)
	}

	// Create a temporary file to work with docxlib.
	// 为 docxlib 创建临时文件。
	tmpFile, err := os.CreateTemp("", "docx_*.docx")
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary file: %w", err)
	}
	// Clean up temporary file.
	// 清理临时文件。
	defer os.Remove(tmpFile.Name())

	// Write data to temporary file.
	// 将数据写入临时文件。
	if _, err := tmpFile.Write(data); err != nil {
		tmpFile.Close()
		return nil, fmt.Errorf("failed to write to temporary file: %w", err)
	}

	// Close and reopen for reading.
	// 关闭文件并重新打开以供读取。
	tmpFile.Close()
	file, err := os.Open(tmpFile.Name())
	if err != nil {
		return nil, fmt.Errorf("failed to reopen temporary file: %w", err)
	}
	defer file.Close()

	// Get file size.
	// 获取文件大小。
	stat, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}

	// Parse the DOCX document.
	// 解析 DOCX 文档。
	doc, err := docxlib.Parse(file, stat.Size())
	if err != nil {
		return nil, fmt.Errorf("failed to parse DOCX: %w", err)
	}

	// Extract text content.
	// 提取文本内容。
	textContent := r.extractTextFromDoc(doc)

	// Create document.
	// 创建文档。
	docResult := idocument.CreateDocument(textContent, name)

	// Apply preprocess.
	// 执行预处理。
	docs, err := itransform.ApplyPreprocess([]*document.Document{docResult}, r.transformers...)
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

// extractTextFromDoc extracts all text content from a docxlib document.
// 从 docxlib 文档中提取全部文本。
func (r *Reader) extractTextFromDoc(doc *docxlib.DocxLib) string {
	var textContent strings.Builder

	// Get all paragraphs from the document.
	// 获取文档中的所有段落。
	paragraphs := doc.Paragraphs()

	for _, paragraph := range paragraphs {
		// Get children (runs, hyperlinks, etc.) from the paragraph.
		// 取得段落中的文本片段、超链接等子元素。
		children := paragraph.Children()

		for _, child := range children {
			// Extract text from runs.
			// 从文本片段提取文字。
			if child.Run != nil && child.Run.Text != nil {
				text := strings.TrimSpace(child.Run.Text.Text)
				if text != "" {
					textContent.WriteString(text)
					textContent.WriteString(" ")
				}
			}

			// Extract text from hyperlinks.
			// 提取超链接中的文字。
			if child.Link != nil && child.Link.Run.Text != nil {
				text := strings.TrimSpace(child.Link.Run.Text.Text)
				if text != "" {
					textContent.WriteString(text)
					textContent.WriteString(" ")
				}
			}
		}

		// Add newline after each paragraph.
		// 在每段末尾添加换行符。
		if textContent.Len() > 0 {
			textContent.WriteString("\n")
		}
	}

	return strings.TrimSpace(textContent.String())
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
		fileName = strings.TrimSuffix(fileName, ".docx")
		return fileName
	}
	return "docx_document"
}

// Name returns the name of this reader.
// 返回读取器名称。
func (r *Reader) Name() string {
	return "DOCXReader"
}

// SupportedExtensions returns the file extensions this reader supports.
// 返回读取器支持的文件扩展名。
func (r *Reader) SupportedExtensions() []string {
	return supportedExtensions
}
