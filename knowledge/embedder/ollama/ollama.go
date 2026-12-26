// Package ollama provides Ollama embedder implementation.
// ollama 包实现 Ollama 嵌入器。
package ollama

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ollama/ollama/api"

	itelemetry "github.com/aqcool/cool-agent-go/internal/telemetry"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/telemetry/trace"
)

// Verify that Embedder implements the embedder.Embedder interface.
// 检查嵌入器是否满足通用嵌入接口。
var _ embedder.Embedder = (*Embedder)(nil)

const (
	// DefaultModel is the default Ollama embedding model.
	// 默认 Ollama 嵌入模型。
	DefaultModel = "llama3.2:latest"

	// DefaultDimensions is the default embedding dimension.
	// 默认嵌入维数。
	DefaultDimensions = 1536

	// OllamaHost is the environment variable for the Ollama host.
	// 指定 Ollama 主机的环境变量。
	OllamaHost = "OLLAMA_HOST"
)

// Embedder implements the embedder.Embedder interface for Ollama API.
// 通过 Ollama 接口实现文本嵌入。
type Embedder struct {
	useEmbeddings bool           `desc:"是否使用嵌入向量"`
	model         string         `desc:"模型"`
	host          string         `desc:"主机地址"`
	httpClient    *http.Client   `desc:"发送请求的 HTTP 客户端"`
	options       map[string]any `desc:"配置选项"`
	keepAlive     time.Duration  `desc:"保持加载的时长"`
	client        *api.Client    `desc:"服务客户端"`
	truncate      *bool          `desc:"是否截断过长输入"`
	dimensions    int            `desc:"向量维数"`

	// for telemetry
	// 用于遥测。
	serverAddress *string `desc:"服务地址"`
	// for telemetry
	// 用于遥测。
	serverPort *int `desc:"服务端口"`
}

// Option represents a functional option for configuring the Embedder.
// 配置嵌入器的函数式选项。
type Option func(*Embedder)

// WithModel sets the embedding model to use.
// 设置使用的嵌入模型。
func WithModel(model string) Option {
	return func(e *Embedder) {
		e.model = model
	}
}

// WithHost sets the Ollama host.
// 设置 Ollama 主机。
func WithHost(host string) Option {
	return func(e *Embedder) {
		e.host = host
	}
}

// withHttpClient sets the HTTP client to use.
// The site is temporarily not open to the public, as we may implement injection of an internal http client.
// 指定 HTTP 客户端。考虑到后续可能注入内部客户端，暂不对外公开。
func withHttpClient(client *http.Client) Option {
	return func(e *Embedder) {
		e.httpClient = client
	}
}

// WithTruncate sets the truncate flag.
// 设置是否截断输入。
func WithTruncate(truncate bool) Option {
	return func(e *Embedder) {
		e.truncate = &truncate
	}
}

// WithUseEmbeddings enables the use of embeddings endpoint(/api/embeddings)
// default is false. means not using the /api/embeddings, but using /api/embed
// ref: https://github.com/ollama/ollama/blob/main/docs/api.md#generate-embedding
// 启用 /api/embeddings 接口。默认关闭，使用 /api/embed。
func WithUseEmbeddings() Option {
	return func(e *Embedder) {
		e.useEmbeddings = true
	}
}

// WithOptions sets the options to use.
// options: https://github.com/ollama/ollama/blob/main/docs/modelfile.mdx#valid-parameters-and-values
// 设置 Ollama 模型参数，可用参数和值见上方文档。
func WithOptions(options map[string]any) Option {
	return func(e *Embedder) {
		e.options = options
	}
}

// WithKeepAlive sets the keep-alive duration.
// 设置模型保持加载的时长。
func WithKeepAlive(keepAlive time.Duration) Option {
	return func(e *Embedder) {
		e.keepAlive = keepAlive
	}
}

// WithDimensions sets the number of dimensions for the embedding.
// 设置输出向量维数。
func WithDimensions(dimensions int) Option {
	return func(e *Embedder) {
		e.dimensions = dimensions
	}
}

// embedResponse is a wrapper around api.EmbedResponse that adds an additional field for the embeddings.
// source embeddings is [][]float32, we override it to [][]float64
// 包装嵌入响应，用二维 float64 切片代替原有的二维 float32 嵌入字段。
type embedResponse struct {
	api.EmbedResponse `desc:"嵌入服务的响应"`
	Embeddings        [][]float64 `json:"embeddings" desc:"嵌入向量列表"`
}

// New creates a new Ollama embedder with the given options.
// 按选项创建 Ollama 嵌入器。
func New(opts ...Option) *Embedder {
	defaultPort := "11434"
	e := &Embedder{
		host:       "http://localhost:11434",
		model:      DefaultModel,
		dimensions: DefaultDimensions,
		httpClient: http.DefaultClient,
	}
	if ollamaHost := os.Getenv(OllamaHost); ollamaHost != "" {
		e.host = ollamaHost
	}
	for _, opt := range opts {
		opt(e)
	}

	s := strings.TrimSpace(e.host)
	scheme, hostport, ok := strings.Cut(s, "://")
	switch {
	case !ok:
		scheme, hostport = "http", s
		if s == "ollama.com" {
			scheme, hostport = "https", "ollama.com:443"
		}
	case scheme == "http":
		defaultPort = "80"
	case scheme == "https":
		defaultPort = "443"
	}

	hostport, path, _ := strings.Cut(hostport, "/")
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = "127.0.0.1", defaultPort
		if ip := net.ParseIP(strings.Trim(hostport, "[]")); ip != nil {
			host = ip.String()
		} else if hostport != "" {
			host = hostport
		}
	}

	if n, err := strconv.ParseInt(port, 10, 32); err != nil || n > 65535 || n < 0 {
		port = defaultPort
	}
	n, _ := strconv.ParseInt(port, 10, 32)
	portInt := int(n)
	e.serverAddress, e.serverPort = &host, &portInt

	baseURL := &url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(host, port),
		Path:   path,
	}
	e.host = fmt.Sprintf("%s://%s", scheme, baseURL.Host)
	e.client = api.NewClient(baseURL, e.httpClient)
	return e
}

