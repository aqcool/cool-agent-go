package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/graphstore"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	kt "github.com/aqcool/cool-agent-go/knowledge/tool"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore/inmemory"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/tool"
	"github.com/stretchr/testify/require"
)

type hybridStore struct {
	parentStore
	rows []store.ChunkHit
	text string
	err  error
}

func (s *hybridStore) GetItems(_ context.Context, scope store.Scope, ids []int64) ([]store.Item, error) {
	var rows []store.Item
	for _, id := range ids {
		if id > 0 && id <= int64(len(s.items)) && s.items[id-1].Scope == scope {
			rows = append(rows, *s.items[id-1])
		}
	}
	return rows, nil
}

func (s *hybridStore) SearchChunks(_ context.Context, scope store.Scope, text string, limit int) ([]store.ChunkHit, error) {
	if scope != s.scope || limit <= 0 {
		return nil, store.ErrInvalid
	}
	s.text = text
	return s.rows[:min(limit, len(s.rows))], s.err
}

func TestScopedHybridSearch(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db := &hybridStore{}
	db.scope = scope
	start, end := int64(0), int64(2000)
	_, err := db.CreateItem(ctx, scope, store.NewItem{})
	require.NoError(t, err)
	rows, err := db.ReplaceChunks(ctx, scope, 1, []store.ChunkSpec{
		{Content: "first"},
		{Index: 1, Content: "speech", Locations: []location.Span{{StartMS: &start, EndMS: &end}}},
		{Index: 2, Content: "page", Locations: []location.Span{{BlockID: "a", Page: 4}}},
	}, nil)
	require.NoError(t, err)
	db.rows = []store.ChunkHit{{Chunk: rows[1]}, {Chunk: rows[2]}}
	hit := func(id, tenant string) *retriever.RelevantDocument {
		return &retriever.RelevantDocument{Score: .8, Document: &document.Document{Metadata: map[string]any{
			"tenant_id": tenant, "knowledge_id": "9", "item_id": "1", "chunk_id": id, source.MetaLocations: "spoof",
		}}}
	}
	first := hit("100", "7")
	vec := &rankedHits{hits: []*retriever.RelevantDocument{hit("102", "8"), first, first, hit("101", "7")}}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(scope), knowledge.WithRetriever(vec), knowledge.WithHybridSearch(nil))
	q := &knowledge.SearchRequest{Query: "speech", MaxResults: 3}
	got, err := kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, got.Documents, 3)
	require.Equal(t, "speech", got.Text)
	require.InDelta(t, (1+61.0/62)/2, got.Score, 1e-10)
	require.Equal(t, rows[1].Locations, got.Document.Metadata[source.MetaLocations])
	require.Equal(t, rows[2].Locations, got.Documents[2].Document.Metadata[source.MetaLocations])
	require.NotContains(t, got.Documents[1].Document.Metadata, source.MetaLocations)
	require.Equal(t, "spoof", first.Document.Metadata[source.MetaLocations])
	require.Equal(t, .8, first.Score)
	q.MinScore = .6
	got, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, got.Documents, 1)
	q.MinScore = 0
	rows[1].Status = store.StatusDisabled
	q.MaxResults = 1
	got, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Equal(t, "first", got.Text)
	require.Len(t, got.Documents, 1)
	db.err = errors.New("offline")
	_, err = kb.Search(ctx, q)
	require.ErrorIs(t, err, db.err)
	q.SearchFilter = &knowledge.SearchFilter{Metadata: map[string]any{"class": "internal"}}
	_, err = kb.Search(ctx, q)
	require.ErrorIs(t, err, db.err)
	db.err = nil
	db.items[0].Metadata = store.Metadata{"class": "internal"}
	got, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Equal(t, .5, got.Score)
	require.Equal(t, "internal", vec.filter.Metadata["class"])
	q.SearchFilter = nil
	q.SearchMode = vectorstore.SearchModeVector
	_, err = kb.Search(ctx, q)
	require.NoError(t, err)
	q.SearchMode = vectorstore.SearchModeHybrid
	_, err = knowledge.New(knowledge.WithHybridSearch(nil)).Search(ctx, q)
	require.ErrorContains(t, err, "scope")
}

type relationModel struct {
	model.Model
	text  string
	calls int
}

