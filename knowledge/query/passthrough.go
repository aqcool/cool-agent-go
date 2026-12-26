package query

import "context"

// PassthroughEnhancer is a simple enhancer that returns the original query unchanged.
// 原样返回查询，不做改写。
type PassthroughEnhancer struct {
	// Configuration options can be added here in the future.
	// 此处预留给后续配置选项。
}

// Option represents a functional option for configuring PassthroughEnhancer.
// 用于配置直通查询增强器的函数式选项。
type Option func(*PassthroughEnhancer)

// NewPassthroughEnhancer creates a new passthrough query enhancer with options.
// 按选项创建直通查询增强器。
func NewPassthroughEnhancer(opts ...Option) *PassthroughEnhancer {
	pe := &PassthroughEnhancer{}

	// Apply options.
	// 应用配置选项。
	for _, opt := range opts {
		opt(pe)
	}

	return pe
}

// EnhanceQuery implements the Enhancer interface by returning the original query.
// 原样返回查询以实现增强器接口。
func (p *PassthroughEnhancer) EnhanceQuery(ctx context.Context, req *Request) (*Enhanced, error) {
	return &Enhanced{
		Enhanced: req.Query,
		Keywords: []string{req.Query},
	}, nil
}
