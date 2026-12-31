package knowledge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/internal/delivery"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type hookStore struct{ ingestStore }

func (db *hookStore) GetKnowledge(_ context.Context, scope store.Scope) (*store.Knowledge, error) {
	return &store.Knowledge{Scope: scope, KnowledgeSpec: store.KnowledgeSpec{MetadataSchema: store.MetadataSchema{
		{Key: "year", Type: store.FieldTypeInteger, Filterable: true}, {Key: "item_id", Type: store.FieldTypeString},
	}}}, nil
}

func TestIngestHooks(t *testing.T) {
	ctx := delivery.WithRetry(context.Background(), "task", 2)
	db := &hookStore{}
	db.scope = store.Scope{TenantID: 4, KnowledgeID: 5}
	item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "memory://file", ParserKey: "test"}})
	require.NoError(t, err)
	index := &ingestIndex{}
	reader := &originalReader{Reader: strings.NewReader("original")}
	var stages, errorsSeen []string
	notifyErr := errors.New("notification failed")
	attempts := 0
	h := knowledge.Hooks{
		OnProgress: func(_ context.Context, e knowledge.HookEvent) { stages = append(stages, e.Stage) },
		OnError: func(_ context.Context, e knowledge.HookEvent, err error) {
			require.ErrorIs(t, err, notifyErr)
			errorsSeen = append(errorsSeen, e.Stage)
		},
		BeforeIngest: func(_ context.Context, e knowledge.HookEvent, s store.ItemSpec) error {
			require.Equal(t, item.ID, e.ItemID)
			require.Equal(t, db.scope, e.Scope)
			require.Equal(t, "task", e.TaskID)
			require.Equal(t, 3, e.Attempt)
			require.Equal(t, item.URI, s.URI)
			return nil
		},
		BeforeParse: func(_ context.Context, _ knowledge.HookEvent, in *extractor.Input) error {
			in.Filename = "test.txt"
			return nil
		},
		AfterParse: func(_ context.Context, _ knowledge.HookEvent, d *extractor.Document) error {
			d.Blocks[0].Text = "redacted"
			return nil
		},
		BeforeChunk: func(_ context.Context, _ knowledge.HookEvent, d *extractor.Document) error {
			d.Blocks[0].Text += " layout"
			return nil
		},
		AfterChunk: func(_ context.Context, _ knowledge.HookEvent, s []store.ChunkSpec) error {
			s[0].Content += " chunk"
			return nil
		},
		BeforeIndex: func(_ context.Context, _ knowledge.HookEvent, s store.ChunkSpec) (store.Metadata, error) {
			require.Equal(t, "redacted layout chunk", s.Content)
			return store.Metadata{"year": 2026}, nil
		},
		AfterIndex: func(context.Context, knowledge.HookEvent) error {
			attempts++
			if attempts == 1 {
				return notifyErr
			}
			return nil
		},
		AfterIngest: func(context.Context, knowledge.HookEvent) error {
			require.Equal(t, store.ProcessStatusReady, item.ProcessStatus)
			return nil
		},
	}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithHooks(h), knowledge.WithVectorStore(index),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: reader}, nil
		}),
		knowledge.WithParser("test", parseFunc(func(_ context.Context, in extractor.Input) (*extractor.Document, error) {
			require.Equal(t, "test.txt", in.Filename)
			return &extractor.Document{Blocks: []extractor.Block{{Text: "secret"}}}, nil
		})))
	task := worker.Task{Scope: db.scope, Type: worker.ItemIngest, ItemID: item.ID}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, []string{"before_ingest", "open", "before_parse", "parse", "after_parse", "before_chunk", "chunk", "after_chunk", "before_index", "commit", "index", "after_index", "after_ingest"}, stages)
	require.Equal(t, []string{"after_index"}, errorsSeen)
	require.Equal(t, 2, attempts)
	require.Len(t, index.docs, 1)
	require.Equal(t, "redacted layout chunk", index.docs[0].Content)
	require.Equal(t, int64(2026), index.docs[0].Metadata["year"])
	stages = nil
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, []string{"before_ingest", "index", "after_index", "after_ingest"}, stages)
	require.Equal(t, 1, reader.closed)
	require.Len(t, index.docs, 2)
	require.Equal(t, index.docs[0], index.docs[1])
}

