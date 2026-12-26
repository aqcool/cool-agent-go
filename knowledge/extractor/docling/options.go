// Package docling provides a content extractor backed by a Docling Serve instance.
// docling 包提供基于 Docling Serve 的内容提取器。
package docling

import (
	"net/http"
	"time"
)

// options holds internal configuration for the Docling extractor.
// 保存 Docling 提取器的内部配置。
type options struct {
	endpoint     string        `desc:"服务端点"`
	httpClient   *http.Client  `desc:"发送请求的 HTTP 客户端"`
	timeout      time.Duration `desc:"超时时间"`
	ocrEnabled   bool          `desc:"是否启用文字识别"`
	imageRefMode ImageRefMode  `desc:"图像引用方式"`
	formats      []string      `desc:"支持的格式"`
}

// ImageRefMode controls how images appear in the markdown output.
// 控制 Markdown 输出中图像的表示方式。
type ImageRefMode string

// ImageRefMode constants.
// 图像引用模式常量。
const (
	// ImageRefModeEmbedded includes images as base64 data URIs.
	// 将图像以 Base64 数据 URI 的形式嵌入。
	ImageRefModeEmbedded ImageRefMode = "embedded"
	// ImageRefModePlaceholder replaces images with <!-- image --> placeholders (default).
	// 默认使用图像占位符替代图片。
	ImageRefModePlaceholder ImageRefMode = "placeholder"
	// ImageRefModeReferenced uses external file references for images.
	// 通过外部文件引用图片。
	ImageRefModeReferenced ImageRefMode = "referenced"
)

// defaultFormats lists the file extensions Docling can handle by default.
// Docling 默认支持的文件扩展名。
var defaultFormats = []string{
	".pdf",
	".docx",
	".pptx",
	".xlsx",
	".html",
	".png",
	".jpg",
	".jpeg",
	".tiff",
	".tif",
	".bmp",
	".asciidoc",
	".md",
	".csv",
}

// Option configures the Docling extractor.
// 用于配置 Docling 提取器。
type Option func(*options)

// WithEndpoint sets the Docling Serve API base URL (e.g., "http://localhost:5001").
// 指定 Docling Serve 接口的基础地址。
func WithEndpoint(endpoint string) Option {
	return func(o *options) {
		o.endpoint = endpoint
	}
}

// WithHTTPClient sets a custom HTTP client for requests to Docling Serve.
// 为 Docling Serve 请求指定自定义 HTTP 客户端。
func WithHTTPClient(client *http.Client) Option {
	return func(o *options) {
		o.httpClient = client
	}
}

// WithTimeout sets the request timeout for conversion calls.
// 设置文档转换请求的超时。
func WithTimeout(d time.Duration) Option {
	return func(o *options) {
		o.timeout = d
	}
}

// WithOCR enables or disables OCR during document conversion.
// 控制文档转换时是否启用 OCR。
func WithOCR(enabled bool) Option {
	return func(o *options) {
		o.ocrEnabled = enabled
	}
}

// WithFormats overrides the default set of supported file extensions.
// 覆盖默认支持的扩展名集合。
func WithFormats(formats []string) Option {
	return func(o *options) {
		o.formats = formats
	}
}

// WithImageRefMode sets how images are represented in the markdown output.
// Default is ImageRefModePlaceholder.
// 设置 Markdown 中的图像表示方式，默认使用占位符。
func WithImageRefMode(mode ImageRefMode) Option {
	return func(o *options) {
		o.imageRefMode = mode
	}
}
