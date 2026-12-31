package knowledge_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type parentStore struct {
	ingestStore
	reads int
}

func (s *parentStore) ListChunks(_ context.Context, _ store.Scope, id int64, page store.Page) (store.Result[store.Chunk], error) {
	rows := s.chunks[id]
	if page.Cursor == "" {
		return store.Result[store.Chunk]{Rows: rows[:1], NextCursor: "children"}, nil
	}
	return store.Result[store.Chunk]{Rows: rows[1:]}, nil
}
func (s *parentStore) GetChunks(_ context.Context, scope store.Scope, ids []int64) ([]store.Chunk, error) {
	s.reads++
	var rows []store.Chunk
	for _, id := range ids {
		row := s.chunks[1][id-100]
		if row.Scope == scope && row.Status != store.StatusDisabled {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type rankedHits struct {
	retriever.Retriever
	hits   []*retriever.RelevantDocument
	filter *retriever.QueryFilter
}

func (r *rankedHits) Retrieve(_ context.Context, q *retriever.Query) (*retriever.Result, error) {
	r.filter = q.Filter
	return &retriever.Result{Documents: r.hits}, nil
}

func TestParentChildIngestionAndSearch(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db := &parentStore{}
	db.scope = scope
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "layout"}, Metadata: store.Metadata{"parent_chunk_id": "spoof"}})
	require.NoError(t, err)
	task := worker.Task{Scope: scope, Type: worker.ItemIngest, ItemID: item.ID}
	index := &ingestIndex{}
	parser := parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		return &extractor.Document{Blocks: []extractor.Block{{Type: extractor.BlockHeading, Text: "材料"}, {Text: "身份证明"}, {Text: "工作证明"}}}, nil
	})
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithVectorStore(index),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("")}, nil
		}),
		knowledge.WithChunker(chunking.NewFixedSizeChunking(chunking.WithChunkSize(1))),
		knowledge.WithParsers([]knowledge.ParserBinding{{
			Key: "layout", Parser: parser,
			Chunker: chunking.ParentChild{
				Parent: chunking.Auto{},
				Child:  chunking.NewFixedSizeChunking(chunking.WithChunkSize(5)),
			},
		}}))
	require.NoError(t, kb.HandleTask(ctx, task))
	rows := db.chunks[item.ID]
	require.Len(t, rows, 3)
	require.Equal(t, store.ChunkTypeParent, rows[0].Type)
	require.Equal(t, "身份证明\n\n工作证明", rows[0].Content)
	require.Len(t, index.docs, 2)
	for i, d := range index.docs {
		require.Equal(t, 0, *rows[i+1].ParentIndex)
		require.Equal(t, "100", d.Metadata["parent_chunk_id"])
		require.Equal(t, rows[i+1].Content, d.Content)
	}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, index.docs[:2], index.docs[2:])
	foreign := index.docs[0].Clone()
	foreign.Metadata["tenant_id"] = "8"
	ranked := &rankedHits{hits: []*retriever.RelevantDocument{{Document: foreign, Score: 1}, {Document: index.docs[1], Score: .9}, {Document: index.docs[0], Score: .8}}}
	search := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithRetriever(ranked), knowledge.WithSearchScope(scope))
	req := &knowledge.SearchRequest{Query: "证明", SearchFilter: &knowledge.SearchFilter{Metadata: map[string]any{"tenant_id": "bad"}}}
	got, err := search.Search(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1, db.reads)
	require.Equal(t, "bad", req.SearchFilter.Metadata["tenant_id"])
	require.Equal(t, "7", ranked.filter.Metadata["tenant_id"])
	require.Equal(t, "9", ranked.filter.Metadata["knowledge_id"])
	require.Len(t, got.Documents, 1)
	require.Equal(t, .9, got.Score)
	require.Equal(t, rows[0].Content, got.Text)
	require.Equal(t, "102", got.Document.Metadata["chunk_id"])
	require.Equal(t, "100", got.Document.Metadata["context_chunk_id"])
	require.Equal(t, rows[2].Content, index.docs[1].Content)
	rows[0].Status = store.StatusDisabled
	rows[2].Status = store.StatusDisabled
	got, err = search.Search(ctx, req)
	require.NoError(t, err)
	require.Equal(t, .8, got.Score)
	require.Equal(t, rows[1].Content, got.Text)
	rows[1].Status = store.StatusDisabled
	_, err = search.Search(ctx, req)
	require.ErrorContains(t, err, "no relevant documents")
}
