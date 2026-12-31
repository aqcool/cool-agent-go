// Package knowledge provides the main knowledge management interface for cool-agent-go.
// knowledge 包提供知识管理的主要接口。
package knowledge

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

// Knowledge is the main interface for knowledge management operations.
// Knowledge 是执行知识管理操作的主要接口。
type Knowledge interface {
	// Search performs semantic search and returns the best result.
	// This is the main method used by agents for RAG.
	// Context includes conversation history for better search results.
	// Search 执行语义检索并返回最匹配的结果，是 Agent 执行 RAG 的主要入口。请求可携带会话历史以改善检索。
	Search(ctx context.Context, req *SearchRequest) (*SearchResult, error)
}

// SearchRequest represents a search request with context.
// SearchRequest 表示可携带会话上下文的检索请求。
type SearchRequest struct {
	// Query is the search query text.
	// 检索文本。
	Query string `desc:"检索文本"`

	// History contains recent conversation messages for context.
	// Should be limited to last N messages for performance.
	// 最近的会话消息；为控制开销，应只传入最近 N 条。
	History []ConversationMessage `desc:"最近的会话消息；为控制开销，应只传入最近 N 条"`

	// UserID can help with personalized search results.
	// 可用于个性化检索的用户 ID。
	UserID string `desc:"可用于个性化检索的用户 ID"`

	// SessionID can help with session-specific context.
	// 可用于限定会话上下文的会话 ID。
	SessionID string `desc:"可用于限定会话上下文的会话 ID"`

	// MaxResults limits the maximum number of results returned by a vector store,
	// and the final number of results will be limited by Rerank (optional).
	// 限制向量存储的召回数量；启用重排时，最终返回数量可能进一步受限。
	MaxResults int `desc:"限制向量存储的召回数量；启用重排时，最终返回数量可能进一步受限"`

	// MinScore sets minimum relevance score threshold (optional).
	// 最低相关度阈值，可选。
	MinScore float64 `desc:"最低相关度阈值，可选"`

	// SearchFilter is the search filter (optional).
	// 可选的检索过滤条件。
	SearchFilter *SearchFilter `desc:"可选的检索过滤条件"`

	// SearchMode selects a vectorstore mode or retriever.SearchModeGraph for scoped graph evidence.
	// 检索模式。
	SearchMode int `desc:"检索模式"`
}

// ConversationMessage represents a message in conversation history.
// It's an alias to the query package type for API compatibility.
// ConversationMessage 表示一条会话历史消息，是 query 包对应类型的别名，用于保持 API 兼容。
type ConversationMessage = query.ConversationMessage

// SearchResult represents the result of a knowledge search.
// SearchResult 表示一次知识检索的结果。
type SearchResult struct {
	// Document is the best matching document.
	// 最匹配的文档。
	Document *document.Document `desc:"最匹配的文档"`
	// Score is the relevance score (0.0 to 1.0).
	// 相关度得分，范围为 0.0 至 1.0。
	Score float64 `desc:"相关度得分，范围为 0.0 至 1.0"`
	// Text is the document content for agent context.
	// 供 Agent 作为上下文使用的文档内容。
	Text string `desc:"供 Agent 作为上下文使用的文档内容"`

	// Documents is the top N documents
	// 排名前 N 的文档结果。
	Documents []*Result `desc:"排名前 N 的文档结果"`
}

// Result represents the result of a knowledge search.
// Result 表示一条知识检索结果。
type Result struct {
	// Document is the best matching document.
	// 命中的文档。
	Document *document.Document `desc:"命中的文档"`
	// Score is the relevance score (0.0 to 1.0).
	// 该文档的相关度得分，范围为 0.0 至 1.0。
	Score float64 `desc:"该文档的相关度得分，范围为 0.0 至 1.0"`
}

// SearchFilter represents filtering criteria for vector search.
// SearchFilter 表示向量检索的过滤条件。
type SearchFilter struct {
	// DocumentIDs filters results to specific document DocumentIDs.
	// 仅匹配指定文档 ID。
	DocumentIDs []string `desc:"仅匹配指定文档 ID"`
	// Metadata filters results by metadata key-value pairs.
	// 按元数据键值对过滤。
	Metadata map[string]any `desc:"按元数据键值对过滤"`

	// FilterCondition is the universal condition applied to all search results.
	// It is compatible with all storage engines.
	// 应用于检索结果的通用过滤表达式，可供各存储引擎使用。
	FilterCondition *searchfilter.UniversalFilterCondition `desc:"应用于检索结果的通用过滤表达式，可供各存储引擎使用"`
}

// MetadataFieldPrefix is re-exported from source package for convenience.
// Fields with this prefix (e.g., "metadata.category") are treated as metadata fields
// and will be processed accordingly by each vector store implementation.
// Fields without this prefix are treated as system fields or custom top-level fields.
// MetadataFieldPrefix 是从 source 包重新导出的元数据字段前缀。各向量存储将带此前缀的字段（例如 metadata.category）作为元数据处理，不带此前缀的字段则视为系统字段或自定义顶层字段。
const MetadataFieldPrefix = source.MetadataFieldPrefix