func TestHookRejectionBeforeCommit(t *testing.T) {
	denied := errors.New("denied")
	for name, h := range map[string]knowledge.Hooks{
		"before_parse": {BeforeParse: func(context.Context, knowledge.HookEvent, *extractor.Input) error { return denied }},
		"after_chunk":  {AfterChunk: func(_ context.Context, _ knowledge.HookEvent, s []store.ChunkSpec) error { s[0].Index = 2; return nil }},
		"before_index": {BeforeIndex: func(context.Context, knowledge.HookEvent, store.ChunkSpec) (store.Metadata, error) {
			return store.Metadata{"item_id": "123"}, nil
		}},
		"bad_type": {BeforeIndex: func(context.Context, knowledge.HookEvent, store.ChunkSpec) (store.Metadata, error) {
			return store.Metadata{"year": "yesterday"}, nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			db := &hookStore{}
			db.scope = store.Scope{KnowledgeID: 5}
			item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "memory://file", ParserKey: "test"}})
			require.NoError(t, err)
			reader := &originalReader{Reader: strings.NewReader("data")}
			index := &ingestIndex{}
			var reported error
			h.OnError = func(_ context.Context, e knowledge.HookEvent, err error) {
				reported = err
				require.Equal(t, item.ID, e.ItemID)
			}
			kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithHooks(h), knowledge.WithVectorStore(index),
				knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
					return extractor.Input{Reader: reader}, nil
				}),
				knowledge.WithParser("test", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
					return &extractor.Document{Blocks: []extractor.Block{{Text: "body"}}}, nil
				})))
			err = kb.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: db.scope, ItemID: item.ID})
			require.Error(t, err)
			require.ErrorIs(t, reported, err)
			if name == "before_parse" {
				require.ErrorIs(t, err, denied)
			}
			require.Equal(t, 1, reader.closed)
			require.Equal(t, store.ProcessStatusFailed, item.ProcessStatus)
			require.Empty(t, db.chunks)
			require.Empty(t, index.docs)
		})
	}
}

func TestSearchHooksRestrictAndFormat(t *testing.T) {
	ctx := context.Background()
	db := &hybridStore{}
	db.scope = store.Scope{TenantID: 4, KnowledgeID: 5}
	_, err := db.CreateItem(ctx, db.scope, store.NewItem{Metadata: store.Metadata{"class": "public"}})
	require.NoError(t, err)
	rows, err := db.ReplaceChunks(ctx, db.scope, 1, []store.ChunkSpec{{Content: "internal", Metadata: store.Metadata{"year": 2024}}, {Index: 1, Content: "allowed", Metadata: store.Metadata{"year": 2025}}}, nil)
	require.NoError(t, err)
	db.rows = []store.ChunkHit{{Chunk: rows[0]}, {Chunk: rows[1]}}
	vec := &rankedHits{}
	var failures []string
	h := knowledge.Hooks{
		BeforeSearch: func(_ context.Context, e knowledge.HookEvent, q string) (*searchfilter.UniversalFilterCondition, error) {
			require.Equal(t, db.scope, e.Scope)
			return searchfilter.GreaterThan("metadata.year", 2024), nil
		},
		AfterSearch: func(_ context.Context, _ knowledge.HookEvent, d document.Document) (string, error) {
			d.Metadata["item_id"] = "999"
			return "[" + d.Content + "]", nil
		},
		OnError: func(_ context.Context, e knowledge.HookEvent, _ error) { failures = append(failures, e.Stage) },
	}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope), knowledge.WithRetriever(vec), knowledge.WithHybridSearch(nil),
		knowledge.WithHooks(h), knowledge.WithHooks(knowledge.Hooks{AfterSearch: func(_ context.Context, _ knowledge.HookEvent, d document.Document) (string, error) {
			return d.Content + "!", nil
		}}))
	cond := searchfilter.Equal("metadata.class", "public")
	req := &knowledge.SearchRequest{Query: "find", MaxResults: 1, SearchFilter: &knowledge.SearchFilter{FilterCondition: cond}}
	got, err := kb.Search(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "[allowed]!", got.Text)
	require.Equal(t, got.Text, got.Documents[0].Document.Content)
	require.Equal(t, "1", got.Document.Metadata["item_id"])
	require.Same(t, cond, req.SearchFilter.FilterCondition)
	require.Equal(t, searchfilter.OperatorAnd, vec.filter.FilterCondition.Operator)
	req.SearchFilter.FilterCondition = searchfilter.Equal("metadata.class", "private")
	_, err = kb.Search(ctx, req)
	require.ErrorContains(t, err, "no relevant documents")
	require.Equal(t, []string{"search"}, failures)
}
