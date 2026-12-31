package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/graphstore"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore/inmemory"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type evidenceStore struct {
	graphstore.Store
	nodes   map[string]*graph.Node
	edges   map[[3]string]*graph.Edge
	edgeErr error
}

func (g *evidenceStore) AddNodes(_ context.Context, nodes []*graph.Node) error {
	if g.nodes == nil {
		g.nodes = map[string]*graph.Node{}
	}
	for _, n := range nodes {
		g.nodes[n.ID] = n
	}
	return nil
}

func (g *evidenceStore) AddEdges(_ context.Context, edges []*graph.Edge) error {
	if g.edgeErr != nil {
		return g.edgeErr
	}
	if g.edges == nil {
		g.edges = map[[3]string]*graph.Edge{}
	}
	for _, e := range edges {
		if g.nodes[e.FromID] == nil || g.nodes[e.ToID] == nil {
			return errors.New("missing edge endpoint")
		}
		g.edges[[3]string{e.FromID, e.Type, e.ToID}] = e
	}
	return nil
}

func (g *evidenceStore) Traverse(_ context.Context, q *graph.TraverseQuery) (*graph.TraverseResult, error) {
	if q.Direction != graph.DirectionIn || q.MaxDepth != 1 {
		return nil, errors.New("unexpected traversal")
	}
	out := &graph.TraverseResult{}
	for _, e := range g.edges {
		if slices.Contains(q.StartIDs, e.ToID) && slices.Contains(q.EdgeTypes, e.Type) {
			out.Nodes = append(out.Nodes, g.nodes[e.FromID])
		}
	}
	return out, nil
}

type seedIndex struct {
	vectorstore.VectorStore
	kinds []any
}

func (v *seedIndex) Search(ctx context.Context, q *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	v.kinds = append(v.kinds, q.Filter.Metadata[source.MetaPrefix+"graph_kind"])
	return v.VectorStore.Search(ctx, q)
}

func TestSharedRelationSources(t *testing.T) {
	ctx := context.Background()
	db := &hybridStore{}
	db.scope = store.Scope{TenantID: 2, KnowledgeID: 9}
	item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "memory://a", ParserKey: "text"}})
	require.NoError(t, err)
	g := &evidenceStore{}
	seeds := &seedIndex{VectorStore: inmemory.New()}
	base := knowledge.NewGraphKnowledge(knowledge.WithGraphStore(g), knowledge.WithGraphVectorStore(seeds), knowledge.WithGraphEmbedder(factEmbedding{}))
	parser := parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		return &extractor.Document{Blocks: []extractor.Block{{Text: "A knows B"}, {Text: "B is someone A knows"}}}, nil
	})
	m := &relationModel{text: `{"relations":[{"subject":"A","predicate":"knows","object":"B"}]}`}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope), knowledge.WithRetriever(&rankedHits{}),
		knowledge.WithGraphIndex(base, knowledge.WithGraphExtraction(m)), knowledge.WithHybridSearch(base),
		knowledge.WithParser("text", parser), knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("")}, nil
		}))
	task := worker.Task{Type: worker.ItemIngest, Scope: db.scope, ItemID: item.ID}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 2, m.calls)
	require.Len(t, g.nodes, 5)
	require.Len(t, g.edges, 4)
	var sources []string
	for _, e := range g.edges {
		if e.Type == "SUPPORTS" {
			require.Equal(t, "A knows B", g.nodes[e.ToID].Content)
			sources = append(sources, g.nodes[e.FromID].Metadata["chunk_id"].(string))
		}
	}
	require.ElementsMatch(t, []string{"100", "101"}, sources)
	q := &knowledge.SearchRequest{Query: "A"}
	result, err := kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, result.Documents, 2)
	require.Equal(t, []any{"entity", "relation"}, seeds.kinds)
	db.chunks[1][0].Metadata["class"] = "private"
	db.chunks[1][1].Metadata["class"] = "public"
	q.SearchFilter = &knowledge.SearchFilter{Metadata: map[string]any{"class": "public"}}
	result, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, result.Documents, 1)
	require.Equal(t, "B is someone A knows", result.Text)
	require.NotContains(t, result.Document.Metadata, source.MetaPrefix+"relations")
	q.SearchFilter = nil
	q.Query = ":relation:"
	db.chunks[1][0].Status = store.StatusDisabled
	result, err = kb.Search(ctx, q)
	require.NoError(t, err)
	require.Len(t, result.Documents, 1)
	require.Equal(t, "B is someone A knows", result.Text)
}

