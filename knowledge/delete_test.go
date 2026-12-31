package knowledge_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/evidence"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore/inmemory"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type deletionStore struct {
	ingestStore
	deleted bool
}

func (db *deletionStore) DeleteItem(_ context.Context, scope store.Scope, id int64) error {
	if db.scope != scope || id != 1 {
		return store.ErrNotFound
	}
	db.deleted = true
	return nil
}

func (db *deletionStore) DeleteKnowledge(_ context.Context, scope store.Scope) error {
	if db.scope != scope {
		return store.ErrNotFound
	}
	db.deleted = true
	return nil
}

func (db *deletionStore) PurgeDeleted(ctx context.Context, scope store.Scope, id int64, release func(context.Context, store.Item, []store.Chunk) error) error {
	if !db.deleted || len(db.items) == 0 {
		return nil
	}
	if err := release(ctx, *db.items[0], db.chunks[1]); err != nil {
		return err
	}
	db.items = nil
	return nil
}

type pruneStore struct {
	evidenceStore
	t *testing.T
}

func (g *pruneStore) PruneEvidence(_ context.Context, sources, relations, entities []string) ([]string, error) {
	require.Equal(g.t, []string{"kb:2:9:100:source"}, sources)
	require.Len(g.t, relations, 1)
	require.ElementsMatch(g.t, []string{"kb:2:9:entity:A", "kb:2:9:entity:B"}, entities)
	return append(relations, "kb:2:9:entity:B"), nil
}

func TestCleanupRetriesWithCommittedEvidence(t *testing.T) {
	ctx := context.Background()
	db := &deletionStore{}
	db.scope = store.Scope{TenantID: 2, KnowledgeID: 9}
	item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "original"}})
	require.NoError(t, err)
	_, err = db.ReplaceChunks(ctx, db.scope, item.ID, []store.ChunkSpec{{
		Content: "A knows B", Metadata: store.Metadata{evidence.Key: []graph.Relation{{Subject: "A", Predicate: "knows", Object: "B"}}},
	}}, map[string]string{"layout": "layout.json", "original": item.URI})
	require.NoError(t, err)
	queue := &taskQueue{}
	seeds, vectors := inmemory.New(), inmemory.New()
	g := knowledge.NewGraphKnowledge(knowledge.WithGraphStore(&pruneStore{t: t}), knowledge.WithGraphVectorStore(seeds), knowledge.WithGraphEmbedder(factEmbedding{}))
	calls := 0
	retry := errors.New("storage offline")
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue), knowledge.WithVectorStore(vectors),
		knowledge.WithEmbedder(factEmbedding{}), knowledge.WithGraphIndex(g, knowledge.WithGraphExtraction(&relationModel{})),
		knowledge.WithArtifactCleaner(func(_ context.Context, scope store.Scope, id int64, refs map[string]string) error {
			require.Equal(t, db.scope, scope)
			require.Equal(t, item.ID, id)
			require.Equal(t, map[string]string{"layout": "layout.json"}, refs)
			calls++
			if calls == 1 {
				return retry
			}
			return nil
		}))
	require.NoError(t, kb.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: db.scope, ItemID: item.ID}))
	count := func(v *inmemory.VectorStore, want int) {
		n, err := v.Count(ctx)
		require.NoError(t, err)
		require.Equal(t, want, n)
	}
	count(seeds, 3)
	count(vectors, 1)
	id, err := kb.DeleteItem(ctx, db.scope, item.ID)
	require.NoError(t, err)
	require.Equal(t, "task-id", id)
	require.True(t, db.deleted)
	require.Equal(t, []worker.Task{{Type: worker.Cleanup, Scope: db.scope, ItemID: item.ID}}, queue.tasks)
	require.ErrorIs(t, kb.HandleTask(ctx, queue.tasks[0]), retry)
	count(vectors, 0)
	count(seeds, 1)
	_, _, err = seeds.Get(ctx, "kb:2:9:entity:A")
	require.NoError(t, err)
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[0]))
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[0]))
	require.Equal(t, 2, calls)
}

