package retriever

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/internal/filter"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// SearchModeGraph selects only graph evidence in a scoped search. It requires
// nonblank text and a Graph callback. It skips chunk vector and full-text
// retrieval, and ranks visible evidence using the same rules as hybrid search.
const SearchModeGraph = -1

// Scoped restricts a borrowed retriever to visible chunks in one authorized scope.
// Store is required. All modes except SearchModeGraph also require Vector.
// Hybrid additionally requires store.ChunkSearcher.
// Filtered hybrid queries also use Store.GetItems to recheck current item fields.
type Scoped struct {
	// AnswerStrategy selects all (default), first or random for FAQ answers.
	AnswerStrategy string
	// RejectFAQ can suppress an entry after exact negative matching.
	RejectFAQ func(context.Context, store.Scope, string, []string) (bool, error)
	// Vector handles ordinary queries and supplies vector candidates for fusion.
	Vector Retriever
	// Store provides authoritative chunk contents and visibility.
	Store store.Chunks
	// Scope is supplied by the host and overrides query metadata.
	Scope store.Scope
	// Hybrid combines hybrid queries using normalized reciprocal ranks.
	Hybrid bool
	// Graph optionally returns ranked chunk references for the same scope.
	Graph func(context.Context, store.Scope, string, int) ([]*RelevantDocument, error)
	// Reranker runs after hybrid fusion and parent resolution. Nil uses the
	// DefaultRetriever's reranker, if present.
	Reranker reranker.Reranker
}

// Close leaves the borrowed components open.
func (s *Scoped) Close() error { return nil }

// Retrieve preserves caller filters and resolves visible parent context. When Hybrid is enabled,
// nonblank hybrid searches retain up to Limit matches per channel (default 10), apply MinScore
// to fused ranks, then rerank and truncate. Any channel failure aborts retrieval.
func (s *Scoped) Retrieve(ctx context.Context, q *Query) (*Result, error) {
	if q == nil || (s.Vector == nil && q.SearchMode != SearchModeGraph) || s.Store == nil || s.Scope.KnowledgeID <= 0 {
		return nil, errors.New("invalid scoped retrieval request")
	}
	var queryFilter QueryFilter
	if q.Filter != nil {
		queryFilter = *q.Filter
	}
	filtered := len(queryFilter.DocumentIDs) > 0 || len(queryFilter.Metadata) > 0 || queryFilter.FilterCondition != nil
	metadata := map[string]any{}
	maps.Copy(metadata, queryFilter.Metadata)
	metadata["tenant_id"] = strconv.FormatInt(s.Scope.TenantID, 10)
	metadata["knowledge_id"] = strconv.FormatInt(s.Scope.KnowledgeID, 10)
	queryFilter.Metadata = metadata
	request := *q
	request.Filter = &queryFilter
	graphOnly := request.SearchMode == SearchModeGraph
	if graphOnly && (s.Graph == nil || strings.TrimSpace(request.Text) == "") {
		return nil, errors.New("graph evidence search requires a graph and query text")
	}
	if graphOnly || (s.Hybrid && request.SearchMode == vectorstore.SearchModeHybrid && strings.TrimSpace(request.Text) != "") {
		var match filter.Predicate
		if filtered {
			var err error
			queryFilter.FilterCondition, err = filter.NormalizeFields(q.Filter.FilterCondition)
			if err != nil {
				return nil, err
			}
			constraints := *q.Filter
			constraints.FilterCondition = queryFilter.FilterCondition
			match, err = documentFilter(&constraints)
			if err != nil {
				return nil, fmt.Errorf("hybrid filter: %w", err)
			}
		}
		return s.hybrid(ctx, &request, match)
	}
	result, err := s.Vector.Retrieve(ctx, &request)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("missing retrieval result")
	}
	hits, err := s.resolveChunks(ctx, q.Text, result.Documents)
	if err != nil {
		return nil, fmt.Errorf("resolve knowledge chunks: %w", err)
	}
	return &Result{Documents: hits}, nil
}

func (s *Scoped) hybrid(ctx context.Context, q *Query, match filter.Predicate) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	vq := *q
	if vq.Limit <= 0 {
		vq.Limit = 10
	}
	var searcher store.ChunkSearcher
	var vectors []*RelevantDocument
	text, ranker := q.Text, s.Reranker
	if q.SearchMode != SearchModeGraph {
		var ok bool
		searcher, ok = s.Store.(store.ChunkSearcher)
		if !ok {
			return nil, errors.New("hybrid search requires a chunk searcher")
		}
		vq.SearchMode, vq.MinScore = vectorstore.SearchModeVector, 0
		var err error
		vectors, text, ranker, err = s.vectorCandidates(ctx, &vq)
		if err != nil {
			return nil, fmt.Errorf("retrieve vectors: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hits, err := s.hybridHits(ctx, searcher, vectors, text, vq.Limit, q, match)
	if err != nil {
		return nil, fmt.Errorf("resolve knowledge chunks: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := rerank(ctx, ranker, q, text, hits)
	if err != nil {
		return nil, err
	}
	result.Documents = result.Documents[:min(len(result.Documents), vq.Limit)]
	return result, nil
}

func (s *Scoped) lexical(ctx context.Context, searcher store.ChunkSearcher, text string, limit int) ([]*RelevantDocument, error) {
	rows, err := searcher.SearchChunks(ctx, s.Scope, text, limit)
	if err != nil {
		return nil, fmt.Errorf("search chunks: %w", err)
	}
	lexical := make([]*RelevantDocument, 0, len(rows))
	for _, row := range rows {
		lexical = append(lexical, &RelevantDocument{Document: chunk.Document(row.Chunk, map[string]any{})})
	}
	return lexical, nil
}

// The built-in retriever exposes candidates before reranking. Custom retrievers
// own their internal ordering and return candidates through Retrieve.
func (s *Scoped) vectorCandidates(ctx context.Context, q *Query) ([]*RelevantDocument, string, reranker.Reranker, error) {
	ranker := s.Reranker
	if dr, ok := s.Vector.(*DefaultRetriever); ok {
		if ranker == nil {
			ranker = dr.reranker
		}
		hits, text, err := dr.candidates(ctx, q)
		return hits, text, ranker, err
	}
	result, err := s.Vector.Retrieve(ctx, q)
	if err != nil {
		return nil, "", nil, err
	}
	if result == nil {
		return nil, "", nil, errors.New("missing vector results")
	}
	return result.Documents, q.Text, ranker, nil
}

func fuseHits(scope store.Scope, lists [][]*RelevantDocument, minScore float64) []*RelevantDocument {
	const offset = 60
	byID := map[int64]*RelevantDocument{}
	var ranked []*RelevantDocument
	for _, list := range lists {
		seen := map[int64]bool{}
		for _, hit := range list {
			if hit == nil || hit.Document == nil || !chunk.MatchesScope(hit.Document.Metadata, scope) {
				continue
			}
			m := hit.Document.Metadata
			id := chunk.ID(m, "chunk_id")
			if id <= 0 || seen[id] || chunk.ID(m, "item_id") <= 0 {
				continue
			}
			seen[id] = true
			if byID[id] == nil {
				byID[id] = &RelevantDocument{Document: hit.Document}
				ranked = append(ranked, byID[id])
			}
			byID[id].Score += float64(offset+1) / float64(offset+len(seen))
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Score > ranked[j].Score })
	for i, h := range ranked {
		h.Score /= float64(len(lists))
		if h.Score < minScore {
			return ranked[:i]
		}
	}
	return ranked
}
