// Package transform provides document transformation capabilities.
// Transformers can preprocess documents before chunking and postprocess after chunking.
//
// Processing flow:
//
//	docs → Preprocess → processed docs → Chunking → chunks → Postprocess → final chunks
//
// Example usage:
//
//	import "github.com/aqcool/cool-agent-go/knowledge/transform"
//
//	// Create transformers
//	filter := transform.NewCharFilter("\n", "\t")
//	dedup := transform.NewCharDedup(" ")
//
//	docs, err := filter.Preprocess(docs)
//	if err == nil {
//		docs, err = dedup.Preprocess(docs)
//	}
//
// 提供文档转换功能。文档先预处理、再分块、最后后处理；示例为文件源配置字符过滤和空格去重。
package transform

import (
	"github.com/aqcool/cool-agent-go/knowledge/document"
)

// Transformer defines the interface for document transformers.
// Transformers can preprocess documents before chunking and postprocess after chunking.
// 定义文档转换接口，支持分块前的预处理和分块后的后处理。
type Transformer interface {
	// Preprocess applies transformation to documents before chunking.
	// Returns the input documents unchanged if no transformation is needed.
	// 分块前转换文档，无须转换时原样返回。
	Preprocess(docs []*document.Document) ([]*document.Document, error)

	// Postprocess applies transformation to documents after chunking.
	// Returns the input documents unchanged if no transformation is needed.
	// 分块后转换文档，无须转换时原样返回。
	Postprocess(docs []*document.Document) ([]*document.Document, error)

	// Name returns the name of this transformer.
	// 返回转换器名称。
	Name() string
}
