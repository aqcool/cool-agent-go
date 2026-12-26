// Package openai provides OpenAI embedder implementation.
// openai 包实现 OpenAI 文本嵌入器。
package openai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	openai "github.com/openai/openai-go"
	"github.com/openai/openai-go/option"

	itelemetry "github.com/aqcool/cool-agent-go/internal/telemetry"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/telemetry/trace"
)

// Verify that Embedder implements the embedder interfaces.
// 检查嵌入器满足相关接口。
var (
	_ embedder.Embedder      = (*Embedder)(nil)
	_ embedder.BatchEmbedder = (*Embedder)(nil)
)

const (
	// DefaultModel is the default OpenAI embedding model.
	// 默认 OpenAI 嵌入模型。
	DefaultModel = "text-embedding-3-small"
	// DefaultDimensions is the default embedding dimension for text-embedding-3-small.
	// 小型第三代文本嵌入模型的默认维数。
	DefaultDimensions = 1536
	// DefaultEncodingFormat is the default encoding format for embeddings.
	// 默认嵌入向量编码格式。
	DefaultEncodingFormat = "float"
	// DefaultMaxRetries is the default maximum number of retries (same as OpenAI SDK).
	// 默认最大重试次数，与 OpenAI SDK 一致。
	DefaultMaxRetries = 2

	// ModelTextEmbedding3Small represents the text-embedding-3-small model.
	// 表示 text-embedding-3-small 模型。
	ModelTextEmbedding3Small = "text-embedding-3-small"
	// ModelTextEmbedding3Large represents the text-embedding-3-large model.
	// 表示 text-embedding-3-large 模型。
	ModelTextEmbedding3Large = "text-embedding-3-large"
	// ModelTextEmbeddingAda002 represents the text-embedding-ada-002 model.
	// 表示 text-embedding-ada-002 模型。
	ModelTextEmbeddingAda002 = "text-embedding-ada-002"

	// EncodingFormatFloat represents the float encoding format.
	// 浮点数编码格式。
	EncodingFormatFloat = "float"
	// EncodingFormatBase64 represents the base64 encoding format.
	// 表示 Base64 编码格式。
	EncodingFormatBase64 = "base64"

	// textEmbedding3Prefix marks the text-embedding-3 model family
	// (text-embedding-3-small, text-embedding-3-large, ...). The trailing
	// hyphen is required so unrelated ids like text-embedding-30 or
	// text-embedding-3rd-party do not accidentally inherit the legacy
	// default-dimensions forwarding behavior. Members of this family have
	// always received the configured dimensions (with a 1536 default) and
	// we keep that default forwarding to preserve the existing wire
	// behavior for callers that never set WithDimensions.
	// 标识第三代文本嵌入模型系列。末尾的连字符用于排除名称开头相似但无关的模型。为兼容已有请求，即使调用方未指定维数，此系列仍发送默认的 1536 维。
	textEmbedding3Prefix = "text-embedding-3-"
)

// defaultRetryBackoff is the default backoff durations for retry attempts.
// 重试时默认的退避等待时长。
var defaultRetryBackoff = []time.Duration{
	100 * time.Millisecond,
	200 * time.Millisecond,
	400 * time.Millisecond,
	800 * time.Millisecond,
}

