// Package reranker provides result re-ranking for knowledge systems.
// reranker 包提供知识检索结果重排功能。
package reranker

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/query"
)

// Reranker re-ranks search results based on various criteria.
// Reranker 按指定条件对检索结果重新排序。
type Reranker interface {
	// Rerank re-orders search results based on ranking criteria.
	// Rerank 按重排条件调整检索结果的顺序。
	Rerank(ctx context.Context, query *Query, results []*Result) ([]*Result, error)
}

// ConversationMessage represents a message in a conversation history.
// It's an alias to the query package type for API compatibility.
// ConversationMessage 表示一条会话历史消息。为保持 API 兼容，它是 query 包对应类型的别名。
type ConversationMessage = query.ConversationMessage

// Query represents a search query for re-ranking.
// Query 表示用于重排的查询。
type Query struct {
	// Text is the query text for semantic search.
	// 用于语义检索的查询文本。
	Text string `desc:"用于语义检索的查询文本"`
	// FinalQuery is the final processed query after enhancements.
	// 查询增强完成后得到的最终查询。
	FinalQuery string `desc:"查询增强完成后得到的最终查询"`
	// History contains recent conversation messages for context.
	// Should be limited to last N messages for performance.
	// 作为上下文的近期会话消息；为控制开销，应限制为最近 N 条。
	History []ConversationMessage `desc:"作为上下文的近期会话消息；为控制开销，应限制为最近 N 条"`

	// UserID can help with personalized search results.
	// 可用于个性化检索的用户 ID。
	UserID string `desc:"可用于个性化检索的用户 ID"`

	// SessionID can help with session-specific context.
	// 可用于限定会话上下文的会话 ID。
	SessionID string `desc:"可用于限定会话上下文的会话 ID"`
}

// Result represents a rankable search result.
// Result 表示一条可重排的检索结果。
type Result struct {
	// Document is the search result document.
	// 检索命中的文档。
	Document *document.Document `desc:"检索命中的文档"`

	// Score is the relevance score.
	// 文档的相关度得分。
	Score float64 `desc:"文档的相关度得分"`
}
