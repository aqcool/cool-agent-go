package retriever

import (
	"context"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// resolveChunks rechecks ranked hits against the authorized store. Visible parents
// replace their children once, preserving the best child's score and source location.
// The caller owns the returned documents. The inputs are left unchanged.
func (s *Scoped) resolveChunks(ctx context.Context, query string, hits []*RelevantDocument) ([]*RelevantDocument, error) {
	db, scope := s.Store, s.Scope
	candidates, ids := scopedHits(scope, hits)
	if len(ids) == 0 {
		return nil, nil
	}
	visible, err := visibleChunks(ctx, db, scope, ids)
	if err != nil {
		return nil, err
	}
	return s.resolveVisible(ctx, query, visible, candidates)
}

func visibleChunks(ctx context.Context, db store.Chunks, scope store.Scope, ids []int64) (map[int64]store.Chunk, error) {
	rows, err := db.GetChunks(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	visible := make(map[int64]store.Chunk, len(rows))
	for _, row := range rows {
		if row.Scope == scope && row.Status != store.StatusDisabled {
			visible[row.ID] = row
		}
	}
	return visible, checkSources(ctx, db, scope, visible)
}

func (s *Scoped) resolveVisible(ctx context.Context, query string, visible map[int64]store.Chunk, candidates []*RelevantDocument) ([]*RelevantDocument, error) {
	parents, err := resolveParents(ctx, s.Store, s.Scope, visible, candidates)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var out []*RelevantDocument
	for _, hit := range candidates {
		m := hit.Document.Metadata
		child, ok := visible[chunk.ID(m, "chunk_id")]
		if !ok || child.Type == store.ChunkTypeParent || child.ItemID != chunk.ID(m, "item_id") {
			continue
		}
		contextChunk := child
		if child.ParentIndex != nil {
			key := parentKey{child.ItemID, *child.ParentIndex}
			if parent, ok := parents[key]; ok {
				contextChunk = parent
			}
		}
		if seen[contextChunk.ID] {
			continue
		}
		seen[contextChunk.ID] = true
		doc := hit.Document.Clone()
		doc.Content = contextChunk.Content
		doc.EmbeddingText = ""
		if child.Type == chunk.FAQQuestion {
			answer, err := s.answer(ctx, query, child, contextChunk)
			if err != nil {
				return nil, err
			}
			if answer == "" {
				continue
			}
			doc.Content = answer
			doc.Metadata["standard_question"] = child.Metadata["standard_question"]
			question, _ := child.Metadata[chunk.QuestionText].(string)
			if question == "" {
				question = child.Content
			}
			doc.Metadata["matched_question"] = question
		}
		if refs, ok := child.Metadata[chunk.SourceRefs]; ok {
			doc.Metadata["generation_refs"] = refs
		}
		doc.Metadata[source.MetaChunkIndex] = child.Index
		doc.Metadata["context_chunk_id"] = strconv.FormatInt(contextChunk.ID, 10)
		if contextChunk.ID != child.ID {
			doc.Metadata["parent_chunk_id"] = doc.Metadata["context_chunk_id"]
		}
		const ast = codeast.TrpcAstMetaPrefix
		for _, key := range []string{ast + "file_path", ast + "line_start", ast + "line_end"} {
			if value, ok := child.Metadata[key]; ok {
				doc.Metadata[key] = value
			}
		}
		delete(doc.Metadata, source.MetaLocator)
		if loc := child.Locator; len(loc.Pages) > 0 || loc.StartMS != nil || loc.StartByte != nil {
			doc.Metadata[source.MetaLocator] = loc
		}
		out = append(out, &RelevantDocument{Document: doc, Score: hit.Score})
	}
	return out, nil
}

func scopedHits(scope store.Scope, hits []*RelevantDocument) ([]*RelevantDocument, []int64) {
	ids := make([]int64, 0, len(hits))
	var candidates []*RelevantDocument
	for _, hit := range hits {
		if hit == nil || hit.Document == nil {
			continue
		}
		m := hit.Document.Metadata
		id := chunk.ID(m, "chunk_id")
		if !chunk.MatchesScope(m, scope) || id <= 0 {
			continue
		}
		candidates = append(candidates, hit)
		ids = append(ids, id)
		if id := chunk.ID(m, "parent_chunk_id"); id > 0 {
			ids = append(ids, id)
		}
	}
	return candidates, ids
}

type parentKey struct {
	itemID int64
	index  int
}

// A store can resolve all missing parents with one scoped self-join.
type parentReader interface {
	GetChunkParents(context.Context, store.Scope, []int64) ([]store.Chunk, error)
}

func resolveParents(ctx context.Context, db store.Chunks, scope store.Scope, visible map[int64]store.Chunk, hits []*RelevantDocument) (map[parentKey]store.Chunk, error) {
	parents := map[parentKey]store.Chunk{}
	add := func(row store.Chunk) {
		if row.Scope == scope && row.Type == store.ChunkTypeParent && row.Status != store.StatusDisabled {
			parents[parentKey{row.ItemID, row.Index}] = row
		}
	}
	for _, row := range visible {
		add(row)
	}
	var children []int64
	needed := map[parentKey]bool{}
	// An indexed parent ID was already checked by GetChunks. Its absence
	// means the parent is unavailable, so only discover IDs for unhinted hits.
	for _, hit := range hits {
		m := hit.Document.Metadata
		row := visible[chunk.ID(m, "chunk_id")]
		if row.ParentIndex == nil || row.ItemID != chunk.ID(m, "item_id") || chunk.ID(m, "parent_chunk_id") > 0 {
			continue
		}
		key := parentKey{row.ItemID, *row.ParentIndex}
		if _, found := parents[key]; !found {
			children = append(children, row.ID)
			needed[key] = true
		}
	}
	if len(children) == 0 {
		return parents, nil
	}
	var rows []store.Chunk
	var err error
	if reader, ok := db.(parentReader); ok {
		rows, err = reader.GetChunkParents(ctx, scope, children)
	} else {
		rows, err = lookupParents(ctx, db, scope, needed)
	}
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		add(row)
	}
	return parents, nil
}

// ListChunks includes disabled records. Only use it for ID discovery, then
// check visibility through GetChunks before using any content.
func lookupParents(ctx context.Context, db store.Chunks, scope store.Scope, needed map[parentKey]bool) ([]store.Chunk, error) {
	last := map[int64]int{}
	for key := range needed {
		last[key.itemID] = max(last[key.itemID], key.index)
	}
	var ids []int64
	for itemID, through := range last {
		var page store.Page
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			result, err := db.ListChunks(ctx, scope, itemID, page)
			if err != nil {
				return nil, err
			}
			for _, row := range result.Rows {
				if row.Scope == scope && row.ItemID == itemID && needed[parentKey{itemID, row.Index}] {
					ids = append(ids, row.ID)
				}
			}
			if result.NextCursor == "" || len(result.Rows) == 0 || result.Rows[len(result.Rows)-1].Index >= through {
				break
			}
			page.Cursor = result.NextCursor
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return db.GetChunks(ctx, scope, ids)
}