func (m *relationModel) GenerateContent(_ context.Context, req *model.Request) (<-chan *model.Response, error) {
	m.calls++
	ch := make(chan *model.Response, 1)
	ch <- &model.Response{Choices: []model.Choice{{Message: model.NewAssistantMessage(m.text)}}}
	close(ch)
	return ch, nil
}

type factStore struct {
	graphstore.Store
	nodes     []*graph.Node
	edges     []*graph.Edge
	err       error
	traversed bool
}

func (g *factStore) AddNodes(_ context.Context, n []*graph.Node) error { g.nodes = n; return g.err }
func (g *factStore) AddEdges(_ context.Context, e []*graph.Edge) error { g.edges = e; return nil }
func (g *factStore) Traverse(_ context.Context, q *graph.TraverseQuery) (*graph.TraverseResult, error) {
	if q.Direction != graph.DirectionIn || q.MaxDepth != 1 {
		return nil, errors.New("invalid expansion")
	}
	g.traversed = true
	return &graph.TraverseResult{Nodes: g.nodes}, nil
}

type factEmbedding struct{ embedder.Embedder }

func (factEmbedding) GetEmbedding(_ context.Context, text string) ([]float64, error) {
	if strings.Contains(text, ":relation:") {
		return []float64{-1}, nil
	}
	return []float64{1}, nil
}

func TestMediaGraphEvidenceAndRetry(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 9}
	db := &hybridStore{}
	db.scope = scope
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "media"}})
	require.NoError(t, err)
	task := worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: item.ID}
	const fact = `{"subject":"李明","predicate":"参观","object":"档案馆"}`
	m := &relationModel{text: `{"relations":[` + fact + `,` + fact + `]}`}
	g := &factStore{err: errors.New("graph offline")}
	base := knowledge.NewGraphKnowledge(knowledge.WithGraphStore(g), knowledge.WithGraphEmbedder(factEmbedding{}), knowledge.WithGraphVectorStore(inmemory.New()))
	const spoken = "李明参观了档案馆。"
	start, end := int64(0), int64(1234)
	parser := parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		return &extractor.Document{Blocks: []extractor.Block{{Type: extractor.BlockTranscript, Text: spoken, Locations: []location.Span{{StartMS: &start, EndMS: &end}}}}}, nil
	})
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(scope), knowledge.WithParser("media", parser),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("")}, nil
		}),
		knowledge.WithGraphIndex(base, knowledge.WithGraphExtraction(m)), knowledge.WithRetriever(&rankedHits{}), knowledge.WithHybridSearch(base))
	require.ErrorIs(t, kb.HandleTask(ctx, task), g.err)
	require.Equal(t, store.ProcessStatusReady, item.ProcessStatus)
	const key = source.MetaPrefix + "relations"
	metadata := db.chunks[1][0].Metadata
	require.Equal(t, []graph.Relation{{Subject: "李明", Predicate: "参观", Object: "档案馆"}}, metadata[key])
	firstID := g.nodes[0].ID
	g.err = nil
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, m.calls)
	require.Len(t, g.nodes, 4)
	require.Len(t, g.edges, 3)
	require.Equal(t, "SUBJECT", g.edges[0].Type)
	require.Equal(t, "OBJECT", g.edges[1].Type)
	got, err := kb.Search(ctx, &knowledge.SearchRequest{Query: "李明"})
	require.NoError(t, err)
	require.True(t, g.traversed)
	require.NotContains(t, got.Document.Metadata, key)
	metadata[key] = "[" + fact + "]"
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, firstID, g.nodes[0].ID)
	metadata[key] = strings.ReplaceAll("["+fact+"]", "李明", "王强")
	require.ErrorContains(t, kb.HandleTask(ctx, task), "ungrounded")
	require.Equal(t, 1, m.calls)
	require.Equal(t, spoken, got.Text)
	require.Equal(t, "100", got.Document.Metadata["chunk_id"])
	require.Equal(t, []location.Span{{StartMS: &start, EndMS: &end}}, got.Document.Metadata[source.MetaLocations])
	db.chunks[1][0].Status = store.StatusDisabled
	_, err = kb.Search(ctx, &knowledge.SearchRequest{Query: "李明"})
	require.ErrorContains(t, err, "no relevant documents")
	m.text = strings.ReplaceAll(m.text, "李明", "王强")
	item.ProcessStatus = store.ProcessStatusPending
	require.ErrorContains(t, kb.HandleTask(ctx, task), "ungrounded")
	require.Equal(t, store.ProcessStatusFailed, item.ProcessStatus)
}

