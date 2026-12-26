// Package topk provides a simple top-K reranker that returns top K results unchanged.
// 提供原样返回前 K 条结果的重排器。
package topk

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/reranker"
)

// Default value for top K results, indicating return all results.
// 默认返回全部结果。
const defaultTopK = -1

// Reranker is a simple reranker that returns top K results unchanged (keeps original order).
// 按原顺序返回前 K 条结果。
type Reranker struct {
	// Number of results to return.
	// 返回结果数量。
	k int `desc:"排序参数"`
}

// Option represents a functional option for configuring Reranker.
// 配置重排器的函数式选项。
type Option func(*Reranker)

// WithK sets the number of top results to return.
// 设置返回前多少条结果。
func WithK(k int) Option {
	return func(r *Reranker) {
		if k <= 0 {
			k = defaultTopK
		}
		r.k = k
	}
}

// New creates a new top-K reranker with options.
// 按选项创建前 K 项重排器。
func New(opts ...Option) *Reranker {
	r := &Reranker{
		// Default to return all results.
		// 默认返回全部结果。
		k: defaultTopK,
	}

	// Apply options.
	// 应用配置选项。
	for _, opt := range opts {
		opt(r)
	}

	return r
}

// Rerank implements the Reranker interface by returning top K results in original order.
// 按原顺序返回前 K 条结果，实现重排器接口。
func (r *Reranker) Rerank(ctx context.Context, query *reranker.Query, results []*reranker.Result) ([]*reranker.Result, error) {
	// Return top K results, or all if fewer than K available.
	// 取前 K 条，不足 K 条时全部返回。
	if r.k <= 0 || len(results) <= r.k {
		return results, nil
	}
	return results[:r.k], nil
}
