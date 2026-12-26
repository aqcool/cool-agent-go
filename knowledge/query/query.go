// Package query provides query enhancement and processing for knowledge systems.
// query 包提供知识检索的查询增强和处理功能。
package query

import "context"

// Enhancer enhances knowledge search queries for better search results.
// Enhancer 增强知识检索查询以改善检索结果。
type Enhancer interface {
	// EnhanceQuery improves a knowledge search query by expanding or rephrasing it.
	// Context includes conversation history for better understanding.
	// EnhanceQuery 通过扩展或改写文本来改善查询，可借助会话历史理解上下文。
	EnhanceQuery(ctx context.Context, req *Request) (*Enhanced, error)
}

// Request represents a query enhancement request with context.
// Request 表示带上下文的查询增强请求。
type Request struct {
	// Query is the knowledge search query text, usually from an LLM tool call.
	// 原始检索文本，通常来自模型的工具调用。
	Query string `desc:"原始检索文本，通常来自模型的工具调用"`

	// History contains recent conversation messages for context.
	// Should be limited to last N messages to avoid overwhelming the enhancer.
	// 供查询增强使用的近期会话消息，建议只传入最近 N 条。
	History []ConversationMessage `desc:"供查询增强使用的近期会话消息，建议只传入最近 N 条"`

	// UserID can help with personalized query enhancement.
	// 可用于个性化增强的用户 ID。
	UserID string `desc:"可用于个性化增强的用户 ID"`

	// SessionID can help with session-specific context.
	// 可用于获取会话相关上下文的会话 ID。
	SessionID string `desc:"可用于获取会话相关上下文的会话 ID"`
}

// ConversationMessage represents a message in conversation history.
// ConversationMessage 表示一条会话历史消息。
type ConversationMessage struct {
	// Role indicates if this is from user or assistant.
	// 消息角色，例如用户或助手。
	Role string `desc:"消息角色，例如用户或助手"`

	// Content is the message content.
	// 消息正文。
	Content string `desc:"消息正文"`

	// Timestamp when the message was sent.
	// 消息的发送时间戳。
	Timestamp int64 `desc:"消息的发送时间戳"`
}

// Enhanced represents an enhanced search query.
// Enhanced 表示增强后的检索查询。
type Enhanced struct {
	// Enhanced is the improved query text.
	// 增强后的查询文本。
	Enhanced string `desc:"增强后的查询文本"`

	// Keywords contains extracted key terms.
	// 从查询提取的关键词。
	Keywords []string `desc:"从查询提取的关键词"`
}
