// Package infinity provides a Reranker implementation compatible with Infinity.
// 提供兼容 Infinity 的重排器。
package infinity

import (
	"context"
	"errors"
	"net/http"

	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/reranker/internal/httpclient"
	"github.com/aqcool/cool-agent-go/log"
)

var (
	// errEndpointEmpty is returned when the endpoint is empty.
	// 端点为空时返回此错误。
	errEndpointEmpty = errors.New("infinity endpoint cannot be empty")
)

// Reranker implements Reranker using a self-hosted Infinity/TEI instance.
// 通过自托管的 Infinity 或 TEI 实例重排。
type Reranker struct {
	endpoint   string             `desc:"服务端点"`
	apiKey     string             `desc:"服务访问密钥"`
	modelName  string             `desc:"模型名称"`
	topN       int                `desc:"保留的前几项"`
	httpClient *httpclient.Client `desc:"发送请求的 HTTP 客户端"`
}

// Option configures Reranker.
// 配置重排器。
type Option func(*Reranker)

// WithAPIKey sets the API key (optional for self-hosted).
// 设置 API 密钥，自托管时可选。
func WithAPIKey(key string) Option {
	return func(r *Reranker) {
		r.apiKey = key
	}
}

// WithModel sets the model name (optional, depends on server config).
// 设置模型名称，是否必需取决于服务端配置。
func WithModel(model string) Option {
	return func(r *Reranker) {
		r.modelName = model
	}
}

// WithTopN sets the TopN.
// 设置保留的结果数。
func WithTopN(n int) Option {
	return func(r *Reranker) {
		r.topN = n
	}
}

// WithHTTPClient sets a custom HTTP client.
// 设置自定义 HTTP 客户端。
func WithHTTPClient(client *http.Client) Option {
	return func(r *Reranker) {
		r.httpClient = httpclient.NewClient(client)
	}
}

// WithEndpoint sets the endpoint URL.
// 设置服务端点 URL。
func WithEndpoint(endpoint string) Option {
	return func(r *Reranker) {
		r.endpoint = endpoint
	}
}

// New creates a new Infinity reranker.
// 创建 Infinity 重排器。
func New(opts ...Option) (*Reranker, error) {
	r := &Reranker{
		topN:       -1,
		httpClient: httpclient.NewClient(nil),
	}
	for _, opt := range opts {
		opt(r)
	}
	if r.endpoint == "" {
		return nil, errEndpointEmpty
	}
	return r, nil
}

// Rerank implements the Reranker interface.
// 实现重排器接口。
func (r *Reranker) Rerank(
	ctx context.Context,
	query *reranker.Query,
	results []*reranker.Result,
) ([]*reranker.Result, error) {
	if len(results) == 0 {
		return results, nil
	}

	docs := make([]string, len(results))
	for i, res := range results {
		if res.Document != nil {
			docs[i] = res.Document.Content
		} else {
			log.WarnfContext(ctx, "infinity reranker: result[%d].Document is nil", i)
		}
	}

	req := httpclient.RerankRequest{
		Model:     r.modelName,
		Query:     query.FinalQuery,
		Documents: docs,
		TopN:      r.topN,
	}

	reranked, err := r.httpClient.Rerank(ctx, r.endpoint, r.apiKey, req, results)
	if err != nil {
		return nil, err
	}

	if r.topN > 0 && len(reranked) > r.topN {
		reranked = reranked[:r.topN]
	}
	return reranked, nil
}