func TestDocumentRelationsAreOptIn(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{KnowledgeID: 9}
	m := &relationModel{text: `{"relations":[{"subject":"王强","predicate":"创办","object":"晨报"}]}`}
	g := &factStore{}
	base := knowledge.NewGraphKnowledge(knowledge.WithGraphStore(g), knowledge.WithGraphEmbedder(factEmbedding{}), knowledge.WithGraphVectorStore(inmemory.New()))
	for _, tc := range []struct {
		name      string
		enabled   bool
		graph     *graph.Data
		wantCalls int
	}{
		{name: "disabled"},
		{name: "parser graph", enabled: true, graph: &graph.Data{Nodes: []*graph.Node{{ID: "original", Content: "code"}}}},
		{name: "plain text", enabled: true, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.calls = 0
			g.nodes, g.edges = nil, nil
			db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
			item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "document"}})
			require.NoError(t, err)
			var opts []knowledge.GraphIndexOption
			if tc.enabled {
				opts = append(opts, knowledge.WithGraphExtraction(m))
			}
			kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithGraphIndex(base, opts...),
				knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
					return extractor.Input{Reader: strings.NewReader("")}, nil
				}), knowledge.WithParser("document", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
					return &extractor.Document{Graph: tc.graph, Blocks: []extractor.Block{{Text: "王强创办晨报。"}}}, nil
				})))
			require.NoError(t, kb.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: item.ID}))
			require.Equal(t, tc.wantCalls, m.calls)
			switch {
			case tc.graph != nil:
				require.Equal(t, tc.graph.Nodes[0].ID, g.nodes[0].ID)
				require.Equal(t, tc.graph.Nodes[0].Content, g.nodes[0].Content)
				require.Nil(t, tc.graph.Nodes[0].Metadata)
			case tc.enabled:
				require.Len(t, g.nodes, 4)
				require.Equal(t, "王强 创办 晨报", g.nodes[0].Content)
				require.Equal(t, g.nodes[0].ID, g.edges[0].FromID)
				require.Equal(t, g.nodes[1].ID, g.edges[0].ToID)
				require.Equal(t, g.nodes[2].ID, g.edges[1].ToID)
			default:
				require.Empty(t, g.nodes)
			}
		})
	}
}

type recordingReranker struct {
	calls int
	input []string
	query *reranker.Query
	err   error
}

func (r *recordingReranker) Rerank(_ context.Context, q *reranker.Query, hits []*reranker.Result) ([]*reranker.Result, error) {
	r.calls++
	r.query = q
	for _, h := range hits {
		r.input = append(r.input, h.Document.Content)
	}
	if len(hits) > 1 {
		hits[0], hits[1] = hits[1], hits[0]
	}
	return hits, r.err
}

func TestHybridLexicalParentsBeforeRerank(t *testing.T) {
	ctx := context.Background()
	db := &hybridStore{}
	db.scope = store.Scope{TenantID: 7, KnowledgeID: 9}
	_, err := db.CreateItem(ctx, db.scope, store.NewItem{})
	require.NoError(t, err)
	p := 0
	rows, err := db.ReplaceChunks(ctx, db.scope, 1, []store.ChunkSpec{
		{Type: store.ChunkTypeParent, Content: "full paragraph"},
		{Index: 1, ParentIndex: &p, Content: "first", Locations: []location.Span{{Page: 4}}},
		{Index: 2, ParentIndex: &p, Content: "second"},
		{Index: 3, Content: "another paragraph"},
		{Index: 4, Content: "disabled", Status: store.StatusDisabled},
	}, nil)
	require.NoError(t, err)
	db.rows = []store.ChunkHit{{Chunk: rows[1]}, {Chunk: rows[2]}, {Chunk: rows[3]}, {Chunk: rows[4]}}
	rank := &recordingReranker{}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope),
		knowledge.WithHybridSearch(nil), knowledge.WithVectorStore(inmemory.New()), knowledge.WithEmbedder(factEmbedding{}), knowledge.WithReranker(rank))
	q := &knowledge.SearchRequest{Query: "paragraph"}
	got, err := kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, got.Documents, 2)
	require.Equal(t, 1, rank.calls)
	require.Equal(t, []string{"full paragraph", "another paragraph"}, rank.input)
	require.Equal(t, "another paragraph", got.Text)
	child := got.Documents[1].Document
	require.Equal(t, "101", child.Metadata["chunk_id"])
	require.Equal(t, "100", child.Metadata["context_chunk_id"])
	require.Equal(t, "100", child.Metadata["parent_chunk_id"])
	require.Equal(t, rows[1].Locations, child.Metadata[source.MetaLocations])
	rows[0].Status = store.StatusDisabled
	got, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, got.Documents, 3)
	require.Equal(t, "second", got.Text)
	rank.err = errors.New("reranker failed")
	_, err = kb.Search(ctx, q)
	require.ErrorIs(t, err, rank.err)
}

