// Package embedder provides interfaces and implementations for text embedding.
// embedder 包提供文本嵌入的接口与实现。
package embedder

import (
	"context"
)

// Embedder is the interface that all embedders must implement.
//
// Error Handling Strategy:
// This interface uses a dual-layer error handling approach:
//
// 1. Function-level errors (returned as `error`):
//   - System-level failures that prevent communication
//   - Examples: nil input, network issues, invalid parameters
//   - These prevent the embedding operation from completing
//
// 2. Empty embeddings (empty slice return):
//   - API-level errors or processing failures
//   - Examples: API rate limits, content filtering, model errors
//   - These are delivered as empty slices with logged warnings
//
// Usage pattern:
//
//	embedding, err := embedder.GetEmbedding(ctx, "text to embed")
//	if err != nil {
//	    // Handle system-level errors (cannot communicate)
//	    return fmt.Errorf("failed to get embedding: %w", err)
//	}
//	if len(embedding) == 0 {
//	    // Handle API-level errors (communication succeeded, but API returned error)
//	    return fmt.Errorf("received empty embedding from API")
//	}
//	// Process successful embedding...
//
// Concurrency:
// Implementations must be safe for concurrent use by multiple goroutines. A
// single embedder instance is shared across the texts of a load and is called
// from several goroutines at once by default, so an implementation that reuses
// request buffers or other mutable state must guard it.
// Embedder 是所有嵌入器都要实现的接口。错误分为两层：系统级故障（例如空输入、网络问题或无效参数）阻止操作完成，通过 error 返回；API 级错误或处理失败（例如限流、内容过滤或模型错误）则返回空切片并记录告警。调用方应分别检查错误和空向量，示例见上方。实现必须支持多个 goroutine 并发调用；同一次导入默认会并发复用同一个实例，因此重用请求缓冲区或其他可变状态时必须做同步保护。
type Embedder interface {
	// GetEmbedding generates an embedding vector for the given text.
	//
	// Returns:
	// - A slice of float64 values representing the embedding
	// - An error for system-level failures (prevents communication)
	//
	// The embedding slice may be empty for API-level errors.
	// GetEmbedding 为给定文本生成由 float64 组成的向量。系统级故障通过 error 返回；遇到 API 级错误时，返回的向量切片可能为空。
	GetEmbedding(ctx context.Context, text string) ([]float64, error)

	// GetEmbeddingWithUsage generates an embedding vector for the given text
	// and returns usage information if available.
	//
	// Returns:
	// - A slice of float64 values representing the embedding
	// - Usage information as a map (may be nil if not supported)
	// - An error for system-level failures
	// GetEmbeddingWithUsage 为给定文本生成由 float64 组成的向量，并在可用时返回用量映射；不支持时用量可以为 nil。系统级故障通过 error 返回。
	GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error)

	// GetDimensions returns the dimensionality of the embeddings produced by this embedder.
	// Returns 0 if dimensions are not known or configurable.
	// GetDimensions 返回此嵌入器产生的向量维数；如果维数未知或不可配置，则返回 0。
	GetDimensions() int
}

// BatchEmbedder is an optional capability implemented by embedders that can
// encode multiple texts in one multi-input provider request. Callers discover
// it with a type assertion on Embedder and fall back to per-text requests when
// the assertion fails, so existing Embedder implementations need no changes.
//
// Implementations must return exactly one embedding per input text, with
// embeddings[i] corresponding to texts[i]. When a provider response cannot be
// mapped back to the input order with certainty, or when it carries fewer or
// more vectors than requested, implementations must return an error rather
// than a reordered, padded, or truncated result. This prevents callers from
// silently attaching a vector to the wrong input.
//
// The concurrency requirement of Embedder applies to GetEmbeddings as well:
// batches are embedded concurrently by default, so one instance can receive
// several calls at the same time.
// BatchEmbedder 是可选能力，支持在一个请求中嵌入多条文本。调用方通过对 Embedder 做类型断言判断是否支持；不支持时回退到逐条请求，现有实现无需变更。返回的向量必须与输入一一对应并且顺序相同；无法确定顺序或数量不匹配时必须报错，不得重排、补齐或截断结果，以免向量关联到错误的输入。与 Embedder 一样，同一实例必须支持批量并发调用。
type BatchEmbedder interface {
	Embedder

	// GetEmbeddings generates one embedding vector per input text, issuing one
	// multi-input request per attempt. An implementation may retry the whole
	// batch, so a call can reach the provider more than once.
	//
	// Returns:
	// - A slice of embeddings where embeddings[i] corresponds to texts[i]
	// - An error for system-level failures and for responses that cannot be
	//   mapped back to the input order
	//
	// An empty texts slice is an error. Implementations never split the batch,
	// neither to satisfy provider limits nor after a failed attempt, so callers
	// choose a batch size that fits those limits.
	// GetEmbeddings 为每条输入生成一个向量，结果顺序与输入一致。每次尝试向服务端发送一个多输入请求；实现可以重试整批，因此一次调用可能实际发送多次请求。系统级故障、无法确认结果顺序或输入切片为空时返回错误。实现不会拆批以满足服务端限制，也不会在失败后拆批重试；批量大小由调用方根据限制确定。
	GetEmbeddings(ctx context.Context, texts []string) ([][]float64, error)
}
