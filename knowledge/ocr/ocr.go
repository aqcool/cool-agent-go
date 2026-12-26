// Package ocr provides OCR (Optical Character Recognition) interfaces and implementations.
// ocr 包提供光学字符识别（OCR）的接口和实现。
package ocr

import (
	"context"
	"io"
)

// Extractor defines the core interface for text extraction from images.
// Extractor 定义从图像提取文字的核心接口。
type Extractor interface {
	// ExtractText extracts text from image data.
	// Returns the recognized text and any error encountered.
	// ExtractText 从图像数据中提取文字，返回识别结果和遇到的错误。
	ExtractText(ctx context.Context, imageData []byte, opts ...Option) (string, error)

	// ExtractTextFromReader extracts text from an image reader.
	// ExtractTextFromReader 从图像输入流中提取文字。
	ExtractTextFromReader(ctx context.Context, reader io.Reader, opts ...Option) (string, error)

	// Close releases any resources held by the OCR engine.
	// Close 释放 OCR 引擎占用的资源。
	Close() error
}

// Option defines a function type for configuring OCR operations.
// Option 是配置 OCR 操作的函数类型。
type Option func(*Options)

// Options holds runtime options for OCR operations.
// Options 保存 OCR 操作的运行时选项。
type Options struct {
	// Custom options can be added here in the future
	// For example:
	// - Language override
	// - Confidence threshold override
	// - Preprocessing flags
	// - Output format
	// 将来可在此添加自定义选项，例如覆盖语言或置信度阈值、设置预处理参数或指定输出格式。
}
