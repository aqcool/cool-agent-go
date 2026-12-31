package knowledge

import (
	"context"
	"errors"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/evidence"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// WithHybridSearch combines vector retrieval, Store full-text hits and optional
// graph evidence for nonblank hybrid queries. It requires WithSearchScope,
// a KnowStore implementing store.ChunkSearcher and a vector-capable retriever.
// Pass nil for two-way fusion. The borrowed graph must be isolated to the same
// authorized scope. Only nodes linked to stored chunks contribute evidence.
// Built-in graph search retrieves entity and relation seeds separately, then
// follows their supporting chunks. Custom graphs supply seeds through Search.
// Filtered queries check document IDs, metadata and conditions on the current
// visible source chunks and items before fusion. Full-text and graph windows
// may double up to three times to replace excluded candidates. Use
// retriever.SearchModeGraph to search only graph evidence without requiring
// a chunk searcher or vector index. Other modes use the original retrieval path.
// Each channel requests MaxResults (default 10). Scores are reciprocal rank sums
// normalized by the best possible sum. MinScore applies after fusion. Any channel
// error fails the search. Visible parents are merged before one final rerank and
// truncation. Custom retrievers supply vector candidates in their returned order.
// The caller owns the graph and its clients.
func WithHybridSearch(g GraphKnowledge) Option {
	return func(k *BuiltinKnowledge) { k.hybrid, k.searchGraph = true, g }
}

func (k *BuiltinKnowledge) graphEvidence(ctx context.Context, scope store.Scope, text string, limit int) ([]*retriever.RelevantDocument, error) {
	req := &SearchRequest{
		Query: text, MaxResults: limit, SearchMode: vectorstore.SearchModeVector,
		SearchFilter: &SearchFilter{Metadata: map[string]any{
			"tenant_id":    strconv.FormatInt(scope.TenantID, 10),
			"knowledge_id": strconv.FormatInt(scope.KnowledgeID, 10),
		}},
	}
	seeds, err := searchGraphSeeds(ctx, k.searchGraph, req)
	if errors.Is(err, errNoGraphSeeds) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if seeds == nil {
		return nil, errors.New("missing graph search result")
	}
	docs := make([]*document.Document, 0, len(seeds.Documents))
	if len(seeds.Documents) == 0 && seeds.Document != nil {
		docs = append(docs, seeds.Document)
	}
	for _, seed := range seeds.Documents {
		if seed != nil {
			docs = append(docs, seed.Document)
		}
	}
	evidenceDocs, err := evidence.Expand(ctx, scope, docs, limit, k.searchGraph.Traverse)
	if err != nil {
		return nil, err
	}
	out := make([]*retriever.RelevantDocument, len(evidenceDocs))
	for i, doc := range evidenceDocs {
		out[i] = &retriever.RelevantDocument{Document: doc}
	}
	return out, nil
}
