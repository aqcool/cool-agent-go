//go:build tesseract
// +build tesseract

// Package tesseract provides Tesseract OCR engine implementation.
// 提供 Tesseract OCR 引擎实现。
package tesseract

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/otiai10/gosseract/v2"
)

// Extractor implements OCR using Tesseract OCR with a client pool for concurrent processing.
// 1. Install Tesseract: apt-get install tesseract-ocr libtesseract-dev
// 2. Add dependency: go get github.com/otiai10/gosseract/v2
//
// Note: This engine uses a sync.Pool to support true concurrent OCR processing.
// 按上述命令安装 Tesseract 和 Go 依赖，提取器通过 sync.Pool 复用客户端以并发识别图像。
type Extractor struct {
	pool   *sync.Pool `desc:"实例池"`
	config *options   `desc:"配置参数"`
}

// New creates a new Tesseract OCR Extractor with a client pool for concurrent processing.
// 创建带客户端池、支持并发识别的提取器。
func New(opts ...Option) (*Extractor, error) {
	cfg := &options{
		language:            "eng",
		confidenceThreshold: 60.0,
		pageSegMode:         3,
	}

	// Apply user options
	// 应用用户选项。
	for _, opt := range opts {
		opt(cfg)
	}

	// Validate configuration by creating a test client
	// 创建测试客户端校验配置。
	testClient := gosseract.NewClient()
	if cfg.language != "" {
		if err := testClient.SetLanguage(cfg.language); err != nil {
			testClient.Close()
			return nil, fmt.Errorf("failed to set language %q: %w", cfg.language, err)
		}
	}
	if cfg.pageSegMode > 0 {
		if err := testClient.SetPageSegMode(gosseract.PageSegMode(cfg.pageSegMode)); err != nil {
			testClient.Close()
			return nil, fmt.Errorf("failed to set page segmentation mode %d: %w", cfg.pageSegMode, err)
		}
	}
	testClient.Close()

	// Create client pool
	// 创建客户端池。
	pool := &sync.Pool{
		New: func() any {
			client := gosseract.NewClient()

			// Configure client with validated settings
			// 使用已验证的设置配置客户端。
			if cfg.language != "" {
				// Already validated above
				// 上面已完成校验。
				_ = client.SetLanguage(cfg.language)
			}
			if cfg.pageSegMode > 0 {
				// Already validated above
				// 上面已完成校验。
				_ = client.SetPageSegMode(gosseract.PageSegMode(cfg.pageSegMode))
			}

			return client
		},
	}

	return &Extractor{
		pool:   pool,
		config: cfg,
	}, nil
}

// ExtractText extracts text from image data using Tesseract with concurrent processing support.
// The operation respects the context's deadline and cancellation.
// opts are reserved for future extensions (e.g., runtime language override, preprocessing flags).
// 并发识别图像中的文字，遵循上下文的截止时间和取消信号；选项预留给运行时语言覆盖、预处理等扩展。
func (e *Extractor) ExtractText(ctx context.Context, imageData []byte, opts ...ocr.Option) (string, error) {
	if e.pool == nil {
		return "", fmt.Errorf("Tesseract client pool not initialized")
	}

	// Get a client from the pool
	// 从池中获取客户端。
	client := e.pool.Get().(*gosseract.Client)
	defer e.pool.Put(client)

	// Use goroutine to support context cancellation
	// 用独立协程支持上下文取消。
	type result struct {
		text string `desc:"文本内容"`
		err  error  `desc:"错误"`
	}

	// Use buffered channel (size 1) to prevent goroutine leak
	// 使用容量为 1 的缓冲通道，避免协程泄漏。
	resultCh := make(chan result, 1)

	go func() {
		text, err := e.extractTextWithConfidence(client, imageData)
		resultCh <- result{text, err}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-resultCh:
		return res.text, res.err
	}
}

// extractTextWithConfidence performs the actual OCR operation with confidence filtering.
// 执行文字识别并按置信度过滤。
func (e *Extractor) extractTextWithConfidence(client *gosseract.Client, imageData []byte) (string, error) {
	// Set image data
	// 设置图像数据。
	if err := client.SetImageFromBytes(imageData); err != nil {
		return "", fmt.Errorf("failed to set image: %w", err)
	}

	// Extract text
	// 提取文本。
	text, err := client.Text()
	if err != nil {
		return "", fmt.Errorf("failed to extract text: %w", err)
	}
	text = strings.TrimSpace(text)

	// Skip confidence check if threshold is disabled
	// 未启用阈值时跳过置信度检查。
	if e.config.confidenceThreshold <= 0 {
		return text, nil
	}

	// Apply confidence filtering
	// 按置信度过滤。
	boxes, err := client.GetBoundingBoxes(gosseract.RIL_WORD)
	if err != nil {
		// Cannot get confidence scores, fail the operation
		// 无法获取置信度时返回失败。
		return "", fmt.Errorf("failed to get confidence scores: %w", err)
	}

	if len(boxes) == 0 {
		// No text detected
		// 未检测到文字。
		return "", nil
	}

	// Calculate average confidence
	// 计算平均置信度。
	var totalConfidence float64
	for _, box := range boxes {
		totalConfidence += box.Confidence
	}
	avgConfidence := totalConfidence / float64(len(boxes))

	// Reject if confidence is too low
	// 置信度过低时拒绝结果。
	if avgConfidence < e.config.confidenceThreshold {
		return "", fmt.Errorf("OCR confidence too low: %.2f%% < %.2f%% threshold",
			avgConfidence, e.config.confidenceThreshold)
	}

	return text, nil
}

// ExtractTextFromReader extracts text from an image reader.
// 从图像输入流中提取文字。
func (e *Extractor) ExtractTextFromReader(ctx context.Context, reader io.Reader, opts ...ocr.Option) (string, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return "", fmt.Errorf("failed to read image data: %w", err)
	}
	return e.ExtractText(ctx, data, opts...)
}

// Close releases resources held by the Tesseract Extractor.
// It's the caller's responsibility to ensure no concurrent ExtractText calls are in progress.
// 释放提取器资源，调用方须确保没有正在进行的并发识别调用。
func (e *Extractor) Close() error {
	if e.pool == nil {
		return nil
	}

	// Note: sync.Pool doesn't provide a way to iterate and close all pooled clients.
	// Clients will be garbage collected when the pool is no longer referenced.
	// For immediate cleanup, we can create a temporary pool to force client closure.
	// However, in practice, this is not critical as gosseract clients are lightweight.
	// sync.Pool 不支持遍历并关闭所有客户端，解除引用后可由垃圾回收器回收；客户端较轻量，通常无须额外强制清理。

	// Clear the pool reference to allow GC
	// 清除池引用以允许垃圾回收。
	e.pool = nil
	return nil
}
