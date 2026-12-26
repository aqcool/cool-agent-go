// Package retriever provides interfaces for knowledge retrieval operations.
// 提供知识检索接口。
package retriever

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
)

// Retriever defines the interface for retrieving relevant documents based on queries.
// 定义按查询检索相关文档的接口。
type Retriever interface {
	// Retrieve finds the most relevant documents for a given query.
	// 查找与给定查询最相关的文档。
	Retrieve(ctx context.Context, query *Query) (*Result, error)

	// Close closes the retriever and releases resources.
	// 关闭检索器并释放资源。
	Close() error
}

// ConversationMessage represents a message in a conversation history.
// It's an alias to the query package type for API compatibility.
// 表示历史会话消息；为保持 API 兼容，使用查询包中的类型别名。
type ConversationMessage = query.ConversationMessage

// Query represents a retrieval query.
// 表示检索请求。
type Query struct {
	// Text is the query text for semantic search.
	// 语义搜索的查询文本。
	Text string `desc:"查询文本"`

	// History contains recent conversation messages for context.
	// Should be limited to last N messages for performance.
	// 提供最近的对话作为上下文，为保证性能应限于最近 N 条。
	History []ConversationMessage `desc:"近期会话历史"`

	// UserID can help with personalized search results.
	// 用户标识，可用于个性化搜索。
	UserID string `desc:"用户标识"`

	// SessionID can help with session-specific context.
	// 会话标识，可用于获取当前会话的上下文。
	SessionID string `desc:"会话标识"`

	// Limit specifies the number of documents to retrieve.
	// 指定检索文档数。
	Limit int `desc:"结果数量上限"`

	// MinScore specifies the minimum relevance score threshold (0.0 to 1.0).
	// 指定最低相关性分数，范围为 0 到 1。
	MinScore float64 `desc:"最低得分"`

	// Filter specifies additional filtering criteria.
	// 指定额外过滤条件。
	Filter *QueryFilter `desc:"过滤条件"`

	// SearchMode specifies the search mode.
	// 指定搜索模式。
	SearchMode int `desc:"检索模式"`
}

// QueryFilter represents filtering criteria for retrieval.
// 表示检索过滤条件。
type QueryFilter struct {
	// DocumentIDs filters to specific document IDs.
	// 仅保留指定标识的文档。
	DocumentIDs []string `desc:"文档标识列表"`
	// Metadata filters documents by metadata key-value pairs.
	// 按元数据键值对过滤文档。
	Metadata map[string]any `desc:"附加元数据"`

	// FilterCondition filters documents by universal filter conditions.
	// 按通用条件过滤文档。
	FilterCondition *searchfilter.UniversalFilterCondition `desc:"通用过滤表达式"`
}

// Result represents the result of a retrieval operation.
// 表示一次检索的结果。
type Result struct {
	// Documents contains the retrieved documents with relevance scores.
	// 包含检索到的文档及其相关性分数。
	Documents []*RelevantDocument `desc:"文档列表"`
}

// RelevantDocument represents a document with its relevance information.
// 表示文档及其相关性信息。
type RelevantDocument struct {
	// Document is the retrieved document.
	// 检索到的文档。
	Document *document.Document `desc:"文档数据"`

	// Score is the relevance score (0.0 to 1.0, higher is more relevant).
	// 相关性分数，范围为 0 到 1，越高越相关。
	Score float64 `desc:"检索得分"`
}
