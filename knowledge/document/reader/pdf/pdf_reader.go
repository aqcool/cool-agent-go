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
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
	"github.com/ledongthuc/pdf"
	pdfcpuAPI "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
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
	chunkingStrategy chunking.Strategy       `desc:"分块策略"`
	ocrExtractor     ocr.Extractor           `desc:"图像文字识别器"`
	transformers     []transform.Transformer `desc:"文档转换器列表"`
}

// New creates a new PDF reader with the given options.
// PDF reader uses FixedSizeChunking by default.
// 按选项创建 PDF 读取器，默认使用定长分块。
func New(opts ...reader.Option) reader.Reader {
	// Build config from options
	// 根据选项构造配置。
	config := &reader.Config{
		Chunk:        true,
		OCRExtractor: nil,
	}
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
		ocrExtractor:     config.OCRExtractor,
		transformers:     config.Transformers,
	}
}

// buildDefaultChunkingStrategy builds the default chunking strategy for PDF reader.
// PDF uses FixedSizeChunking with configurable size and overlap.
// 为 PDF 创建可配置块大小和重叠量的定长分块策略。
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

// Close closes the reader and releases OCR resources.
// 关闭读取器并释放 OCR 资源。
func (r *Reader) Close() error {
	if r.ocrExtractor != nil {
		return r.ocrExtractor.Close()
	}
	return nil
}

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
	// Get file name without extension
	// 取不含扩展名的文件名。
	fileName := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))

	// Choose processing method based on OCR configuration
	// 根据 OCR 配置选择处理方式。
	if r.ocrExtractor != nil {
		// Process with OCR support (text + image OCR)
		// 同时提取文本层和图像中的文字。
		return r.readFromFileWithOCR(ctx, filePath, fileName)
	}

	// Process without OCR (text only, more efficient)
	// 不执行 OCR，只提取文本层以提高效率。
	return r.readFromFileTextOnly(filePath, fileName)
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
	// Read all content to create a ReadSeeker
	// 读完所有内容以构造可定位的读取器。
	content, err := io.ReadAll(rd)
	if err != nil {
		return nil, fmt.Errorf("failed to read PDF content: %w", err)
	}

	// Create a ReadSeeker from the content (using bytes.NewReader for better memory efficiency)
	// 用 bytes.NewReader 将内容包装成可定位的读取器以节省内存。
	readSeeker := bytes.NewReader(content)

	// Choose processing method based on OCR configuration
	// 根据 OCR 配置选择处理方式。
	if r.ocrExtractor != nil {
		// Process with OCR support using ReadSeeker (no temporary files needed!)
		// 基于可定位的读取器执行 OCR，无需临时文件。
		return r.readFromReaderWithOCR(ctx, readSeeker, name)
	}

	// No OCR needed - process directly using efficient text extraction
	// 无需 OCR，直接提取文本即可。
	return r.extractTextFromReader(readSeeker, name)
}

// readFromFileTextOnly reads PDF content from a file path using only text extraction (no OCR).
// This is more efficient when OCR is not needed.
// 只读取 PDF 文件的文本层，不做 OCR；无需图像识别时效率更高。
func (r *Reader) readFromFileTextOnly(filePath, name string) ([]*document.Document, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open PDF file: %w", err)
	}
	defer file.Close()

	// Get file size for PDF reader
	// 取得 PDF 读取器所需的文件大小。
	fileInfo, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}
	size := fileInfo.Size()

	// Create PDF reader for text extraction
	// 创建用于提取文本的 PDF 读取器。
	pdfReader, err := pdf.NewReader(file, size)
	if err != nil {
		return nil, fmt.Errorf("failed to create PDF reader: %w", err)
	}

	// Extract text from all pages
	// 提取所有页面的文本。
	text, err := r.extractTextFromPDFReader(pdfReader)
	if err != nil {
		return nil, fmt.Errorf("failed to extract text: %w", err)
	}

	doc := idocument.CreateDocument(text, name)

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

// readFromFileWithOCR reads PDF content from a file path with OCR support.
// It extracts both text from the PDF text layer and text from images using OCR.
// 读取 PDF 文件的文本层，并通过 OCR 识别其中的图像文字。
func (r *Reader) readFromFileWithOCR(ctx context.Context, filePath, name string) ([]*document.Document, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open PDF file: %w", err)
	}
	defer file.Close()

	// Use the new ReadSeeker-based method for consistency and efficiency
	// 统一使用可定位的读取器，提高处理效率。
	return r.readFromReaderWithOCR(ctx, file, name)
}

