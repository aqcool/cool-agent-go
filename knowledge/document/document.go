// Package document provides document processing functionality for knowledge management.
// document 包提供知识管理所需的文档处理功能。
package document

import (
	"time"
)

// Document represents a text document with metadata.
// Document 表示带元数据的文本文档。
type Document struct {
	// ID is the unique identifier of the document.
	// 文档的唯一标识。
	ID string `json:"id,omitempty" desc:"文档的唯一标识"`

	// Name is the name or title of the document.
	// 文档名称或标题。
	Name string `json:"name,omitempty" desc:"文档名称或标题"`

	// Content is the text content of the document.
	// 文档正文。
	Content string `json:"content" desc:"文档正文"`

	// EmbeddingText is the text used for embedding generation.
	// If empty, Content will be used for embedding.
	// This allows readers to provide a specialized representation
	// (e.g., metadata JSON) for better retrieval accuracy.
	// 用于生成嵌入向量的文本；为空时使用正文。读取器可以提供专门用于检索的表示，例如元数据 JSON。
	EmbeddingText string `json:"embedding_text,omitempty" desc:"用于生成嵌入向量的文本；为空时使用正文"`

	// Metadata contains additional information about the document.
	// 文档的附加元数据。
	Metadata map[string]any `json:"metadata,omitempty" desc:"文档的附加元数据"`

	// CreatedAt is the creation timestamp of the document.
	// 文档的创建时间。
	CreatedAt time.Time `json:"created_at,omitempty" desc:"文档的创建时间"`

	// UpdatedAt is the last update timestamp of the document.
	// 文档的最后更新时间。
	UpdatedAt time.Time `json:"updated_at,omitempty" desc:"文档的最后更新时间"`
}

// IsEmpty checks if the document has no content.
// 文档为 nil 或正文为空字符串时返回 true；仅含空白字符的正文不算空。
func (d *Document) IsEmpty() bool {
	if d == nil || d.Content == "" {
		return true
	}
	return false
}

// Clone creates a deep copy of the document.
// 复制文档并新建元数据映射；映射中的嵌套对象仍与原文档共享。
func (d *Document) Clone() *Document {
	clone := &Document{
		ID:            d.ID,
		Name:          d.Name,
		Content:       d.Content,
		EmbeddingText: d.EmbeddingText,
		CreatedAt:     d.CreatedAt,
		UpdatedAt:     d.UpdatedAt,
	}

	if d.Metadata != nil {
		clone.Metadata = make(map[string]any)
		for k, v := range d.Metadata {
			clone.Metadata[k] = v
		}
	}
	return clone
}
