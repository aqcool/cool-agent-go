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
	"github.com/aqcool/cool-agent-go/knowledge/location"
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
	d, err := p.Parse(ctx, extractor.Input{Reader: strings.NewReader(`[{"standard_question":"Q","answers":["A"]},{}]`)})
	require.Nil(t, d)
	require.EqualError(t, err, "faq: entry 2: missing standard question or answer")
	d, err = p.Parse(ctx, extractor.Input{Reader: strings.NewReader(`{"standard_question":"test","answers":["one"," ","ONE"]}`)})
	require.NoError(t, err)
	parts, err := chunking.Chunk(ctx, d, nil)
	require.NoError(t, err)
	require.Len(t, parts, 2)
	require.Equal(t, "one\n\nONE", parts[0].Content)
	require.Equal(t, "test", parts[1].Content)
}

func TestFAQCSVHeadersAndRows(t *testing.T) {
	parse := func(raw string) (*extractor.Document, error) {
		return (faq.Parser{}).Parse(context.Background(), extractor.Input{Filename: "q.csv", Reader: strings.NewReader(raw)})
	}
	for _, tc := range []struct{ raw, want string }{
		{"question,答案\nQ,A", "missing header standard_question"},
		{"标准问,answer\nQ,A", "missing header answers"},
		{"标准问,答案, answers \nQ,A,B", "duplicate header answers"},
		{"标准问,标准问题,答案\nQ,Q2,A", "duplicate header standard_question"},
		{"标准问,答案,反例,反例问题\nQ,A,B,C", "duplicate header negative_questions"},
		{"标准问,答案,similar_questions,similar_questions\nQ,A,B,C", "duplicate header similar_questions"},
		{"标准问,答案\nQ,\"A\nB\"\n\nQ2,", "line 5"},
		{"标准问,答案,反例\nQ,A,Q", "conflicting questions"},
		{"标准问,答案\nQ,A\nQ2", "wrong number of fields"},
		{"标准问,答案\n,\n", "no entries"},
	} {
		doc, err := parse(tc.raw)
		require.ErrorContains(t, err, tc.want, tc.raw)
		require.Nil(t, doc)
	}
	_, err := (faq.Parser{}).ParseStrict(context.Background(), extractor.Input{Filename: "q.csv", Reader: strings.NewReader("备注,标准问,答案\n1,Q,A")})
	require.ErrorContains(t, err, "unknown header")
	doc, err := parse("\ufeff备注, 答案 ,标准问题,相似问,反例问题\r\n1,\"A\r\nB\",Q,Alias,No\r\n, , ,\r\n2,C,Q,,")
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 2)
	require.Equal(t, extractor.FAQ{StandardQuestion: "Q", Answers: []string{"A", "B"}, SimilarQuestions: []string{"Alias"}, NegativeQuestions: []string{"No"}}, *doc.Blocks[0].FAQ)
	require.Equal(t, "2", doc.Blocks[1].ID)
	require.Equal(t, []string{"C"}, doc.Blocks[1].FAQ.Answers)
}

func TestFAQSpreadsheetRegions(t *testing.T) {
	ctx := context.Background()
	header := []string{"标准问", "答案"}
	block := func(page int, area string, rows ...[]string) extractor.Block {
		return extractor.Block{ID: area, Locations: []location.Span{{Page: page, Range: area}}, Table: &extractor.Table{Rows: rows}}
	}
	layout := &extractor.Document{
		Pages: []extractor.Page{{Name: "FAQ"}, {Name: "Other"}},
		Blocks: []extractor.Block{
			block(1, "A1:B2", header, []string{"Q", "A"}),
			block(1, "A4:B4", []string{"Q2", "答案"}),
			block(2, "A1:B4", []string{"answers", "standard_question"}, nil, []string{" ", " "}, []string{"C", "Q3"}),
		},
	}
	layout.Blocks[1].ContinuedFrom = layout.Blocks[0].ID
	p := faq.Parser{Spreadsheet: parseFunc(func(_ context.Context, in extractor.Input) (*extractor.Document, error) {
		require.True(t, strings.HasSuffix(in.Filename, ".xlsx"))
		return layout, nil
	})}
	parse := func() (*extractor.Document, error) {
		return p.Parse(ctx, extractor.Input{Filename: "questions", ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Reader: strings.NewReader("xlsx")})
	}
	doc, err := parse()
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 3)
	require.Equal(t, "Q2", doc.Blocks[1].FAQ.StandardQuestion)
	require.Equal(t, []string{"答案"}, doc.Blocks[1].FAQ.Answers)
	require.Equal(t, "Q3", doc.Blocks[2].FAQ.StandardQuestion)
	strict := func() (*extractor.Document, error) {
		return p.ParseStrict(ctx, extractor.Input{Filename: "q.xlsx", Reader: strings.NewReader("xlsx")})
	}
	actual, err := strict()
	require.NoError(t, err)
	require.Equal(t, doc, actual)
	layout.Blocks[2].Table.Rows[0] = []string{"answers", "standard_question", "备注"}
	_, err = strict()
	require.ErrorContains(t, err, "unknown header")
	layout.Blocks[2].Table.Rows[0] = []string{"answers", "standard_question"}
	layout.Blocks[2].ContinuedFrom = layout.Blocks[1].ID
	layout.Blocks[2].Table.HeaderRows = 1
	doc, err = parse()
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 3)
	require.Equal(t, "Q3", doc.Blocks[2].FAQ.StandardQuestion)
	for _, tc := range []struct {
		b    extractor.Block
		want string
	}{
		{block(1, "A4:B5", []string{"部门", "负责人"}, []string{"市场部", "小王"}), "missing header"},
		{block(2, "A4:B4", []string{"Q2", "B"}), "missing header"},
		{block(1, "C4:D4", []string{"Q2", "B"}), "missing header"},
		{block(2, "A1:C2", []string{"标准问", "答案", "answers"}, []string{"Q", "A", "B"}), "duplicate header answers"},
		{block(2, "A1:B2", header, []string{"Q"}), "row 2"},
	} {
		layout.Blocks = append(layout.Blocks[:1], tc.b)
		doc, err = parse()
		require.ErrorContains(t, err, tc.want)
		require.ErrorContains(t, err, tc.b.Locations[0].Range)
		require.Nil(t, doc)
	}
}