type graphHits struct {
	knowledge.GraphKnowledge
	request *knowledge.SearchRequest
	doc     *document.Document
}

func (g *graphHits) Search(_ context.Context, req *knowledge.SearchRequest) (*knowledge.SearchResult, error) {
	g.request = req
	return &knowledge.SearchResult{Documents: []*knowledge.Result{{Document: g.doc}}}, nil
}

type hybridEnhancer struct{ calls int }

func (e *hybridEnhancer) EnhanceQuery(_ context.Context, q *query.Request) (*query.Enhanced, error) {
	e.calls++
	return &query.Enhanced{Enhanced: q.Query + " expanded"}, nil
}

func TestHybridRerankBeforeLimit(t *testing.T) {
	ctx := context.Background()
	db := &hybridStore{}
	db.scope = store.Scope{TenantID: 7, KnowledgeID: 9}
	_, err := db.CreateItem(ctx, db.scope, store.NewItem{})
	require.NoError(t, err)
	rows, err := db.ReplaceChunks(ctx, db.scope, 1, []store.ChunkSpec{
		{Content: "vector"}, {Index: 1, Content: "lexical"}, {Index: 2, Content: "graph"},
	}, nil)
	require.NoError(t, err)
	db.rows = []store.ChunkHit{{Chunk: rows[1]}}
	ref := func(id string) *document.Document {
		return &document.Document{ID: id, Content: "stale", Metadata: map[string]any{
			"tenant_id": "7", "knowledge_id": "9", "item_id": "1", "chunk_id": id,
		}}
	}
	vectors := inmemory.New()
	require.NoError(t, vectors.Add(ctx, ref("100"), []float64{1}))
	g := &graphHits{doc: ref("102")}
	rank := &recordingReranker{}
	enhance := &hybridEnhancer{}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope),
		knowledge.WithVectorStore(vectors), knowledge.WithEmbedder(factEmbedding{}),
		knowledge.WithHybridSearch(g), knowledge.WithReranker(rank), knowledge.WithQueryEnhancer(enhance))
	got, err := kb.Search(ctx, &knowledge.SearchRequest{Query: "find", UserID: "user", SessionID: "session", MaxResults: 1})
	require.NoError(t, err)
	require.Equal(t, 1, enhance.calls)
	require.Equal(t, "find expanded", db.text)
	require.Equal(t, db.text, g.request.Query)
	require.Equal(t, "7", g.request.SearchFilter.Metadata["tenant_id"])
	require.Equal(t, 1, rank.calls)
	require.Equal(t, []string{"vector", "lexical", "graph"}, rank.input)
	require.Equal(t, &reranker.Query{Text: "find", FinalQuery: db.text, UserID: "user", SessionID: "session"}, rank.query)
	require.Len(t, got.Documents, 1)
	require.Equal(t, "lexical", got.Text)
}