// extractTextFromReader reads text from a PDF reader without OCR support.
// This is more efficient as it doesn't require a temporary file.
// 从 PDF 输入流提取文本，不执行 OCR，也无需创建临时文件。
func (r *Reader) extractTextFromReader(rd io.Reader, name string) ([]*document.Document, error) {
	// If reader is already a ReadSeeker, use it directly
	// 输入流已支持定位时直接复用。
	var readSeeker io.ReadSeeker
	if rs, ok := rd.(io.ReadSeeker); ok {
		readSeeker = rs
	} else {
		// Read all content to create a ReadSeeker
		// 读完所有内容以构造可定位的读取器。
		content, err := io.ReadAll(rd)
		if err != nil {
			return nil, fmt.Errorf("failed to read PDF content: %w", err)
		}
		readSeeker = bytes.NewReader(content)
	}

	// Extract text using the ReadSeeker
	// 用可定位的读取器提取文本。
	text, err := r.extractTextFromReadSeeker(readSeeker)
	if err != nil {
		return nil, fmt.Errorf("failed to extract text: %w", err)
	}

	doc := idocument.CreateDocument(text, name)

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

// readFromReaderWithOCR reads PDF content from a ReadSeeker with OCR support.
// This method processes each page sequentially to maintain context between text and images.
// 从可定位的输入流逐页读取 PDF 并执行 OCR，以保留文字与图片间的上下文。
func (r *Reader) readFromReaderWithOCR(ctx context.Context, readSeeker io.ReadSeeker, name string) ([]*document.Document, error) {
	// Extract content page by page to maintain context
	// 逐页提取以保留上下文。
	pageContents, err := r.extractContentByPage(ctx, readSeeker)
	if err != nil {
		return nil, fmt.Errorf("failed to extract content by page: %w", err)
	}

	// Combine all page contents
	// 合并所有页面的内容。
	var allText strings.Builder
	for i, pageContent := range pageContents {
		if i > 0 {
			allText.WriteString("\n")
		}
		allText.WriteString(pageContent)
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

// extractContentByPage extracts text and OCR content for each page separately.
// This maintains the context relationship between text and images on the same page.
// 按页分别提取文本层与图像文字，保留同一页内文字和图片的关联。
func (r *Reader) extractContentByPage(ctx context.Context, readSeeker io.ReadSeeker) ([]string, error) {

	// Read PDF content once to avoid multiple reads
	// 只读取一次 PDF 内容，避免重复读取。
	if _, err := readSeeker.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("failed to seek to start: %w", err)
	}

	content, err := io.ReadAll(readSeeker)
	if err != nil {
		return nil, fmt.Errorf("failed to read content: %w", err)
	}

	// Create PDF reader for text extraction
	// 创建用于提取文本的 PDF 读取器。
	pdfReader, err := pdf.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("failed to create PDF reader: %w", err)
	}

	totalPages := pdfReader.NumPage()
	pageContents := make([]string, 0, totalPages)

	// Create pdfcpu context once for image extraction
	// This is more efficient than calling ExtractImagesRaw which processes all pages
	// 只创建一次用于提取图像的 pdfcpu 上下文，避免反复调用处理全篇的 ExtractImagesRaw。
	var pdfcpuCtx *model.Context
	if r.ocrExtractor != nil {
		conf := model.NewDefaultConfiguration()
		conf.Cmd = model.EXTRACTIMAGES
		pdfcpuCtx, err = pdfcpuAPI.ReadValidateAndOptimize(bytes.NewReader(content), conf)
		if err != nil {
			// If we can't create pdfcpu context, continue without OCR
			// 创建上下文失败时跳过 OCR，继续处理文本。
			pdfcpuCtx = nil
		}
	}

	// Process each page (1-indexed)
	// 逐页处理，页码从 1 开始。
	for pageIndex := 1; pageIndex <= totalPages; pageIndex++ {
		// Check context cancellation
		// 检查上下文是否已取消。
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		var pageContent strings.Builder

		// 1. Extract text from this page
		// 第一步：提取当前页的文本。
		pageText := r.extractTextFromPage(pdfReader, pageIndex)
		if pageText != "" {
			pageContent.WriteString(pageText)
		}

		// 2. Extract and OCR images from this page (on-demand, per page)
		// 第二步：按需提取当前页的图片并识别文字。
		if pdfcpuCtx != nil && r.ocrExtractor != nil {
			pageImages, err := pdfcpu.ExtractPageImages(pdfcpuCtx, pageIndex, false)
			if err == nil && len(pageImages) > 0 {
				for _, img := range pageImages {
					imageData, err := r.getImageDataFromPDFCPUImage(img)
					if err != nil || len(imageData) == 0 {
						continue
					}

					// Use OCR to extract text from image
					// 用 OCR 提取图像中的文字。
					ocrText, err := r.ocrExtractor.ExtractText(ctx, imageData)
					if err != nil {
						continue
					}

					if ocrText != "" {
						// Add OCR text with source marker
						// 附上来源标记后加入识别结果。
						if pageContent.Len() > 0 {
							pageContent.WriteString("\n")
						}
						// Mark the content as coming from OCR with page and image number
						// 用页码和图像编号标明文字来自 OCR。
						pageContent.WriteString(ocrText)
					}
				}
			}
		}

		// Add this page's content to the result
		// 将本页内容追加到结果中。
		if pageContent.Len() > 0 {
			pageContents = append(pageContents, pageContent.String())
		}
	}

	return pageContents, nil
}

// extractTextFromPage extracts text from a single PDF page.
// This is a helper method to avoid code duplication.
// 提取 PDF 单页文本，供不同流程复用。
func (r *Reader) extractTextFromPage(pdfReader *pdf.Reader, pageIndex int) string {
	page := pdfReader.Page(pageIndex)
	if page.V.IsNull() {
		return ""
	}

	text, err := page.GetPlainText(nil)
	if err != nil || text == "" {
		return ""
	}

	return text
}

// extractTextFromReadSeeker extracts text from a PDF ReadSeeker.
// 从可定位的 PDF 输入流提取文本。
func (r *Reader) extractTextFromReadSeeker(readSeeker io.ReadSeeker) (string, error) {
	// Reset to beginning
	// 将读取位置重置到开头。
	if _, err := readSeeker.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("failed to seek to start: %w", err)
	}

	// Read content for PDF reader
	// 为 PDF 读取器读取内容。
	content, err := io.ReadAll(readSeeker)
	if err != nil {
		return "", fmt.Errorf("failed to read content: %w", err)
	}

	// Create PDF reader from bytes (using bytes.NewReader for better memory efficiency)
	// 用 bytes.NewReader 包装字节数据来创建 PDF 读取器，减少内存开销。
	pdfReader, err := pdf.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return "", fmt.Errorf("failed to create PDF reader: %w", err)
	}

	// Extract text from all pages
	// 提取所有页面的文本。
	return r.extractTextFromPDFReader(pdfReader)
}