// GetEmbedding implements the embedder.Embedder interface.
// It generates an embedding vector for the given text
// 实现嵌入接口，为指定文本生成向量。
func (e *Embedder) GetEmbedding(ctx context.Context, text string) ([]float64, error) {
	response, err := e.response(ctx, text)
	if err != nil {
		return nil, err
	}
	if len(response.Embeddings) == 0 {
		log.WarnContext(ctx, "received empty embedding response from Ollama API")
		return []float64{}, nil
	}

	embedding := response.Embeddings[0]
	if len(embedding) == 0 {
		log.WarnContext(ctx, "received empty embedding vector from Ollama API")
		return []float64{}, nil
	}
	return embedding, nil
}

// GetEmbeddingWithUsage implements the embedder.Embedder interface.
// It generates an embedding vector for the given text and returns usage information.
// 为指定文本生成向量并返回用量。
func (e *Embedder) GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error) {
	response, err := e.response(ctx, text)
	if err != nil {
		return nil, nil, err
	}

	if len(response.Embeddings) == 0 {
		log.WarnContext(ctx, "received empty embedding response from Ollama API")
		return []float64{}, nil, nil
	}

	embedding := response.Embeddings[0]
	if len(embedding) == 0 {
		log.WarnContext(ctx, "received empty embedding vector from Ollama API")
		return []float64{}, nil, nil
	}

	usage := make(map[string]any)
	if response.PromptEvalCount > 0 {
		usage["prompt_tokens"] = response.PromptEvalCount
	}
	if response.TotalDuration > 0 {
		usage["total_duration"] = response.TotalDuration
	}
	if response.LoadDuration > 0 {
		usage["load_duration"] = response.LoadDuration
	}
	return embedding, usage, nil
}

// GetDimensions implements the embedder.Embedder interface.
// It returns the number of dimensions in the embedding vectors
// 返回嵌入向量的维数。
func (e *Embedder) GetDimensions() int {
	return e.dimensions
}

// response makes a request to the Ollama API and returns the response.
// we prefer to use the /api/embed endpoint, /api/embeddings has been superseded by `/api/embed`
// 调用 Ollama 接口并返回响应，优先使用已取代旧接口的 /api/embed。
func (e *Embedder) response(ctx context.Context, text string) (rsp *embedResponse, err error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}
	ctx, span := trace.Tracer.Start(ctx, fmt.Sprintf("%s %s", itelemetry.OperationEmbeddings, e.model))
	embeddingAttributes := &itelemetry.EmbeddingAttributes{
		RequestModel:  e.model,
		Dimensions:    e.dimensions,
		ServerAddress: e.serverAddress,
		ServerPort:    e.serverPort,
	}
	defer func() {
		embeddingAttributes.Error = err
		if rsp != nil && rsp.PromptEvalCount > 0 {
			inputTokens := int64(rsp.PromptEvalCount)
			embeddingAttributes.InputToken = &inputTokens
		}
		itelemetry.TraceEmbedding(span, embeddingAttributes)
		span.End()
	}()
	if e.useEmbeddings {
		req := &api.EmbeddingRequest{
			Model:   e.model,
			Prompt:  text,
			Options: e.options,
		}
		if e.keepAlive > 0 {
			req.KeepAlive = &api.Duration{
				Duration: e.keepAlive,
			}
		}
		res, err := e.client.Embeddings(ctx, req)
		if err != nil {
			return nil, err
		}
		rsp = &embedResponse{
			Embeddings: [][]float64{res.Embedding},
		}
		return rsp, nil
	}
	req := &api.EmbedRequest{
		Model:   e.model,
		Input:   text,
		Options: e.options,
	}
	if e.keepAlive > 0 {
		req.KeepAlive = &api.Duration{
			Duration: e.keepAlive,
		}
	}
	if e.truncate != nil {
		req.Truncate = e.truncate
	}
	if e.dimensions > 0 {
		req.Dimensions = e.dimensions
	}
	res, err := e.client.Embed(ctx, req)
	if err != nil {
		return nil, err
	}
	rsp = &embedResponse{
		EmbedResponse: api.EmbedResponse{
			Model:           res.Model,
			TotalDuration:   res.TotalDuration,
			PromptEvalCount: res.PromptEvalCount,
			LoadDuration:    res.LoadDuration,
		},
	}
	for _, embedding := range res.Embeddings {
		embdeddings := make([]float64, 0, len(embedding))
		for _, v := range embedding {
			embdeddings = append(embdeddings, float64(v))
		}
		rsp.Embeddings = append(rsp.Embeddings, embdeddings)
	}
	return
}
