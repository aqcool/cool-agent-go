package transform

import (
	"regexp"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
)

// CharDedup collapses consecutive repeated characters/strings into a single occurrence.
// For example, "\t\t\t\t" becomes "\t", "   " becomes " ".
// 将连续重复的字符或字符串合并为一次，例如将多个连续制表符合并为一个。
type CharDedup struct {
	patterns     []*regexp.Regexp `desc:"匹配模式列表"`
	replacements []string         `desc:"对应的替换内容"`
}

// NewCharDedup creates a CharDedup that collapses consecutive occurrences of the specified strings.
//
// Example:
//
//	dedup := transform.NewCharDedup("\t", " ", "\n")
//	// Input:  "hello\t\t\tworld   foo\n\n\nbar"
//	// Output: "hello\tworld foo\nbar"
//
// 创建去重转换器，将连续出现的指定字符串合并为一次，例如制表符、空格和换行符。
func NewCharDedup(charsToDedup ...string) *CharDedup {
	patterns := make([]*regexp.Regexp, 0, len(charsToDedup))
	replacements := make([]string, 0, len(charsToDedup))

	for _, char := range charsToDedup {
		if char == "" {
			continue
		}
		// Escape special regex characters and create pattern for 2+ consecutive occurrences
		// 转义正则特殊字符，构造匹配连续出现至少两次的表达式。
		escaped := regexp.QuoteMeta(char)
		pattern := regexp.MustCompile("(" + escaped + "){2,}")
		patterns = append(patterns, pattern)
		replacements = append(replacements, char)
	}

	return &CharDedup{
		patterns:     patterns,
		replacements: replacements,
	}
}

// Preprocess applies the character deduplication to documents before chunking.
// 分块前对文档执行字符去重。
func (cd *CharDedup) Preprocess(docs []*document.Document) ([]*document.Document, error) {
	return cd.transform(docs)
}

// Postprocess returns documents unchanged (no-op for CharDedup).
// 字符去重器在后处理阶段原样返回文档。
func (cd *CharDedup) Postprocess(docs []*document.Document) ([]*document.Document, error) {
	return docs, nil
}

// transform applies the character deduplication transformation to documents.
// 对文档执行字符去重转换。
func (cd *CharDedup) transform(docs []*document.Document) ([]*document.Document, error) {
	if len(docs) == 0 {
		return docs, nil
	}

	result := make([]*document.Document, 0, len(docs))
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		deduped := cd.dedupContent(doc.Content)
		result = append(result, cd.createProcessedDoc(doc, deduped))
	}
	return result, nil
}

// dedupContent applies all deduplication patterns to the content.
// 对内容应用全部去重模式。
func (cd *CharDedup) dedupContent(content string) string {
	result := content

	for i, pattern := range cd.patterns {
		result = pattern.ReplaceAllLiteralString(result, cd.replacements[i])
	}

	return result
}

// createProcessedDoc creates a new document with processed content.
// 用处理后的内容创建新文档。
func (cd *CharDedup) createProcessedDoc(original *document.Document, content string) *document.Document {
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
func (cd *CharDedup) Name() string {
	return "CharDedup"
}