// Embedder implements the embedder.Embedder interface for OpenAI API.
// 通过 OpenAI API 实现嵌入器接口。
type Embedder struct {
	client     openai.Client `desc:"服务客户端"`
	model      string        `desc:"模型"`
	dimensions int           `desc:"向量维数"`
	// dimensionsSet indicates whether dimensions was explicitly configured
	// via WithDimensions. When set, the value is forwarded to the API for
	// any model; when unset, see the WithDimensions godoc for which models
	// still receive the historical default.
	// 记录调用方是否显式配置了维数。显式值对所有模型均原样传递，未指定时按 WithDimensions 中的兼容规则处理。
	dimensionsSet  bool                   `desc:"是否显式指定维数"`
	encodingFormat string                 `desc:"编码格式"`
	user           string                 `desc:"用户标识"`
	apiKey         string                 `desc:"服务访问密钥"`
	organization   string                 `desc:"组织标识"`
	baseURL        string                 `desc:"服务基础地址"`
	requestOptions []option.RequestOption `desc:"请求选项"`

	// Retry configuration
	// 重试配置。
	maxRetries   int             `desc:"最大重试次数"`
	retryBackoff []time.Duration `desc:"重试退避间隔"`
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

// WithDimensions sets the number of dimensions for the embedding.
//
// When set, the value is forwarded as-is to the embeddings endpoint
// regardless of the model id. The caller is responsible for picking a
// value the configured model supports (e.g. text-embedding-3-*, or
// text-embedding-v3/v4 on DashScope-compatible gateways).
//
// When not set, the request includes dimensions only for the
// text-embedding-3-* family (defaulting to DefaultDimensions=1536, which
// preserves the existing wire behavior); for any other model the
// parameter is omitted so the model's server-side default is used.
// 设置嵌入维数。显式配置后，所有模型均原样传入该值，调用方须选择模型支持的维数。未配置时，仅对 text-embedding-3-* 系列沿用 1536 维的历史默认值，其他模型省略此参数并使用服务端默认值。
func WithDimensions(dimensions int) Option {
	return func(e *Embedder) {
		e.dimensions = dimensions
		e.dimensionsSet = true
	}
}

// WithEncodingFormat sets the format for the embeddings.
// Supported formats: "float", "base64".
// 设置向量编码格式，可选 float 或 base64。
func WithEncodingFormat(format string) Option {
	return func(e *Embedder) {
		e.encodingFormat = format
	}
}

// WithUser sets an optional unique identifier representing your end-user.
// 设置可选的终端用户唯一标识。
func WithUser(user string) Option {
	return func(e *Embedder) {
		e.user = user
	}
}

// WithAPIKey sets the OpenAI API key.
// If not provided, will use OPENAI_API_KEY environment variable.
// 设置 OpenAI 密钥，未提供时读取 OPENAI_API_KEY。
func WithAPIKey(apiKey string) Option {
	return func(e *Embedder) {
		e.apiKey = apiKey
	}
}

// WithOrganization sets the OpenAI organization ID.
// If not provided, will use OPENAI_ORG_ID environment variable.
// 设置 OpenAI 组织标识，未提供时读取 OPENAI_ORG_ID。
func WithOrganization(organization string) Option {
	return func(e *Embedder) {
		e.organization = organization
	}
}

// WithBaseURL sets the base URL for OpenAI API.
// Optional, for OpenAI-compatible APIs.
// 可选配置，指定 OpenAI 或兼容服务的基础地址。
func WithBaseURL(baseURL string) Option {
	return func(e *Embedder) {
		e.baseURL = baseURL
	}
}

// WithRequestOptions sets additional options for the OpenAI client requests.
// 为 OpenAI 客户端请求设置附加选项。
func WithRequestOptions(opts ...option.RequestOption) Option {
	return func(e *Embedder) {
		e.requestOptions = append(e.requestOptions, opts...)
	}
}

// WithMaxRetries sets the maximum number of retries for errors.
// Default is 2 (same as OpenAI SDK default). Negative values are treated as 0.
// 设置错误重试上限，默认与 SDK 相同为 2 次，负值按零处理。
func WithMaxRetries(maxRetries int) Option {
	return func(e *Embedder) {
		if maxRetries < 0 {
			maxRetries = 0
		}
		e.maxRetries = maxRetries
	}
}

// WithRetryBackoff sets the backoff durations for each retry attempt.
// If the number of retries exceeds the length of backoff slice,
// the last backoff duration will be used for remaining retries.
// Default is [100ms, 200ms, 400ms, 800ms].
// 设置各次重试的等待时长。超出列表后沿用最后一个值，默认依次为 100、200、400、800 毫秒。
func WithRetryBackoff(backoff []time.Duration) Option {
	return func(e *Embedder) {
		e.retryBackoff = backoff
	}
}

// New creates a new OpenAI embedder with the given options.
// 按选项创建 OpenAI 嵌入器。
func New(opts ...Option) *Embedder {
	// Create embedder with defaults.
	// 采用默认值创建嵌入器。
	e := &Embedder{
		model:          DefaultModel,
		dimensions:     DefaultDimensions,
		encodingFormat: DefaultEncodingFormat,
		maxRetries:     DefaultMaxRetries,
		retryBackoff:   defaultRetryBackoff,
	}

	// Apply functional options.
	// 应用函数式选项。
	for _, opt := range opts {
		opt(e)
	}

	// Build client options.
	// 构建客户端配置。
	var clientOpts []option.RequestOption
	if e.apiKey != "" {
		clientOpts = append(clientOpts, option.WithAPIKey(e.apiKey))
	}
	if e.organization != "" {
		clientOpts = append(clientOpts, option.WithOrganization(e.organization))
	}
	if e.baseURL != "" {
		clientOpts = append(clientOpts, option.WithBaseURL(e.baseURL))
	}

	// disable openai sdk embedding retries
	// 关闭 SDK 自带的嵌入请求重试。
	clientOpts = append(clientOpts, option.WithMaxRetries(0))

	// Create OpenAI client.
	// 创建 OpenAI 客户端。
	e.client = openai.NewClient(clientOpts...)

	return e
}

// GetEmbedding implements the embedder.Embedder interface.
// It generates an embedding vector for the given text.
// 实现文本嵌入接口，为指定文本生成向量。
func (e *Embedder) GetEmbedding(ctx context.Context, text string) ([]float64, error) {
	response, err := e.responseWithRetry(ctx, text)
	if err != nil {
		return nil, fmt.Errorf("failed to create embedding: %w", err)
	}

	embedding, err := embeddingFromResponse(response)
	if err != nil {
		return nil, fmt.Errorf("failed to create embedding: %w", err)
	}

	return embedding, nil
}

// GetEmbeddingWithUsage implements the embedder.Embedder interface.
// It generates an embedding vector for the given text and returns usage information.
// 为指定文本生成向量并返回用量。
func (e *Embedder) GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error) {
	response, err := e.responseWithRetry(ctx, text)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create embedding: %w", err)
	}

	embedding, err := embeddingFromResponse(response)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create embedding: %w", err)
	}

	// Extract usage information.
	// 提取用量信息。
	usage := make(map[string]any)
	if response.Usage.PromptTokens > 0 || response.Usage.TotalTokens > 0 {
		usage["prompt_tokens"] = response.Usage.PromptTokens
		usage["total_tokens"] = response.Usage.TotalTokens
	}

	return embedding, usage, nil
}

