// Package cohere provides a Reranker implementation using Cohere's Rerank API.
// 通过 Cohere 的重排 API 实现重排器。
package cohere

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
	errEndpointEmpty = errors.New("cohere endpoint cannot be empty")
)

const (
	defaultCohereEndpoint = "https://api.cohere.ai/v1/rerank"
	defaultCohereModel    = "rerank-english-v3.0"
)

// Reranker implements Reranker using Cohere's API.
// 调用 Cohere API 对结果重排。
type Reranker struct {
	apiKey     string             `desc:"服务访问密钥"`
	modelName  string             `desc:"模型名称"`
	endpoint   string             `desc:"服务端点"`
	topN       int                `desc:"保留的前几项"`
	httpClient *httpclient.Client `desc:"发送请求的 HTTP 客户端"`
}

// Option configures Reranker.
// 配置重排器。
type Option func(*Reranker)

// WithModel sets the model name.
// 设置模型名称。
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

// WithAPIKey sets the API key.
// 设置 API 密钥。
func WithAPIKey(key string) Option {
	return func(r *Reranker) {
		r.apiKey = key
	}
}

// WithEndpoint sets the endpoint URL.
// 设置服务端点 URL。
func WithEndpoint(url string) Option {
	return func(r *Reranker) {
		r.endpoint = url
	}
}

// New creates a new Cohere reranker.
// 创建 Cohere 重排器。
func New(opts ...Option) (*Reranker, error) {
	r := &Reranker{
		endpoint:   defaultCohereEndpoint,
		modelName:  defaultCohereModel,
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
			log.WarnfContext(ctx, "cohere reranker: result[%d].Document is nil", i)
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

	// Apply TopN locally as a safeguard, though API handles it too
	// 即使 API 已限制数量，本地仍按 TopN 截取结果。
	if r.topN > 0 && len(reranked) > r.topN {
		reranked = reranked[:r.topN]
	}
	return reranked, nil
}