// extractTextFromPDFReader extracts text from all pages of a PDF reader.
// This is a common helper function used by both text-only and OCR-enabled processing.
// 提取 PDF 所有页面的文字，供纯文本和 OCR 两条路径共用。
func (r *Reader) extractTextFromPDFReader(pdfReader *pdf.Reader) (string, error) {
	var allText strings.Builder
	totalPage := pdfReader.NumPage()

	// Extract text from each page
	// 逐页提取文本。
	for pageIndex := 1; pageIndex <= totalPage; pageIndex++ {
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

	return allText.String(), nil
}

// getImageDataFromPDFCPUImage extracts raw image data from pdfcpu's model.Image.
// This is a helper method that handles the pdfcpu Image structure.
// 从 pdfcpu 的图像结构中取得原始图像数据。
func (r *Reader) getImageDataFromPDFCPUImage(img model.Image) ([]byte, error) {
	// The pdfcpu model.Image should contain a Reader or raw data
	// We need to read from it to get the actual image bytes
	// 从图像对象提供的读取器或原始数据中取得实际图像字节。
	if img.Reader != nil {
		return io.ReadAll(img.Reader)
	}

	// If there's no Reader, the image might be stored differently
	// This would need to be adjusted based on the actual pdfcpu Image structure
	// 若没有读取器，图像可能采用其他存储形式，需按实际结构调整读取逻辑。
	return nil, fmt.Errorf("no image data available")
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
