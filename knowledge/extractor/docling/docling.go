// Package docling provides a content extractor backed by a Docling Serve instance.
//
// Docling Serve (https://github.com/docling-project/docling-serve) is a document
// conversion service that handles PDF, DOCX, PPTX, images, and other formats,
// producing markdown or text output.
//
// Start a Docling Serve instance:
//
//	docker run -p 5001:5001 ghcr.io/docling-project/docling-serve
//
// Use the extractor with a file source:
//
//	ext := docling.New(docling.WithEndpoint("http://localhost:5001"))
//	src := file.New(paths, file.WithExtractor(ext))
//
// docling 包基于 Docling Serve 实现内容提取，可将 PDF、DOCX、PPTX、图片等转换为 Markdown 或纯文本。上方示例演示如何启动服务并为文件知识源指定提取器。
package docling

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

const (
	defaultEndpoint = "http://localhost:5001"
	defaultTimeout  = 5 * time.Minute

	convertFilePath = "/v1/convert/file"
)

// Extractor implements extractor.Extractor by calling a Docling Serve instance.
// 调用 Docling Serve 实现内容提取接口。
type Extractor struct {
	opts options `desc:"配置选项"`
}

// New creates a new Docling extractor.
// 创建 Docling 提取器。
func New(opts ...Option) *Extractor {
	o := options{
		endpoint:     defaultEndpoint,
		timeout:      defaultTimeout,
		ocrEnabled:   true,
		imageRefMode: ImageRefModePlaceholder,
		formats:      defaultFormats,
	}
	for _, opt := range opts {
		opt(&o)
	}
	if o.httpClient == nil {
		o.httpClient = &http.Client{Timeout: o.timeout}
	}
	return &Extractor{opts: o}
}

// Extract converts the given data by uploading it to Docling Serve.
// 将给定数据上传到 Docling Serve 并转换。
func (e *Extractor) Extract(ctx context.Context, data []byte, opts ...extractor.Option) (*extractor.Result, error) {
	return e.ExtractFromReader(ctx, bytes.NewReader(data), opts...)
}

// ExtractFromReader converts content from a reader by uploading to Docling Serve.
// 将输入流中的内容上传到 Docling Serve 并转换。
func (e *Extractor) ExtractFromReader(ctx context.Context, r io.Reader, opts ...extractor.Option) (*extractor.Result, error) {
	eopts := extractor.ApplyOptions(opts...)
	return e.doFileConvert(ctx, r, eopts)
}

// SupportedFormats returns the file extensions this extractor handles.
// 返回此提取器支持的扩展名。
func (e *Extractor) SupportedFormats() []string {
	return e.opts.formats
}

// Close releases resources. Docling extractor is stateless, so this is a no-op.
// 释放资源；此提取器无状态，无需实际清理。
func (e *Extractor) Close() error {
	return nil
}
