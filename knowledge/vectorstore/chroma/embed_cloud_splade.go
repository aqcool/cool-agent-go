package chroma

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Default Cloud sparse embedding service, mirroring the official clients'
// ChromaCloudSpladeEmbeddingFunction.
// 默认云端稀疏向量服务，与官方客户端的云端 SPLADE 实现一致。
const (
	defaultSpladeBaseURL = "https://embed.trychroma.com"
	defaultSpladeModel   = "prithivida/Splade_PP_en_v1"
	spladeRequestTimeout = 60 * time.Second
	spladeMaxErrorBody   = 4 << 10
	// spladeMaxRedirects mirrors net/http's default redirect limit. A custom
	// CheckRedirect disables that default, so the limit must be enforced here.
	// 自定义重定向检查会禁用标准库默认次数限制，因此在此实施相同限制。
	spladeMaxRedirects = 10
)

// CloudSpladeEmbedder is a SparseEmbedder backed by Chroma Cloud's hosted
// SPLADE API; documents and queries share one vector space. It is immutable and
// safe for concurrent use. Each write and keyword or hybrid search makes one
// hosted call per text, subject to the account's rate limits. The model is
// English-focused; other languages need a custom SparseEmbedder.
// 使用 Chroma Cloud 托管的 SPLADE 服务，文档和查询共享向量空间。实例不可变且并发安全；写入、关键词或混合检索时每段文本调用一次，受账号限流。模型侧重英语，其他语言应自定义向量化器。
type CloudSpladeEmbedder struct {
	baseURL   string            `desc:"服务基础地址"`
	apiKey    string            `desc:"服务访问密钥"`
	model     string            `desc:"模型"`
	transport http.RoundTripper `desc:"网络传输层"`

	httpClient *http.Client `desc:"发送请求的 HTTP 客户端"`
}

var _ SparseEmbedder = (*CloudSpladeEmbedder)(nil)

// CloudSpladeOption configures a CloudSpladeEmbedder.
// 配置云端 SPLADE 向量化器。
type CloudSpladeOption func(*CloudSpladeEmbedder)

// NewCloudSpladeEmbedder constructs a Cloud SPLADE embedder authenticated
// with a Chroma Cloud API key. It returns an error when the key is empty.
// 用 Chroma Cloud API 密钥创建向量化器，密钥为空时报错。
func NewCloudSpladeEmbedder(apiKey string, opts ...CloudSpladeOption) (*CloudSpladeEmbedder, error) {
	e := &CloudSpladeEmbedder{
		baseURL: defaultSpladeBaseURL,
		apiKey:  strings.TrimSpace(apiKey),
		model:   defaultSpladeModel,
	}
	for _, opt := range opts {
		opt(e)
	}
	if e.apiKey == "" {
		return nil, fmt.Errorf("chroma: cloud splade embedder requires an API key")
	}
	if e.baseURL == "" {
		return nil, fmt.Errorf("chroma: cloud splade embedder requires a base URL")
	}
	// Redirect handling always stays with this package; only the transport is
	// caller-configurable.
	// 调用方只能配置传输层，重定向始终由本包管理。
	e.httpClient = defaultSpladeHTTPClient()
	if e.transport != nil {
		e.httpClient.Transport = e.transport
	}
	return e, nil
}

// spladeTokenHeader carries the Chroma Cloud API key.
// 携带云端 API 密钥的请求头。
const spladeTokenHeader = "X-Chroma-Token"

// defaultSpladeHTTPClient strips the API key on cross-origin redirects and
// bounds the hop count, which a custom CheckRedirect otherwise disables.
// 跨源重定向时移除密钥，并补上自定义重定向检查禁用的跳转次数限制。
func defaultSpladeHTTPClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= spladeMaxRedirects {
				return fmt.Errorf("chroma: stopped after %d redirects", spladeMaxRedirects)
			}
			if len(via) > 0 {
				origin := via[0].URL
				if strings.EqualFold(req.URL.Scheme, origin.Scheme) &&
					strings.EqualFold(req.URL.Host, origin.Host) {
					return nil
				}
			}
			req.Header.Del(spladeTokenHeader)
			return nil
		},
	}
}

// WithSpladeBaseURL overrides the embedding service address. It is primarily
// useful for tests and private deployments of the embedding service.
// 覆盖向量服务地址，主要用于测试和私有部署。
func WithSpladeBaseURL(url string) CloudSpladeOption {
	return func(e *CloudSpladeEmbedder) {
		e.baseURL = strings.TrimRight(strings.TrimSpace(url), "/")
	}
}

// WithSpladeModel overrides the embedding model sent in the
// x-chroma-embedding-model header; the account must have access to it.
// 覆盖请求头指定的模型，账号必须有权访问。
func WithSpladeModel(model string) CloudSpladeOption {
	return func(e *CloudSpladeEmbedder) {
		if m := strings.TrimSpace(model); m != "" {
			e.model = m
		}
	}
}

