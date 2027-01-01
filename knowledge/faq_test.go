package knowledge_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/faq"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

func TestFAQIngestionAndSearch(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db := &hybridStore{}
	db.scope = scope
	_, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://faq", ParserKey: "faq"}})
	require.NoError(t, err)
	index := &ingestIndex{}
	const raw = `[{"standard_question":"退款流程","similar_questions":["如何退费"," 如何退费 ","退款流程"],"negative_questions":["No Refund"],"answers":["提交申请","等待审核"]},{"standard_question":"资料","answers":["申请表"]}]`
	k := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithVectorStore(index),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: "faq", Parser: faq.Parser{}, Chunker: chunking.Auto{Size: 2}}}),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader(raw)}, nil
		}))
	require.NoError(t, k.HandleTask(ctx, worker.Task{Scope: scope, Type: worker.ItemIngest, ItemID: 1}))
	require.Len(t, index.docs, 3)
	require.Equal(t, "退款流程", index.docs[0].Content)
	require.Equal(t, "如何退费", index.docs[1].Content)
	data, err := json.Marshal(index.docs)
	require.NoError(t, err)
	require.NotContains(t, string(data), "No Refund")
	require.NotContains(t, string(data), "提交申请")
	rows := db.chunks[1]
	require.Len(t, rows, 5)
	require.Equal(t, 3, *rows[4].ParentIndex)
	db.rows = []store.ChunkHit{{Chunk: rows[2]}, {Chunk: rows[1]}}
	ranked := &rankedHits{hits: []*retriever.RelevantDocument{{Document: index.docs[1], Score: .85}, {Document: index.docs[0], Score: .7}}}
	for _, hybrid := range []bool{false, true} {
		opts := []knowledge.Option{knowledge.WithKnowStore(db), knowledge.WithSearchScope(scope), knowledge.WithRetriever(ranked)}
		if hybrid {
			opts = append(opts, knowledge.WithHybridSearch(nil))
		}
		search := knowledge.New(opts...)
		got, err := search.Search(ctx, &knowledge.SearchRequest{Query: "如何退费"})
		require.NoError(t, err)
		require.Len(t, got.Documents, 1)
		require.Equal(t, "提交申请\n\n等待审核", got.Text)
		require.Equal(t, "退款流程", got.Document.Metadata["standard_question"])
		require.Equal(t, "如何退费", got.Document.Metadata["matched_question"])
		_, err = search.Search(ctx, &knowledge.SearchRequest{Query: " no REFUND "})
		require.ErrorIs(t, err, knowledge.ErrNoResults)
		rows[0].Status = store.StatusDisabled
		_, err = search.Search(ctx, &knowledge.SearchRequest{Query: "如何退费"})
		require.ErrorIs(t, err, knowledge.ErrNoResults)
		rows[0].Status = store.StatusEnabled
		data, err = json.Marshal(rows[0].Metadata)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(data, &rows[0].Metadata))
	}
	ranked.hits = append(ranked.hits, &retriever.RelevantDocument{Document: index.docs[2], Score: .65})
	search := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(scope), knowledge.WithRetriever(ranked))
	got, err := search.Search(ctx, &knowledge.SearchRequest{Query: "no refund"})
	require.NoError(t, err)
	require.Len(t, got.Documents, 1)
	require.Equal(t, "申请表", got.Text)
}

func TestFAQValidation(t *testing.T) {
	p := faq.Parser{}
	ctx := context.Background()
	for _, s := range []string{"", "[]", "{}", `{"standard_question":"test","answers":[" "]}`, `{"standard_question":"foo","negative_questions":["Foo"],"answers":["ok"]}`, `[{"standard_question":"foo","answers":["x"]},{}]`} {
		d, err := p.Parse(ctx, extractor.Input{Reader: strings.NewReader(s)})
		require.Error(t, err)
		require.Nil(t, d)
	}
	d, err := p.Parse(ctx, extractor.Input{Reader: strings.NewReader(`{"standard_question":"test","answers":["one"," ","ONE"]}`)})
	require.NoError(t, err)
	parts, err := chunking.Chunk(ctx, d, nil)
	require.NoError(t, err)
	require.Len(t, parts, 2)
	require.Equal(t, "one\n\nONE", parts[0].Content)
	require.Equal(t, "test", parts[1].Content)
}
