// Package docbolt 提供 DocBolt HTTP 客户端和文档布局转换。
package docbolt

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Client 可独立用于 OCR，也可以通过 Parse 获取知识库布局。
type Client struct {
	endpoint     string
	httpClient   *http.Client
	timeout      *time.Duration
	formats      []string
	parseOptions ParseOptions
}

// New 创建 HTTP 客户端，默认连接本机 Docker 服务。
func New(opts ...Option) *Client {
	c := &Client{
		endpoint:   "http://localhost:8000",
		httpClient: http.DefaultClient,
		formats:    []string{".pdf", ".png", ".jpg", ".jpeg", ".tiff", ".tif", ".bmp", ".webp"},
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.timeout != nil {
		client := *c.httpClient
		client.Timeout = *c.timeout
		c.httpClient = &client
	}
	return c
}

// SupportedFormats 返回带点的文件扩展名。
func (c *Client) SupportedFormats() []string { return slices.Clone(c.formats) }

// Health 检查服务是否在线。
func (c *Client) Health(ctx context.Context) error { return c.probe(ctx, "/health") }

// Live 检查服务进程是否存活。
func (c *Client) Live(ctx context.Context) error { return c.probe(ctx, "/health/live") }

// Metrics 读取服务的 Prometheus 指标。
func (c *Client) Metrics(ctx context.Context) (string, error) {
	resp, err := c.request(ctx, http.MethodGet, "/metrics", nil, "", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// Profile 返回 CPU 服务的性能统计。
func (c *Client) Profile(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := c.decode(ctx, http.MethodGet, "/profile", nil, "", nil, &result)
	return result, err
}

// Ready 检查服务是否已可接收请求。
func (c *Client) Ready(ctx context.Context) (bool, error) {
	err := c.probe(ctx, "/health/ready")
	var e *Error
	if errors.As(err, &e) && e.StatusCode == http.StatusServiceUnavailable {
		return false, nil
	}
	return err == nil, err
}

// Capabilities 查询当前部署支持的模型、参数及限制。
func (c *Client) Capabilities(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := c.decode(ctx, http.MethodGet, "/capabilities", nil, "", nil, &result)
	return result, err
}

// 原生识别不依赖本地解码器，尺寸未知时转换结果只保留页码。
func (p *Page) readSize(r io.Reader) {
	if p.Width > 0 && p.Height > 0 {
		return
	}
	cfg, _, err := image.DecodeConfig(io.LimitReader(r, 1<<20))
	if err == nil {
		p.Width, p.Height = cfg.Width, cfg.Height
	}
}

// Recognize 识别编码后的单张图片。原始行和词坐标均为像素坐标。
func (c *Client) Recognize(ctx context.Context, r io.Reader, o Options) (*Page, error) {
	// 单图接口通常不返回尺寸。只读取图像头，随后把已读字节拼回上传流。
	var header bytes.Buffer
	page := &Page{}
	page.readSize(io.TeeReader(r, &header))
	err := c.decode(ctx, http.MethodPost, "/ocr/raw", o.query(), "application/octet-stream", io.MultiReader(&header, r), page)
	if err != nil {
		return nil, err
	}
	return page, nil
}

// RecognizeBase64 通过 JSON 接口识别已有的 Base64 图片。
func (c *Client) RecognizeBase64(ctx context.Context, encoded string, o Options) (*Page, error) {
	data, err := json.Marshal(map[string]string{"image": encoded})
	if err != nil {
		return nil, err
	}
	var result Page
	result.readSize(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	err = c.decode(ctx, http.MethodPost, "/ocr", o.query(), "application/json", bytes.NewReader(data), &result)
	return &result, err
}

// RecognizePixels 直接识别未编码的像素数据。
func (c *Client) RecognizePixels(ctx context.Context, r io.Reader, width, height, channels int, o Options) (*Page, error) {
	q := o.query()
	q.Set("width", strconv.Itoa(width))
	q.Set("height", strconv.Itoa(height))
	q.Set("channels", strconv.Itoa(channels))
	result := &Page{Width: width, Height: height}
	err := c.decode(ctx, http.MethodPost, "/ocr/pixels", q, "application/octet-stream", r, result)
	return result, err
}

// RecognizeBatch 批量识别图片。单图失败由结果中的 Errors 指示。
func (c *Client) RecognizeBatch(ctx context.Context, images [][]byte, o Options) (*BatchResult, error) {
	data, err := json.Marshal(map[string][][]byte{"images": images})
	if err != nil {
		return nil, err
	}
	var result BatchResult
	err = c.decode(ctx, http.MethodPost, "/ocr/batch", o.query(), "application/json", bytes.NewReader(data), &result)
	if err != nil {
		return nil, err
	}
	if len(result.Results) != len(images) || len(result.Errors) != len(images) {
		return nil, fmt.Errorf("docbolt: incomplete batch response")
	}
	for i, p := range result.Results {
		if p != nil {
			p.readSize(bytes.NewReader(images[i]))
		}
	}
	return &result, nil
}

// RecognizePDF 解析整份 PDF，保留原生布局、图像或 Markdown。
func (c *Client) RecognizePDF(ctx context.Context, r io.Reader, o PDFOptions) (*PDFResult, error) {
	resp, err := c.request(ctx, http.MethodPost, "/ocr/pdf", o.query(), "application/pdf", r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result PDFResult
	if o.Markdown && !o.AsPages {
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		result.Markdown = string(b)
	} else if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

// Markdown 直接导出图片对应的 Markdown，包含内嵌图片。
func (c *Client) Markdown(ctx context.Context, r io.Reader, o Options) (string, error) {
	resp, err := c.request(ctx, http.MethodPost, "/ocr/markdown", o.query(), "application/octet-stream", r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// InferRegion 用指定后端识别表格或公式截图，backend 可传名称或后端配置。
func (c *Client) InferRegion(ctx context.Context, img []byte, modality string, backend any) (json.RawMessage, error) {
	data, err := json.Marshal(map[string]any{"image": img, "modality": modality, "backend": backend})
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = c.decode(ctx, http.MethodPost, "/infer", nil, "application/json", bytes.NewReader(data), &result)
	return result, err
}