type commitStore struct {
	hybridStore
	err error
}

func (db *commitStore) ReplaceChunks(ctx context.Context, scope store.Scope, item int64, specs []store.ChunkSpec, artifacts map[string]string) ([]store.Chunk, error) {
	if db.err != nil {
		return nil, db.err
	}
	b, err := json.Marshal(specs)
	if err != nil {
		return nil, err
	}
	var persisted []store.ChunkSpec
	if err = json.Unmarshal(b, &persisted); err != nil {
		return nil, err
	}
	return db.ingestStore.ReplaceChunks(ctx, scope, item, persisted, artifacts)
}

func TestParserGraphCommitReplayAndLocation(t *testing.T) {
	ctx := context.Background()
	db := &commitStore{err: errors.New("commit failed")}
	db.scope = store.Scope{TenantID: 12, KnowledgeID: 4}
	item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "memory://source", ParserKey: "code"}})
	require.NoError(t, err)
	g := &evidenceStore{}
	base := knowledge.NewGraphKnowledge(knowledge.WithGraphStore(g), knowledge.WithGraphVectorStore(inmemory.New()), knowledge.WithGraphEmbedder(factEmbedding{}))
	calls := 0
	parser := parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		calls++
		return &extractor.Document{
			Graph: &graph.Data{
				Nodes: []*graph.Node{{ID: "f", Content: "func f()"}, {ID: "g", Content: "func g()"}, {ID: "package"}},
				Edges: []*graph.Edge{{FromID: "f", ToID: "g", Type: "CALLS"}},
			},
			Blocks: []extractor.Block{
				{ID: "f", Text: "func f()", Metadata: map[string]any{"trpc_ast_file_path": "file.go", "trpc_ast_line_start": 8, "trpc_ast_line_end": 11}},
				{ID: "g", Text: "func g()"},
			},
		}, nil
	})
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(db.scope), knowledge.WithRetriever(&rankedHits{}),
		knowledge.WithGraphIndex(base), knowledge.WithHybridSearch(base), knowledge.WithParser("code", parser),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("")}, nil
		}))
	task := worker.Task{Type: worker.ItemIngest, Scope: db.scope, ItemID: item.ID}
	require.ErrorIs(t, kb.HandleTask(ctx, task), db.err)
	require.Empty(t, g.nodes)
	require.Equal(t, store.ProcessStatusFailed, item.ProcessStatus)
	db.err = nil
	g.edgeErr = errors.New("edge write failed")
	require.ErrorIs(t, kb.HandleTask(ctx, task), g.edgeErr)
	require.Equal(t, store.ProcessStatusReady, item.ProcessStatus)
	g.edgeErr = nil
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 2, calls)
	require.Len(t, g.edges, 4)
	require.NotNil(t, g.edges[[3]string{"kb:12:4:100:source", "OWNS", "package"}])
	require.NotNil(t, g.edges[[3]string{"f", "CALLS", "g"}])
	require.Equal(t, "func f()", g.nodes["f"].Content)
	db.chunks[1][1].Status = store.StatusDisabled
	result, err := kb.Search(ctx, &knowledge.SearchRequest{Query: "f"})
	require.NoError(t, err)
	require.Equal(t, "func f()", result.Text)
	require.Equal(t, "file.go", result.Document.Metadata["trpc_ast_file_path"])
	require.EqualValues(t, 8, result.Document.Metadata["trpc_ast_line_start"])
	require.NotContains(t, result.Document.Metadata, source.MetaPrefix+"parser_graph")
}