// GetEmbeddings implements the embedder.BatchEmbedder interface.
//
// It sends every text as the input array of one OpenAI-compatible embeddings
// request per attempt and returns the vectors in input order, so embeddings[i]
// corresponds to texts[i]. The batch is never split, so the caller chooses a
// size that fits the model's per-request input, token, and payload limits.
//
// It returns an error when the response cannot be mapped back to the input,
// which includes a vector count differing from the request and a missing,
// duplicate, or out-of-range response index.
// 每次尝试用一个请求发送全部文本，并按输入顺序返回向量。不拆分批次，调用方须遵守模型的条数、令牌数和载荷限制。向量数量不符或响应索引缺失、重复、越界时返回错误。
func (e *Embedder) GetEmbeddings(ctx context.Context, texts []string) ([][]float64, error) {
	embeddings, err := e.batchEmbeddingsWithRetry(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("failed to create embeddings: %w", err)
	}
	return embeddings, nil
}

// responseWithRetry wraps response with retry logic for errors.
// 为请求封装失败重试逻辑。
func (e *Embedder) responseWithRetry(ctx context.Context, text string) (*openai.CreateEmbeddingResponse, error) {
	return e.withRetry(ctx, "embedding request",
		func() string { return fmt.Sprintf("input_len=%d", len([]rune(text))) },
		func() (*openai.CreateEmbeddingResponse, error) {
			rsp, err := e.response(ctx, text)
			if err != nil {
				return nil, err
			}
			if _, err := embeddingFromResponse(rsp); err != nil {
				return nil, err
			}
			return rsp, nil
		})
}

