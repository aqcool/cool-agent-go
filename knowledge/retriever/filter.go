package retriever

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/internal/filter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Graph seeds may be shared across items. Evaluate filters on the actual
// supporting chunks, before computing ranks or substituting parent text.
func (s *Scoped) hybridHits(ctx context.Context, searcher store.ChunkSearcher, vectors []*RelevantDocument, text string, limit int, query *Query, match filter.Predicate) ([]*RelevantDocument, error) {
	var lists [][]*RelevantDocument
	if searcher != nil {
		lists = [][]*RelevantDocument{vectors, nil}
	}
	graphIndex := len(lists)
	if s.Graph != nil {
		lists = append(lists, nil)
	}
	// Full-text and graph stores have no common filter API. Widen a channel
	// only if it filled its window but too few of its candidates matched.
	lexical, graph := searcher != nil, s.Graph != nil
	for n, retry := limit, 0; ; retry++ {
		var err error
		if lexical {
			lists[1], err = s.lexical(ctx, searcher, text, n)
			if err != nil {
				return nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if graph {
			lists[graphIndex], err = s.Graph(ctx, s.Scope, text, n)
			if err != nil {
				return nil, fmt.Errorf("search graph evidence: %w", err)
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if match == nil {
			return s.resolveChunks(ctx, query.Text, fuseHits(s.Scope, lists, query.MinScore))
		}
		visible, docs, err := s.matchingChunks(ctx, lists, match)
		if err != nil {
			return nil, err
		}
		accepted := make([][]*RelevantDocument, len(lists))
		for i, list := range lists {
			accepted[i] = matchingHits(s.Scope, list, docs, limit)
		}
		needsMore := func(i int) bool { return len(lists[i]) >= n && len(accepted[i]) < limit }
		lexical = lexical && needsMore(1)
		graph = graph && needsMore(graphIndex)
		if (!lexical && !graph) || retry == 3 || n > math.MaxInt/2 {
			return s.resolveVisible(ctx, query.Text, visible, fuseHits(s.Scope, accepted, query.MinScore))
		}
		n *= 2
	}
}

func documentFilter(q *QueryFilter) (filter.Predicate, error) {
	var condition filter.Predicate
	if q.FilterCondition != nil {
		var err error
		condition, err = (&filter.Converter{MultiValue: true}).Convert(q.FilterCondition)
		if err != nil {
			return nil, err
		}
		if condition == nil {
			return nil, store.ErrInvalid
		}
	}
	return func(doc *document.Document) bool {
		if len(q.DocumentIDs) > 0 && !slices.Contains(q.DocumentIDs, doc.ID) {
			return false
		}
		for key, want := range q.Metadata {
			if got, ok := doc.Metadata[key]; !ok || !filter.Equal(got, want) {
				return false
			}
		}
		return condition == nil || condition(doc)
	}, nil
}

type itemReader interface {
	GetItems(context.Context, store.Scope, []int64) ([]store.Item, error)
}

func (s *Scoped) matchingChunks(ctx context.Context, lists [][]*RelevantDocument, match filter.Predicate) (map[int64]store.Chunk, map[int64]*document.Document, error) {
	reader, ok := s.Store.(itemReader)
	if !ok {
		return nil, nil, errors.New("filtered hybrid search requires item reads")
	}
	var ids []int64
	for _, list := range lists {
		_, refs := scopedHits(s.Scope, list)
		ids = append(ids, refs...)
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	visible, err := visibleChunks(ctx, s.Store, s.Scope, ids)
	if err != nil {
		return nil, nil, err
	}
	items := map[int64]*store.Item{}
	var itemIDs []int64
	for _, row := range visible {
		if _, ok := items[row.ItemID]; !ok {
			itemIDs = append(itemIDs, row.ItemID)
			items[row.ItemID] = nil
		}
	}
	rows, err := reader.GetItems(ctx, s.Scope, itemIDs)
	if err != nil {
		return nil, nil, err
	}
	for i := range rows {
		item := &rows[i]
		if item.Scope == s.Scope && item.Status != store.StatusDisabled && item.ProcessStatus == store.ProcessStatusReady {
			items[item.ID] = item
		}
	}
	docs := map[int64]*document.Document{}
	for id, row := range visible {
		item := items[row.ItemID]
		if item == nil || row.Type == store.ChunkTypeParent {
			continue
		}
		doc := chunk.Indexed(row, item)
		doc.CreatedAt, doc.UpdatedAt = item.CreatedAt, item.UpdatedAt
		if match(doc) {
			docs[id] = doc
		}
	}
	return visible, docs, nil
}

func matchingHits(scope store.Scope, list []*RelevantDocument, docs map[int64]*document.Document, limit int) []*RelevantDocument {
	var out []*RelevantDocument
	seen := map[int64]bool{}
	for _, hit := range list {
		if hit == nil || hit.Document == nil || !chunk.MatchesScope(hit.Document.Metadata, scope) {
			continue
		}
		m := hit.Document.Metadata
		id := chunk.ID(m, "chunk_id")
		if doc := docs[id]; doc != nil && !seen[id] && chunk.ID(m, "item_id") == chunk.ID(doc.Metadata, "item_id") {
			out = append(out, &RelevantDocument{Document: doc})
			seen[id] = true
			if len(out) == limit {
				break
			}
		}
	}
	return out
}
