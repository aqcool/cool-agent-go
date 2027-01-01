package chunking

import (
	"errors"
	"maps"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Only positive questions enter the index. The visible parent owns the answer and exclusions.
func appendFAQ(out []store.ChunkSpec, b extractor.Block) ([]store.ChunkSpec, error) {
	e := b.FAQ
	if e == nil || strings.TrimSpace(e.StandardQuestion) == "" || len(e.Answers) == 0 {
		return nil, errors.New("invalid FAQ entry")
	}
	parent := len(out)
	answer := store.ChunkSpec{Type: store.ChunkTypeParent, Content: strings.Join(e.Answers, "\n\n"), Metadata: store.Metadata{chunk.FAQAnswers: e.Answers}}
	if len(e.NegativeQuestions) > 0 {
		answer.Metadata[chunk.FAQNegative] = e.NegativeQuestions
	}
	out = appendSpec(out, answer)
	for _, q := range append([]string{e.StandardQuestion}, e.SimilarQuestions...) {
		meta := store.Metadata{}
		maps.Copy(meta, b.Metadata)
		meta["standard_question"] = e.StandardQuestion
		out = appendSpec(out, store.ChunkSpec{Type: chunk.FAQQuestion, Content: q, Metadata: meta, ParentIndex: &parent})
	}
	return out, nil
}