// batchEmbeddingsWithRetry runs batchResponse under the same retry policy as
// the single-text path and returns the vectors of the attempt that succeeded.
// A batch is retried as a whole and is never split into per-text requests,
// which would multiply the request count and could mask a provider protocol
// error.
//
// Unlike the single-text path, which returns the response so that
// GetEmbeddingWithUsage can read its usage, nothing here needs the response
// itself, so the mapping validated during the attempt is the result.
// 批量请求与单条请求使用相同的重试策略。整批重试，不拆成单条，以免增加请求数或掩盖协议错误。此处不读取用量，直接返回成功尝试中已校验的向量映射。
func (e *Embedder) batchEmbeddingsWithRetry(
	ctx context.Context,
	texts []string,
) ([][]float64, error) {
	var embeddings [][]float64
	_, err := e.withRetry(ctx, "embedding batch request",
		func() string { return fmt.Sprintf("inputs=%d input_len=%d", len(texts), totalRuneCount(texts)) },
		func() (*openai.CreateEmbeddingResponse, error) {
			rsp, err := e.batchResponse(ctx, texts)
			if err != nil {
				return nil, err
			}
			mapped, err := embeddingsFromResponse(rsp, len(texts))
			if err != nil {
				return nil, err
			}
			embeddings = mapped
			return rsp, nil
		})
	if err != nil {
		return nil, err
	}
	return embeddings, nil
}

// withRetry runs attempt until it succeeds or the retry budget is exhausted,
// waiting for the configured backoff between attempts. label names the
// operation in retry logs and inputDetail describes the request payload in the
// final failure log; it is only evaluated when all attempts failed.
// 按配置的退避间隔尝试，直至成功或用完重试次数。日志用 label 标识操作，仅当所有尝试均失败时才计算请求摘要。
func (e *Embedder) withRetry(
	ctx context.Context,
	label string,
	inputDetail func() string,
	attempt func() (*openai.CreateEmbeddingResponse, error),
) (*openai.CreateEmbeddingResponse, error) {
	var lastErr error
	for i := 0; i <= e.maxRetries; i++ {
		rsp, err := attempt()
		if err == nil {
			return rsp, nil
		}

		lastErr = err

		// No more retries
		// 不再重试。
		if i >= e.maxRetries {
			break
		}

		// Get backoff duration for this attempt and log retry
		// 获取本次退避时长并记录重试日志。
		backoff := e.getBackoffDuration(i)
		if backoff > 0 {
			log.InfoContext(ctx, fmt.Sprintf("%s failed, retrying in %v (attempt %d/%d): %v", label, backoff, i+1, e.maxRetries, err))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		} else {
			log.InfoContext(ctx, fmt.Sprintf("%s failed, retrying immediately (attempt %d/%d): %v", label, i+1, e.maxRetries, err))
		}
	}

	if lastErr != nil {
		log.ErrorfContext(ctx, "%s failed after %d attempt(s): %v; %s",
			label, e.maxRetries+1, lastErr, inputDetail())
	}
	return nil, lastErr
}

