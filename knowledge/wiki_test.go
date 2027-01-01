package knowledge_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader/markdown"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type wikiStore struct {
	hybridStore
	base    store.Knowledge
	patches int
	fail    error
}

func (db *wikiStore) GetKnowledge(_ context.Context, scope store.Scope) (*store.Knowledge, error) {
	if scope != db.base.Scope {
		return nil, store.ErrNotFound
	}
	return &db.base, nil
}

func (db *wikiStore) PatchMetadata(_ context.Context, scope store.Scope, id int64, patch store.MetadataPatch) (*store.Item, error) {
	db.patches++
	if db.fail != nil {
		return nil, db.fail
	}
	item := db.items[id-1]
	if scope != item.Scope {
		return nil, store.ErrNotFound
	}
	m := maps.Clone(patch.Set)
	for k, v := range item.Metadata {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	for _, key := range patch.Unset {
		delete(m, key)
	}
	var err error
	item.Metadata, err = db.base.MetadataSchema.Normalize(m, true)
	return item, err
}

func TestWikiIngestionAndSearch(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db, queue := &wikiStore{}, &taskQueue{}
	db.base = store.Knowledge{Scope: scope, KnowledgeSpec: store.KnowledgeSpec{Type: store.KnowledgeTypeWiki, MetadataSchema: wiki.Schema()}}
	db.scope = scope
	var raw string
	handler := text.Handler{
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "md", nil },
		Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
			b, err := io.ReadAll(r)
			raw = string(b)
			return "db://policy", "", err
		},
	}
	md := reader.Parser{Reader: markdown.New(reader.WithChunk(false))}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue),
		knowledge.WithSourceHandlers([]knowledge.SourceBinding{knowledge.BindSource("text", handler)}),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: "md", Parser: md, Chunker: chunking.Auto{}}}),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader(raw)}, nil
		}),
		knowledge.WithSearchScope(scope), knowledge.WithRetriever(&rankedHits{}), knowledge.WithHybridSearch(nil))
	page := text.Input{Title: "支付", ContentType: "text/markdown", Content: "# 支付\n\n参见 [[help/refund]]",
		Metadata: store.Metadata{"wiki_slug": "help/pay", "wiki_type": "concept", "wiki_sources": []string{"policy-12"}}}
	_, err := kb.Add(ctx, scope, "text", page)
	require.NoError(t, err)
	require.Empty(t, raw)
	require.Len(t, queue.tasks, 1)
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[0]))
	require.Equal(t, page.Content, raw)
	require.Len(t, db.items, 1)
	db.rows = []store.ChunkHit{{Chunk: db.chunks[1][0]}}
	q := &knowledge.SearchRequest{Query: "支付", SearchFilter: &knowledge.SearchFilter{
		FilterCondition: searchfilter.In("metadata.wiki_links", "help/refund"),
	}}
	result, err := kb.Search(ctx, q)
	require.NoError(t, err)
	require.Equal(t, "help/pay", result.Document.Metadata["wiki_slug"])
	q.SearchFilter.FilterCondition = searchfilter.In("metadata.wiki_ancestors", "private")
	_, err = kb.Search(ctx, q)
	require.ErrorIs(t, err, knowledge.ErrNoResults)

	task := worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: 1}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, db.patches, "ready replay only refreshes the index")
	raw = "# 支付\n\n旧链接已删除"
	db.items[0].ProcessStatus = store.ProcessStatusPending
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 2, db.patches)
	require.NotContains(t, db.items[0].Metadata, "wiki_links")
	require.Equal(t, "concept", db.items[0].Metadata["wiki_type"])
	require.Contains(t, db.items[0].Metadata["wiki_sources"], "policy-12")
}

func TestWikiTypeAndSchema(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db, index := &wikiStore{}, &ingestIndex{}
	db.base.Scope = scope
	db.base.MetadataSchema = wiki.Schema()
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithVectorStore(index),
		knowledge.WithParser("custom", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
			return &extractor.Document{Blocks: []extractor.Block{{Text: "parsed [[policies]]"}}}, nil
		})),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("original")}, nil
		}))
	run := func() error {
		item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "custom"}})
		require.NoError(t, err)
		return kb.HandleTask(ctx, worker.Task{Scope: scope, Type: worker.ItemIngest, ItemID: item.ID})
	}
	db.base.Type = store.KnowledgeTypeGeneral
	require.NoError(t, run())
	db.base.Type, db.base.MetadataSchema = store.KnowledgeTypeWiki, nil
	require.NoError(t, run())
	require.Zero(t, db.patches)
	db.base.MetadataSchema = wiki.Schema()
	require.NoError(t, run())
	require.Equal(t, 1, db.patches)
	require.Equal(t, "3", index.docs[2].Metadata["wiki_slug"])
	require.Contains(t, index.docs[2].Metadata["wiki_links"], "policies")
	db.fail = errors.New("patch failed")
	require.ErrorIs(t, run(), db.fail)
	require.Equal(t, store.ProcessStatusFailed, db.items[3].ProcessStatus)
	require.Empty(t, db.chunks[4])
	require.Len(t, index.docs, 3)
}

func TestWikiBatchUsesFinalLayoutPerItem(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db, queue := &wikiStore{}, &taskQueue{}
	db.base = store.Knowledge{Scope: scope, KnowledgeSpec: store.KnowledgeSpec{
		Type: store.KnowledgeTypeWiki, MetadataSchema: wiki.Schema(),
	}}
	batch := readFunc[[]string](func(_ context.Context, _ store.Scope, uris []string, yield func(source.Material) error) error {
		for _, uri := range uris {
			if err := yield(source.Material{Parser: "md", Item: store.NewItem{ItemSpec: store.ItemSpec{URI: uri}}}); err != nil {
				return err
			}
		}
		return nil
	})
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue),
		knowledge.WithSourceHandler("batch", batch),
		knowledge.WithParser("md", reader.Parser{Reader: markdown.New(reader.WithChunk(false))}),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Filename: "page.md", Reader: strings.NewReader("draft [[old]]")}, nil
		}),
		knowledge.WithHooks(knowledge.Hooks{AfterParse: func(_ context.Context, e knowledge.HookEvent, doc *extractor.Document) error {
			doc.Blocks[0].Text = "final"
			if e.ItemID == 1 {
				doc.Blocks[0].Text += " [[2]]"
			}
			return nil
		}}))
	_, err := kb.Add(ctx, scope, "batch", []string{"db://first", "db://second"})
	require.NoError(t, err)
	require.Len(t, queue.tasks, 1)
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[0]))
	require.Len(t, db.items, 2)
	require.Equal(t, "1", db.items[0].Metadata["wiki_slug"])
	require.Contains(t, db.items[0].Metadata["wiki_links"], "2")
	require.Equal(t, "2", db.items[1].Metadata["wiki_slug"])
	require.NotContains(t, db.items[1].Metadata, "wiki_links")
	require.Equal(t, "final [[2]]", db.chunks[1][0].Content)
}