// WithSpladeTransport sets the transport for embedding requests, for custom
// proxies, TLS, timeouts, or tracing. A nil transport keeps the default. The
// redirect policy always stays with this package.
// 设置代理、TLS、超时或追踪所用的传输层，nil 保留默认值，重定向策略仍由本包管理。
func WithSpladeTransport(rt http.RoundTripper) CloudSpladeOption {
	return func(e *CloudSpladeEmbedder) {
		if rt != nil {
			e.transport = rt
		}
	}
}

// EmbedDocument returns the hosted sparse encoding of a stored document.
// 返回托管服务生成的文档稀疏编码。
func (e *CloudSpladeEmbedder) EmbedDocument(ctx context.Context, text string) (SparseVector, error) {
	return e.embed(ctx, text)
}

// functionDeclaration reports the registry name and config written into
// auto-created schemas, mirroring the official clients.
// 返回写入自动创建模式的注册名和配置，与官方客户端一致。
func (e *CloudSpladeEmbedder) functionDeclaration() (string, map[string]any) {
	return "chroma-cloud-splade", map[string]any{
		// api_key_env_var mirrors the official function's default; the Go
		// adapter reads the key from options instead of this variable.
		// 环境变量名与官方默认值一致，但 Go 适配器从选项读取密钥。
		"api_key_env_var": "CHROMA_API_KEY",
		"model":           e.model,
		"include_tokens":  false,
	}
}

// EmbedQuery returns the hosted sparse encoding of a search query. It uses
// the same service and model as EmbedDocument.
// 与文档编码共用服务和模型，返回查询稀疏编码。
func (e *CloudSpladeEmbedder) EmbedQuery(ctx context.Context, text string) (SparseVector, error) {
	return e.embed(ctx, text)
}

// spladeRequest is the embed_sparse payload, matching the official client.
// 与官方客户端一致的稀疏编码请求体。
type spladeRequest struct {
	Texts       []string `json:"texts" desc:"待处理文本"`
	Task        string   `json:"task" desc:"任务类型"`
	Target      string   `json:"target" desc:"目标对象"`
	FetchTokens string   `json:"fetch_tokens" desc:"是否获取令牌信息"`
}

// spladeResponse is the embed_sparse response.
// 稀疏编码接口的响应。
type spladeResponse struct {
	Embeddings []struct {
		Indices []int     `json:"indices" desc:"稀疏向量索引"`
		Values  []float64 `json:"values" desc:"稀疏向量分量值"`
	} `json:"embeddings" desc:"嵌入向量列表"`
	NumTokens int `json:"num_tokens" desc:"令牌数量"`
}

// embed requests the hosted sparse encoding of one text.
// 向托管服务请求单段文本的稀疏编码。
func (e *CloudSpladeEmbedder) embed(ctx context.Context, text string) (SparseVector, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, spladeRequestTimeout)
		defer cancel()
	}
	payload, err := json.Marshal(spladeRequest{
		Texts:       []string{text},
		FetchTokens: "false",
	})
	if err != nil {
		return SparseVector{}, fmt.Errorf("chroma: encode splade request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/embed_sparse", bytes.NewReader(payload))
	if err != nil {
		return SparseVector{}, fmt.Errorf("chroma: build splade request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set(spladeTokenHeader, e.apiKey)
	req.Header.Set("x-chroma-embedding-model", e.model)
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return SparseVector{}, fmt.Errorf("chroma: splade request: %w", err)
	}
	if resp == nil || resp.Body == nil {
		return SparseVector{}, fmt.Errorf("chroma: splade request: HTTP client returned an empty response")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, spladeMaxErrorBody))
		return SparseVector{}, fmt.Errorf(
			"chroma: splade request: status %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(body)),
		)
	}
	var out spladeResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return SparseVector{}, fmt.Errorf("chroma: decode splade response: %w", err)
	}
	if len(out.Embeddings) != 1 {
		return SparseVector{}, fmt.Errorf(
			"chroma: splade response returned %d embeddings for 1 text",
			len(out.Embeddings),
		)
	}
	return spladeVector(out.Embeddings[0].Indices, out.Embeddings[0].Values)
}

// spladeVector validates an index/value pair and returns a sorted
// SparseVector. Duplicate indices are merged by summing their values.
// 校验索引和权重并返回排序后的稀疏向量，重复索引的权重相加。
func spladeVector(indices []int, values []float64) (SparseVector, error) {
	if len(indices) != len(values) {
		return SparseVector{}, fmt.Errorf(
			"chroma: splade response has %d indices and %d values",
			len(indices),
			len(values),
		)
	}
	pairs := make([][2]float64, len(indices))
	for i, index := range indices {
		if index < 0 || int64(index) > 1<<31-1 {
			return SparseVector{}, fmt.Errorf("chroma: splade response has invalid index %d", index)
		}
		pairs[i] = [2]float64{float64(index), values[i]}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i][0] < pairs[j][0] })
	out := SparseVector{Indices: make([]int, 0, len(pairs)), Values: make([]float64, 0, len(pairs))}
	for _, pair := range pairs {
		if n := len(out.Indices); n > 0 && out.Indices[n-1] == int(pair[0]) {
			out.Values[n-1] += pair[1]
			continue
		}
		out.Indices = append(out.Indices, int(pair[0]))
		out.Values = append(out.Values, pair[1])
	}
	return out, nil
}