func embeddingFromResponse(response *openai.CreateEmbeddingResponse) ([]float64, error) {
	if response == nil {
		return nil, errors.New("received nil embedding response from OpenAI API")
	}
	if len(response.Data) == 0 {
		return nil, errors.New("received empty embedding response from OpenAI API")
	}
	embedding := response.Data[0].Embedding
	if len(embedding) == 0 {
		return nil, errors.New("received empty embedding vector from OpenAI API")
	}
	return embedding, nil
}

// embeddingsFromResponse restores the input order of a batch response.
//
// The OpenAI-compatible protocol allows data items to arrive in any order and
// identifies each one by its index into the request input, so the mapping is
// rebuilt from those indices. A missing index, a count mismatch, an
// out-of-range index, a duplicate index, or an empty vector makes the mapping
// unreliable and is reported as an error rather than guessed.
//
// The index is a required field whose absence decodes to zero, which is
// indistinguishable from a supplied zero, so its presence is checked rather
// than inferred from the remaining indices.
// 按响应索引恢复输入顺序，允许乱序响应。索引缺失、数量不符、索引越界或重复、向量为空时不能可靠映射，直接报错。缺失索引会被解码为零，因此必须显式检查字段是否存在。
func embeddingsFromResponse(
	response *openai.CreateEmbeddingResponse,
	expected int,
) ([][]float64, error) {
	if response == nil {
		return nil, errors.New("received nil embedding response from OpenAI API")
	}
	if expected <= 0 {
		return nil, errors.New("embedding input cannot be empty")
	}
	if len(response.Data) != expected {
		return nil, fmt.Errorf("embedding response count mismatch: expected %d, got %d",
			expected, len(response.Data))
	}
	embeddings := make([][]float64, expected)
	for i, item := range response.Data {
		if !item.JSON.Index.Valid() {
			return nil, fmt.Errorf("embedding response item %d is missing its index", i)
		}
		// Compare the response value before narrowing it: int is 32 bits on
		// some targets, where a larger index would wrap into a valid slot.
		// 先比较原始索引再缩窄类型，防止在 32 位 int 平台上溢出为有效位置。
		if item.Index < 0 || item.Index >= int64(expected) {
			return nil, fmt.Errorf("embedding response index out of range: %d", item.Index)
		}
		index := int(item.Index)
		if embeddings[index] != nil {
			return nil, fmt.Errorf("embedding response contains duplicate index: %d", item.Index)
		}
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("received empty embedding vector at index %d", item.Index)
		}
		embeddings[index] = item.Embedding
	}
	return embeddings, nil
}

// totalRuneCount reports the combined rune count of texts, used to describe a
// failed batch request without logging its content.
// 统计整批文本的码点总数，用于描述失败请求而不记录原文。
func totalRuneCount(texts []string) int {
	total := 0
	for _, text := range texts {
		total += len([]rune(text))
	}
	return total
}

// getBackoffDuration returns the backoff duration for the given attempt.
// If attempt index exceeds the backoff slice length, returns the last backoff duration.
// 返回当前尝试对应的退避时长；超出配置范围时使用最后一个时长。
func (e *Embedder) getBackoffDuration(attempt int) time.Duration {
	if len(e.retryBackoff) == 0 {
		return 0
	}
	if attempt < len(e.retryBackoff) {
		return e.retryBackoff[attempt]
	}
	return e.retryBackoff[len(e.retryBackoff)-1]
}

func (e *Embedder) response(ctx context.Context, text string) (*openai.CreateEmbeddingResponse, error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}
	return e.send(ctx, e.newRequest(openai.EmbeddingNewParamsInputUnion{OfString: openai.String(text)}))
}

// batchResponse issues one embeddings request carrying all texts as an input
// array, so the provider computes every vector in a single call.
// 将所有文本作为输入数组一次提交，由服务端在一次调用中计算全部向量。
func (e *Embedder) batchResponse(
	ctx context.Context,
	texts []string,
) (*openai.CreateEmbeddingResponse, error) {
	if len(texts) == 0 {
		return nil, fmt.Errorf("texts cannot be empty")
	}
	for i, text := range texts {
		if text == "" {
			return nil, fmt.Errorf("text at index %d cannot be empty", i)
		}
	}
	return e.send(ctx, e.newRequest(openai.EmbeddingNewParamsInputUnion{OfArrayOfStrings: slices.Clone(texts)}))
}

