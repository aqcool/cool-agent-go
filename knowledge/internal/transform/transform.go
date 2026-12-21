// Package knowledge provides internal knowledge utilities.
package knowledge

import (
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

// ApplyPreprocess applies a chain of transformers' Preprocess to documents.
// Returns the original documents if no transformers are provided.
func ApplyPreprocess(docs []*document.Document, transformers ...transform.Transformer) ([]*document.Document, error) {
	if len(docs) == 0 || len(transformers) == 0 {
		return docs, nil
	}

	result := docs
	var err error
	for _, t := range transformers {
		if t == nil {
			continue
		}
		result, err = t.Preprocess(result)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ApplyPostprocess applies a chain of transformers' Postprocess to documents.
// Returns the original documents if no transformers are provided.
func ApplyPostprocess(docs []*document.Document, transformers ...transform.Transformer) ([]*document.Document, error) {
	if len(docs) == 0 || len(transformers) == 0 {
		return docs, nil
	}

	result := docs
	var err error
	for _, t := range transformers {
		if t == nil {
			continue
		}
		result, err = t.Postprocess(result)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
