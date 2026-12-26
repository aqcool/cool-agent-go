// Package huggingface provides huggingface-compatible model implementations.
// Text-Embeddings-Inference API: https://github.com/huggingface/text-embeddings-inference
//
// Hugging Face Text-Embeddings-Inference (TEI) is a high-performance, production-ready
// inference server for text embedding models. It supports a wide range of transformer-based
// models and provides optimized inference for embedding generation.
//
// The API provides two main endpoints:
// - /embed: Default embedding endpoint with pooling
// - /embed_all: Returns all embeddings without pooling
//
// Usage Example:
//
//	embedder := New(WithBaseURL("http://localhost:8080"))
//	embedding, err := embedder.GetEmbedding(ctx, "Hello world")
//
// Configuration Options:
// - Base URL: API server address
// - Dimensions: Output embedding size
// - Normalize: Whether to normalize embeddings
// - Truncate: Text truncation behavior
// - Embed Route: Choose between /embed and /embed_all endpoints
// huggingface 包提供兼容 Hugging Face 的嵌入实现。TEI 是为多种 Transformer 嵌入模型优化的高性能推理服务。默认的 /embed 返回池化结果，/embed_all 返回未经池化的全部向量。可按示例配置服务地址、输出维数、归一化、文本截断方式及接口路径。
package huggingface

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	itelemetry "github.com/aqcool/cool-agent-go/internal/telemetry"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	iembedder "github.com/aqcool/cool-agent-go/knowledge/internal/embedder"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/telemetry/trace"
)

// Verify that Embedder implements the embedder.Embedder interface.
// 检查嵌入器是否满足通用嵌入接口。
var _ embedder.Embedder = (*Embedder)(nil)

const (
	// DefaultDimensions is the default embedding dimension.
	// 默认嵌入维数。
	DefaultDimensions = 1024

	// DefaultBaseURL is the default base URL for the Text-Embeddings-Inference API.
	// TEI 接口默认基础地址。
	DefaultBaseURL = "http://localhost:8080"
)

// Embedder implements the embedder.Embedder interface for Hugging Face Text-Embeddings-Inference API.
// 通过 Hugging Face TEI 实现文本嵌入接口。
type Embedder struct {
	baseURL             string            `desc:"服务基础地址"`
	dimensions          int               `desc:"向量维数"`
	normalize           bool              `desc:"是否归一化向量"`
	promptName          string            `desc:"提示模板名称"`
	truncate            bool              `desc:"是否截断过长输入"`
	truncationDirection TruncateDirection `desc:"输入截断方向"`
	embedRoute          EmbedRoute        `desc:"嵌入接口路径"`
	client              *http.Client      `desc:"服务客户端"`

	// for telemetry
	// 用于遥测。
	serverAddress *string `desc:"服务地址"`
	// for telemetry
	// 用于遥测。
	serverPort *int `desc:"服务端口"`
}

// TruncateDirection represents the truncation direction for the embedding.
// 嵌入输入的截断方向。
type TruncateDirection string

var (
	TruncateLeft  TruncateDirection = "Left"
	TruncateRight TruncateDirection = "Right"
)

// EmbedRoute represents the route for the embedding request.
// 嵌入请求使用的接口路径。
type EmbedRoute string

const (
	// default
	// 默认选项。
	EmbedDefault EmbedRoute = "/embed"
	// get all embeddings without pooling
	// 获取未经池化的所有向量。
	EmbedAll EmbedRoute = "/embed_all"
)

// Option represents a functional option for configuring the Embedder.
// 配置嵌入器的函数式选项。
type Option func(*Embedder)

// WithBaseURL sets the base URL for the Text-Embeddings-Inference API.
// Such as "http://localhost:8080".
// 设置 TEI 服务基础地址，例如本机的 8080 端口。
func WithBaseURL(baseURL string) Option {
	return func(e *Embedder) {
		e.baseURL = baseURL
	}
}

// WithDimensions sets the number of dimensions for the embedding.
// 设置输出向量维数。
func WithDimensions(dimensions int) Option {
	return func(e *Embedder) {
		e.dimensions = dimensions
	}
}

// WithNormalize sets whether to normalize the embeddings.
// 设置是否归一化向量。
func WithNormalize(normalize bool) Option {
	return func(e *Embedder) {
		e.normalize = normalize
	}
}

// WithPromptName sets the name of the prompt to use.
// 设置提示模板名称。
func WithPromptName(promptName string) Option {
	return func(e *Embedder) {
		e.promptName = promptName
	}
}

// WithTruncate sets whether to truncate the text.
// 设置是否截断文本。
func WithTruncate(truncate bool) Option {
	return func(e *Embedder) {
		e.truncate = truncate
	}
}

// WithTruncationDirection sets the truncation direction for the embedding.
// 设置生成嵌入前的文本截断方向。
func WithTruncationDirection(truncationDirection TruncateDirection) Option {
	return func(e *Embedder) {
		e.truncationDirection = truncationDirection
	}
}

