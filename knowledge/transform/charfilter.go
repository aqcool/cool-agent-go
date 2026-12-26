package transform

import (
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
)

// CharFilter removes specific characters or strings from document content.
// This is useful for preprocessing documents before chunking.
// 从文档中移除指定字符或字符串，适用于分块前的预处理。
type CharFilter struct {
	replacer *strings.Replacer `desc:"文本替换器"`
}

// NewCharFilter creates a CharFilter that removes the specified characters or strings.
//
// Example:
//
//	filter := transform.NewCharFilter("\n", "\t", "\r")
//
// 创建移除指定字符或字符串的过滤器，例如过滤换行符、制表符和回车符。
func NewCharFilter(charsToRemove ...string) *CharFilter {
	args := make([]string, 0, len(charsToRemove)*2)
	for _, char := range charsToRemove {
		if char == "" {
			continue
		}
		args = append(args, char, "")
	}
	return &CharFilter{
		replacer: strings.NewReplacer(args...),
	}
}

// Preprocess applies the character filter to documents before chunking.
// 分块前过滤文档字符。
func (cf *CharFilter) Preprocess(docs []*document.Document) ([]*document.Document, error) {
	return cf.transform(docs)
}

// Postprocess returns documents unchanged (no-op for CharFilter).
// 字符过滤器在后处理阶段原样返回文档。
func (cf *CharFilter) Postprocess(docs []*document.Document) ([]*document.Document, error) {
	return docs, nil
}

// transform applies the character filter transformation to documents.
// 对文档执行字符过滤。
func (cf *CharFilter) transform(docs []*document.Document) ([]*document.Document, error) {
	if len(docs) == 0 {
		return docs, nil
	}

	result := make([]*document.Document, 0, len(docs))
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		cleaned := cf.cleanContent(doc.Content)
		result = append(result, cf.createProcessedDoc(doc, cleaned))
	}
	return result, nil
}

// cleanContent applies all character filters to the content.
// 对内容应用所有字符过滤规则。
func (cf *CharFilter) cleanContent(content string) string {
	return cf.replacer.Replace(content)
}

// createProcessedDoc creates a new document with processed content.
// 用处理后的内容创建新文档。
func (cf *CharFilter) createProcessedDoc(original *document.Document, content string) *document.Document {
	metadata := make(map[string]any)
	for k, v := range original.Metadata {
		metadata[k] = v
	}

	return &document.Document{
		ID:        original.ID,
		Name:      original.Name,
		Content:   content,
		Metadata:  metadata,
		CreatedAt: original.CreatedAt,
		UpdatedAt: time.Now().UTC(),
	}
}

// Name returns the name of this transformer.
// 返回转换器名称。
func (cf *CharFilter) Name() string {
	return "CharFilter"
}