func TestDeleteOnlyQueuesAfterSoftDeletion(t *testing.T) {
	ctx := context.Background()
	db := &deletionStore{}
	db.scope = store.Scope{KnowledgeID: 7}
	queue := &taskQueue{err: errors.New("queue unavailable")}
	kb := knowledge.New(knowledge.WithKnowStore(db))
	_, err := kb.DeleteKnowledge(ctx, db.scope)
	require.Error(t, err)
	require.False(t, db.deleted)
	kb = knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue))
	_, err = kb.DeleteItem(ctx, db.scope, 0)
	require.ErrorIs(t, err, store.ErrInvalid)
	_, err = kb.DeleteItem(ctx, store.Scope{TenantID: 1, KnowledgeID: 7}, 1)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Empty(t, queue.tasks)
	require.False(t, db.deleted)
	_, err = kb.DeleteKnowledge(ctx, db.scope)
	require.ErrorIs(t, err, queue.err)
	require.True(t, db.deleted)
	require.Equal(t, []worker.Task{{Type: worker.Cleanup, Scope: db.scope}}, queue.tasks)
}

func TestCleanupIncludesParserAssets(t *testing.T) {
	ctx := context.Background()
	db := &deletionStore{}
	db.scope = store.Scope{TenantID: 2, KnowledgeID: 3}
	item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "original", ParserKey: "video"}})
	require.NoError(t, err)
	queue := &taskQueue{}
	var released map[string]string
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("video"), SaveAsset: func(_ context.Context, name string, _ io.Reader) (string, error) {
				return "s3://derived/" + name, nil
			}}, nil
		}),
		knowledge.WithParser("video", parseFunc(func(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
			uri, err := in.SaveAsset(ctx, "frames/1.jpg", strings.NewReader("frame"))
			return &extractor.Document{Blocks: []extractor.Block{{Text: "meeting", URI: uri}}}, err
		})),
		knowledge.WithArtifactCleaner(func(_ context.Context, _ store.Scope, _ int64, refs map[string]string) error {
			released = refs
			return nil
		}))
	require.NoError(t, kb.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: db.scope, ItemID: item.ID}))
	_, err = kb.DeleteItem(ctx, db.scope, item.ID)
	require.NoError(t, err)
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[0]))
	require.Equal(t, map[string]string{"layout": "s3://derived/layout.json", "asset:frames/1.jpg": "s3://derived/frames/1.jpg"}, released)
}

func TestReplacementCleanupPreservesReusedAssetsAndOldIDsOnFailure(t *testing.T) {
	ctx := context.Background()
	db := &deletionStore{}
	db.scope = store.Scope{TenantID: 2, KnowledgeID: 9}
	item, err := db.CreateItem(ctx, db.scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "original", ParserKey: "text"}})
	require.NoError(t, err)
	_, err = db.ReplaceChunks(ctx, db.scope, item.ID, []store.ChunkSpec{{
		Content: "A knows B", Metadata: store.Metadata{evidence.Key: []graph.Relation{{Subject: "A", Predicate: "knows", Object: "B"}}},
	}}, map[string]string{"layout": "reuse", "asset:lost": "old"})
	require.NoError(t, err)
	g := knowledge.NewGraphKnowledge(knowledge.WithGraphStore(&pruneStore{t: t}), knowledge.WithGraphVectorStore(inmemory.New()), knowledge.WithGraphEmbedder(factEmbedding{}))
	failed := errors.New("cleanup failed")
	released := 0
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithGraphIndex(g), knowledge.WithReplacementCleanup(),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("new"), SaveAsset: func(context.Context, string, io.Reader) (string, error) { return "reuse", nil }}, nil
		}),
		knowledge.WithParser("text", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
			return &extractor.Document{Blocks: []extractor.Block{{Text: "new"}}}, nil
		})),
		knowledge.WithArtifactCleaner(func(_ context.Context, _ store.Scope, _ int64, refs map[string]string) error {
			released++
			require.Equal(t, map[string]string{"asset:lost": "old"}, refs)
			if released == 1 {
				return failed
			}
			return nil
		}))
	task := worker.Task{Type: worker.ItemIngest, Scope: db.scope, ItemID: item.ID}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Zero(t, released)
	_, err = db.SetItemProcessStatus(ctx, db.scope, item.ID, store.ProcessStatusPending)
	require.NoError(t, err)
	require.ErrorIs(t, kb.HandleTask(ctx, task), failed)
	require.Len(t, db.chunks[item.ID], 1)
	require.Equal(t, int64(100), db.chunks[item.ID][0].ID)
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 2, released)
	require.Equal(t, map[string]string{"layout": "reuse"}, item.Artifacts)
}