func TestFilteredHybridTool(t *testing.T) {
	ctx := context.Background()
	db := &hybridStore{}
	db.scope = store.Scope{TenantID: 7, KnowledgeID: 9}
	_, err := db.CreateItem(ctx, db.scope, store.NewItem{Metadata: store.Metadata{
		"class": "internal", "year": json.Number("2025"), "tags": []any{"news", "archive"},
	}})
	require.NoError(t, err)
	rows, err := db.ReplaceChunks(ctx, db.scope, 1, []store.ChunkSpec{
		{Content: "wrong", Metadata: store.Metadata{"team": "other"}},
		{Index: 1, Content: "lexical", Metadata: store.Metadata{"team": "sales"}},
		{Index: 2, Content: "graph", Metadata: store.Metadata{"team": "sales"}},
		{Index: 3, Content: "vector", Metadata: store.Metadata{"team": "sales"}},
	}, nil)
	require.NoError(t, err)
	db.rows = []store.ChunkHit{{Chunk: rows[0]}, {Chunk: rows[1]}}
	ref := func(id string) *document.Document {
		return &document.Document{ID: id, Content: "stale", Metadata: map[string]any{
			"tenant_id": "7", "knowledge_id": "9", "item_id": "1", "chunk_id": id, "team": "sales",
		}}
	}
	v := &rankedHits{hits: []*retriever.RelevantDocument{{Document: ref("100")}, {Document: ref("103")}}}
	g := &graphHits{doc: ref("102")}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope), knowledge.WithRetriever(v), knowledge.WithHybridSearch(g))
	cond := searchfilter.And(searchfilter.Between("metadata.year", 2024, 2026), searchfilter.In("metadata.tags", "archive"))
	search := kt.NewKnowledgeSearchTool(kb, kt.WithFilter(map[string]any{"team": "sales"}), kt.WithConditionedFilter(cond))
	got, err := search.(tool.CallableTool).Call(ctx, []byte(`{"query":"find"}`))
	require.NoError(t, err)
	resp := got.(*kt.KnowledgeSearchResponse)
	var texts []string
	for _, hit := range resp.Documents {
		texts = append(texts, hit.Text)
	}
	require.Equal(t, []string{"vector", "lexical", "graph"}, texts)
	require.Equal(t, "find", db.text)
	require.Equal(t, "find", g.request.Query)
	require.NotNil(t, v.filter.FilterCondition)
	q := &knowledge.SearchRequest{Query: "find", SearchFilter: &knowledge.SearchFilter{DocumentIDs: []string{"kb:7:9:102"}, Metadata: map[string]any{"class": "internal"}}}
	r, err := kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, r.Documents, 1)
	require.Equal(t, "graph", r.Text)
	q.SearchMode = retriever.SearchModeGraph
	db.err = errors.New("full-text search unavailable")
	v.filter = nil
	r, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Equal(t, "graph", r.Text)
	require.Nil(t, v.filter)
	q.SearchFilter.Metadata["tenant_id"] = "8"
	_, err = kb.Search(ctx, q)
	require.ErrorContains(t, err, "no relevant documents")
	q.SearchFilter = &knowledge.SearchFilter{FilterCondition: &searchfilter.UniversalFilterCondition{Operator: "invalid"}}
	_, err = kb.Search(ctx, q)
	require.ErrorContains(t, err, "unsupported operation")
}

func TestScopedGraphEvidence(t *testing.T) {
	ctx := context.Background()
	db := &parentStore{}
	db.scope = store.Scope{TenantID: 7, KnowledgeID: 9}
	_, err := db.CreateItem(ctx, db.scope, store.NewItem{})
	require.NoError(t, err)
	rows, err := db.ReplaceChunks(ctx, db.scope, 1, []store.ChunkSpec{{Content: "visible evidence"}}, nil)
	require.NoError(t, err)
	graph := &graphHits{doc: &document.Document{Metadata: map[string]any{"tenant_id": "7", "knowledge_id": "9", "item_id": "1", "chunk_id": "100"}}}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope), knowledge.WithHybridSearch(graph))
	q := &knowledge.SearchRequest{Query: "fact", SearchMode: retriever.SearchModeGraph, MinScore: 1}
	result, err := kb.Search(ctx, q)
	require.NoError(t, err)
	require.Equal(t, "visible evidence", result.Text)
	require.Equal(t, 1.0, result.Score)
	rows[0].Status = store.StatusDisabled
	_, err = kb.Search(ctx, q)
	require.ErrorIs(t, err, knowledge.ErrNoResults)
	_, err = knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope)).Search(ctx, q)
	require.ErrorContains(t, err, "requires a graph")
	q.Query = ""
	_, err = kb.Search(ctx, q)
	require.ErrorContains(t, err, "query text")
}
