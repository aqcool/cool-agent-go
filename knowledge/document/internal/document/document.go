// Package document provides a document internal utils.
// document 包提供文档处理的内部工具。
package document

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
)

// CreateDocument creates a new document with the given content and name.
// CreateDocument 根据给定内容和名称创建文档。
func CreateDocument(content string, name string) *document.Document {
	return &document.Document{
		ID:        GenerateDocumentID(name, content),
		Name:      name,
		Content:   content,
		Metadata:  make(map[string]any),
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
}

// CreateDocumentFromPayload creates a document from a code AST payload.
// CreateDocumentFromPayload 根据代码 AST 载荷创建文档。
func CreateDocumentFromPayload(payload *codeast.DocumentPayload) *document.Document {
	if payload == nil {
		return nil
	}
	doc := CreateDocument(payload.Content, payload.Name)
	for k, v := range payload.Metadata {
		doc.Metadata[k] = v
	}
	doc.EmbeddingText = payload.EmbeddingText
	return doc
}

// GenerateDocumentID generates a unique ID for a document.
// Uses content hash for identification and random bytes for uniqueness.
// GenerateDocumentID 根据内容哈希和随机字节生成文档 ID；哈希用于标识内容，随机字节用于区分文档。
func GenerateDocumentID(name string, content string) string {
	// Content hash (first 8 bytes = 16 hex chars)
	// 取内容哈希的前 8 字节，编码为 16 个十六进制字符。
	hash := sha256.Sum256([]byte(content))
	contentHash := hex.EncodeToString(hash[:8])

	// Random bytes for uniqueness (8 bytes = 16 hex chars)
	// 使用 8 个随机字节区分文档，编码为 16 个十六进制字符。
	randomBytes := make([]byte, 8)
	if _, err := rand.Read(randomBytes); err != nil {
		// Fallback to timestamp-based uniqueness if crypto/rand fails
		// crypto/rand 失败时，改用时间戳区分文档。
		ts := time.Now().UnixNano()
		for i := 0; i < 8; i++ {
			randomBytes[i] = byte(ts >> (i * 8))
		}
	}
	randomStr := hex.EncodeToString(randomBytes)

	return strings.ReplaceAll(name, " ", "_") + "_" + contentHash + "_" + randomStr
}
