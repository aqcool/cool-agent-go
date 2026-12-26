package docbolt

import (
	"net/http"
	"time"
)

type options struct {
	endpoint   string        `desc:"服务端点"`
	httpClient *http.Client  `desc:"发送请求的 HTTP 客户端"`
	timeout    time.Duration `desc:"超时时间"`
	formats    []string      `desc:"支持的格式"`
}

var defaultFormats = []string{
	".pdf",
	".png",
	".jpg",
	".jpeg",
	".tiff",
	".tif",
	".bmp",
}

type Option func(*options)

func WithEndpoint(endpoint string) Option {
	return func(o *options) {
		o.endpoint = endpoint
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(o *options) {
		o.httpClient = client
	}
}

func WithTimeout(d time.Duration) Option {
	return func(o *options) {
		o.timeout = d
	}
}

// 覆盖默认支持的扩展名集合。
func WithFormats(formats []string) Option {
	return func(o *options) {
		o.formats = formats
	}
}
