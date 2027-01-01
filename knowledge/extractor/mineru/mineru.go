// Package mineru 提供 MinerU 4.1+ 的 HTTP 客户端和结构化文档转换。
package mineru

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client 可独立操作原生任务，也可通过 Parse 获得知识库布局。
type Client struct {
	endpoint    string
	apiKey      string
	httpClient  *http.Client
	interval    time.Duration
	options     Options
	limits      Limits
	base        *url.URL
	endpointErr error
	protocol    string
	model       string
}

// New 默认使用本机 Tasks 服务。用调用方的 context 控制整个解析过程的截止时间。
func New(opts ...Option) *Client {
	c := &Client{endpoint: "http://localhost:8000", httpClient: http.DefaultClient, interval: 2 * time.Second}
	for _, opt := range opts {
		opt(c)
	}
	c.initHTTP()
	return c
}

// Health 返回服务健康状态和运行环境。
func (c *Client) Health(ctx context.Context) (json.RawMessage, error) { return c.getRaw(ctx, "health") }

// Models 返回模型列表。
func (c *Client) Models(ctx context.Context) (json.RawMessage, error) { return c.getRaw(ctx, "models") }

// Model 返回指定模型的描述。
func (c *Client) Model(ctx context.Context, id string) (json.RawMessage, error) {
	return c.getRaw(ctx, "models/"+url.PathEscape(id))
}

// Tiers 返回服务支持的解析档位。
func (c *Client) Tiers(ctx context.Context) (json.RawMessage, error) { return c.getRaw(ctx, "tiers") }

// Usage 返回用量和部署限制。
func (c *Client) Usage(ctx context.Context) (json.RawMessage, error) { return c.getRaw(ctx, "usage") }

// FileInfo 返回服务端文件元数据。
func (c *Client) FileInfo(ctx context.Context, id string) (json.RawMessage, error) {
	return c.getRaw(ctx, "files/"+url.PathEscape(id))
}

// Download 下载可信服务返回的 result_url，不应直接传入用户提供的地址。调用方负责关闭返回流。
func (c *Client) Download(ctx context.Context, resultURL string) (io.ReadCloser, error) {
	resp, err := c.request(ctx, http.MethodGet, resultURL, nil, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// FileContent 按文件 ID 下载已生成的产物。调用方负责关闭返回流。
func (c *Client) FileContent(ctx context.Context, id string) (io.ReadCloser, error) {
	return c.Download(ctx, c.endpoint+"/v1/files/"+url.PathEscape(id)+"/content")
}