// WithEmbedRoute sets the route for the embedding request.
// 设置嵌入请求的接口路径。
func WithEmbedRoute(embed EmbedRoute) Option {
	return func(e *Embedder) {
		e.embedRoute = embed
	}
}

// WithClient sets the HTTP client to use for requests.
// 设置发送请求所用的 HTTP 客户端。
func WithClient(client *http.Client) Option {
	return func(e *Embedder) {
		e.client = client
	}
}

type requestBody struct {
	Dimensions          int               `json:"dimensions,omitempty" desc:"向量维数"`
	Inputs              string            `json:"inputs,omitempty" desc:"输入列表"`
	Normalize           bool              `json:"normalize,omitempty" desc:"是否归一化"`
	PromptName          string            `json:"prompt_name,omitempty" desc:"提示模板名称"`
	Truncate            bool              `json:"truncate,omitempty" desc:"是否允许截断"`
	TruncationDirection TruncateDirection `json:"truncation_direction,omitempty" desc:"截断方向"`
}

type embedResponse struct {
	Embeddings [][]float64 `json:"embeddings" desc:"嵌入向量列表"`
}

// New creates a new hugging face Embedder instance
// 创建 Hugging Face 嵌入器实例。
func New(opts ...Option) *Embedder {
	e := &Embedder{
		baseURL:             DefaultBaseURL,
		dimensions:          DefaultDimensions,
		truncationDirection: TruncateRight,
		embedRoute:          EmbedDefault,
		client:              http.DefaultClient,
	}
	for _, opt := range opts {
		opt(e)
	}
	e.serverAddress, e.serverPort = iembedder.ServerAddrPortFromBaseURL(e.baseURL)
	return e
}

// GetEmbedding generates an embedding vector for the given text.
// 为给定文本生成嵌入向量。
func (e *Embedder) GetEmbedding(ctx context.Context, text string) ([]float64, error) {
	response, err := e.response(ctx, text)
	if err != nil {
		return nil, err
	}
	if len(response.Embeddings) == 0 {
		log.WarnContext(ctx, "received empty embedding response from text-embeddings-inference API")
		return []float64{}, nil
	}

	embedding := response.Embeddings[0]
	if len(embedding) == 0 {
		log.WarnContext(ctx, "received empty embedding vector from text embedding interface API")
		return []float64{}, nil
	}
	return embedding, nil
}

// GetEmbeddingWithUsage generates an embedding vector for the given text
// and returns usage information if available.
// TEI don't provide usage information
// 生成向量并在可用时返回用量信息；TEI 不提供用量。
func (e *Embedder) GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error) {
	embedding, err := e.GetEmbedding(ctx, text)
	return embedding, map[string]any{}, err
}

// GetDimensions returns the dimensionality of the embeddings produced by this embedder.
// Returns 0 if dimensions are not known or configurable.
// 返回嵌入器生成的向量维数；未知或不可配置时返回零。
func (e *Embedder) GetDimensions() int {
	return e.dimensions
}

func (e *Embedder) response(ctx context.Context, text string) (rsp *embedResponse, err error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}
	ctx, span := trace.Tracer.Start(ctx, fmt.Sprintf("%s %s", itelemetry.OperationEmbeddings, e.baseURL))
	embeddingAttributes := &itelemetry.EmbeddingAttributes{
		Dimensions:    e.dimensions,
		ServerAddress: e.serverAddress,
		ServerPort:    e.serverPort,
	}
	defer func() {
		embeddingAttributes.Error = err
		itelemetry.TraceEmbedding(span, embeddingAttributes)
		span.End()
	}()

	body, err := e.requestBody(text)
	if err != nil {
		return nil, err
	}
	requestURL := fmt.Sprintf("%s%s", e.baseURL, string(e.embedRoute))
	req, err := http.NewRequest(http.MethodPost, requestURL, bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	return e.parseResponse(resp)
}

func (e *Embedder) requestBody(text string) ([]byte, error) {
	if e.embedRoute == EmbedAll {
		return json.Marshal(requestBody{
			Inputs:              text,
			PromptName:          e.promptName,
			Truncate:            e.truncate,
			TruncationDirection: e.truncationDirection,
		})
	} else if e.embedRoute == EmbedDefault {
		return json.Marshal(requestBody{
			Dimensions:          e.dimensions,
			Inputs:              text,
			Normalize:           e.normalize,
			PromptName:          e.promptName,
			Truncate:            e.truncate,
			TruncationDirection: e.truncationDirection,
		})
	}
	return nil, fmt.Errorf("unknown route type: %s", e.embedRoute)
}

func (e *Embedder) parseResponse(resp *http.Response) (rsp *embedResponse, err error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to embed: %s", resp.Status)
	}
	var data [][]float64
	if e.embedRoute == EmbedDefault {
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			return nil, err
		}
	} else if e.embedRoute == EmbedAll {
		var allData [][][]float64
		if err := json.NewDecoder(resp.Body).Decode(&allData); err != nil {
			return nil, err
		}
		if len(allData) > 0 {
			data = allData[0]
		}
	}
	return &embedResponse{
		Embeddings: data,
	}, nil
}
