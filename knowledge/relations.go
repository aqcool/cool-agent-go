package knowledge

import (
	"context"
	"fmt"
	"maps"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/relations"
	"github.com/aqcool/cool-agent-go/knowledge/internal/evidence"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/model"
)

// WithGraphExtraction enables model-based relation extraction in WithGraphIndex.
// The borrowed model receives the text of each non-parent chunk, including media
// transcripts and captions, unless the parser supplied a graph. It must support
// concurrent tasks and JSON output. Nil disables extraction. Model errors abort
// processing before commit. Index retries reuse the stored relations.
func WithGraphExtraction(m model.Model) GraphIndexOption {
	return func(c *graphIndexConfig) { c.extraction = m }
}

func (k *BuiltinKnowledge) prepareRelations(ctx context.Context, specs []store.ChunkSpec) error {
	for i := range specs {
		s := &specs[i]
		if s.Type == store.ChunkTypeParent {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		facts, err := relations.Extract(ctx, k.graphConfig.extraction, s.Content)
		if err != nil {
			return fmt.Errorf("extract relations for chunk %d: %w", i, err)
		}
		if len(facts) > 0 {
			s.Metadata = maps.Clone(s.Metadata)
			if s.Metadata == nil {
				s.Metadata = store.Metadata{}
			}
			s.Metadata[evidence.Key] = facts
		}
	}
	return nil
}

func (k *BuiltinKnowledge) indexRelations(ctx context.Context, doc *document.Document, facts any) error {
	if k.graphIndex == nil || isNil(k.graphConfig.extraction) || facts == nil {
		return nil
	}
	data, err := evidence.Graph(doc, facts)
	if err != nil || data == nil {
		return err
	}
	return k.indexGraph(ctx, data)
}