// newRequest builds an embeddings request for input, applying the model,
// encoding format, user, and dimensions settings that every request of this
// embedder shares whatever the shape of its input.
// 构造嵌入请求，无论输入形式如何都使用同一套模型、编码格式、用户和维数设置。
func (e *Embedder) newRequest(input openai.EmbeddingNewParamsInputUnion) openai.EmbeddingNewParams {
	request := openai.EmbeddingNewParams{
		Input:          input,
		Model:          e.model,
		EncodingFormat: openai.EmbeddingNewParamsEncodingFormat(e.encodingFormat),
	}

	// Set optional parameters.
	// 设置可选参数。
	if e.user != "" {
		request.User = openai.String(e.user)
	}

	// Forward dimensions when the caller explicitly configured it (any
	// model), or implicitly for the text-embedding-3-* family to keep
	// the historical default. For other models we omit the parameter so
	// the server-side default applies and gateways/models that reject
	// the field keep working.
	// 显式配置维数或使用第三代嵌入模型时传入维数。其他情况省略此参数，以使用服务端默认值并兼容拒收该字段的网关。
	if e.dimensionsSet || isTextEmbedding3Model(e.model) {
		request.Dimensions = openai.Int(int64(e.dimensions))
	}
	return request
}

// send calls the embeddings API within an embedding span that records the
// request attributes, the prompt tokens the provider reported, and the error.
// 在嵌入追踪区间内调用 API，记录请求属性、服务端报告的提示令牌数和错误。
func (e *Embedder) send(
	ctx context.Context,
	request openai.EmbeddingNewParams,
) (rsp *openai.CreateEmbeddingResponse, err error) {
	ctx, span := trace.Tracer.Start(ctx, fmt.Sprintf("%s %s", itelemetry.OperationEmbeddings, e.model))
	embeddingAttributes := &itelemetry.EmbeddingAttributes{
		RequestEncodingFormat: &e.encodingFormat,
		RequestModel:          e.model,
		Dimensions:            e.dimensions,
	}
	defer func() {
		embeddingAttributes.Error = err
		if rsp != nil {
			embeddingAttributes.InputToken = &rsp.Usage.PromptTokens
		}
		itelemetry.TraceEmbedding(span, embeddingAttributes)
		span.End()
	}()

	// Combine request options.
	// 合并请求选项。
	requestOpts := make([]option.RequestOption, len(e.requestOptions))
	copy(requestOpts, e.requestOptions)

	// Call OpenAI embeddings API.
	// 调用 OpenAI 嵌入接口。
	return e.client.Embeddings.New(ctx, request, requestOpts...)
}

// GetDimensions implements the embedder.Embedder interface.
//
// It returns the configured dimensions value (DefaultDimensions when the
// caller never invoked WithDimensions). For non text-embedding-3-* models
// where dimensions was not explicitly configured, the API may return a
// different vector size; in that case prefer calling WithDimensions to
// keep this method consistent with the wire response.
// 返回配置的维数，未显式配置时返回默认值。对于第三代系列以外的模型，服务端实际维数可能不同，建议显式指定以保持一致。
func (e *Embedder) GetDimensions() int {
	return e.dimensions
}

// isTextEmbedding3Model reports whether the model belongs to the
// text-embedding-3 family that historically received the configured
// dimensions value (defaulting to 1536) on every request.
// 判断模型是否属于历史上每次请求都传入维数的第三代系列，默认维数为 1536。
func isTextEmbedding3Model(model string) bool {
	return strings.HasPrefix(model, textEmbedding3Prefix)
}
