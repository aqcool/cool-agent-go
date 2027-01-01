package mineru

import (
	"net/http"
	"strings"
	"time"
)

// Option 配置 MinerU 客户端。
type Option func(*Client)

// WithEndpoint 指定服务根地址，不包含 /v1。
func WithEndpoint(endpoint string) Option {
	return func(c *Client) { c.endpoint = strings.TrimRight(endpoint, "/") }
}

// WithAPIKey 设置同源 API 请求的 Bearer 令牌。
func WithAPIKey(key string) Option { return func(c *Client) { c.apiKey = key } }

// WithHTTPClient 设置调用方的 HTTP 客户端。
func WithHTTPClient(client *http.Client) Option { return func(c *Client) { c.httpClient = client } }

// WithPollInterval 设置任务查询间隔，默认两秒。
func WithPollInterval(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.interval = d
		}
	}
}

// WithFileParse 让 Parse 连接单独部署的 file-parse 服务。
func WithFileParse() Option { return func(c *Client) { c.protocol = "file" } }

// ParseOptions 配置布局解析。原生文件导出格式由任务或单文件请求指定。
type ParseOptions struct {
	Tier      string `desc:"解析档位"`
	OCRMode   string `desc:"文字识别模式"`
	PageRange string `desc:"PDF 页范围"`
}

// WithParseOptions 设置 Parse 使用的参数，保留包含布局的默认导出格式。
func WithParseOptions(o ParseOptions) Option {
	return func(c *Client) {
		c.options = Options{Tier: o.Tier, OCRMode: o.OCRMode, PageRange: o.PageRange}
	}
}

// Limits 限制布局转换消耗的资源。未设或非正值使用默认上限。
type Limits struct {
	MaxPages        int   `desc:"最大原文页码，默认 100 万"`
	MaxContentBytes int64 `desc:"布局 JSON 解压字节上限，默认 128 MiB"`
	MaxImageBytes   int64 `desc:"单张图片字节上限，默认 128 MiB"`
}

// WithLimits 配置 Parse 读取 MinerU 归档时的资源上限。
func WithLimits(l Limits) Option { return func(c *Client) { c.limits = l } }

func (l Limits) withDefaults() Limits {
	if l.MaxPages <= 0 {
		l.MaxPages = 1_000_000
	}
	if l.MaxContentBytes <= 0 {
		l.MaxContentBytes = 128 << 20
	}
	if l.MaxImageBytes <= 0 {
		l.MaxImageBytes = 128 << 20
	}
	return l
}
