package knowledge_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

func TestTaskSubmission(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 7, KnowledgeID: 11}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1"}})
	require.NoError(t, err)
	queue := &taskQueue{}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue))

	db.items[0].ProcessStatus = store.ProcessStatusReady
	id, err := kb.ReindexItem(ctx, scope, item.ID)
	require.NoError(t, err)
	require.Equal(t, "task-id", id)
	require.Equal(t, store.ProcessStatusReady, db.items[0].ProcessStatus)
	require.Equal(t, worker.Task{Scope: scope, ItemID: item.ID, Type: worker.ItemIngest}, queue.tasks[len(queue.tasks)-1])

	id, err = kb.ReprocessItem(ctx, scope, item.ID)
	require.NoError(t, err)
	require.Equal(t, "task-id", id)
	require.Equal(t, store.ProcessStatusPending, db.items[0].ProcessStatus)
	require.Equal(t, worker.ItemIngest, queue.tasks[len(queue.tasks)-1].Type)

	id, err = kb.RestoreItem(ctx, scope, item.ID, "history:2027-01-01T00:00:00Z")
	require.NoError(t, err)
	require.Equal(t, "task-id", id)
	require.Equal(t, worker.Task{Scope: scope, ItemID: item.ID, Type: worker.Restore, Input: "history:2027-01-01T00:00:00Z"}, queue.tasks[len(queue.tasks)-1])

	for _, tc := range []struct {
		name string
		call func() (string, error)
		want worker.TaskType
	}{
		{"maintain", func() (string, error) { return kb.Maintain(ctx, scope) }, worker.Maintain},
		{"audit", func() (string, error) { return kb.Audit(ctx, scope) }, worker.Audit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, err := tc.call()
			require.NoError(t, err)
			require.Equal(t, "task-id", id)
			require.Equal(t, worker.Task{Scope: scope, Type: tc.want}, queue.tasks[len(queue.tasks)-1])
		})
	}

	queue.err = errors.New("queue unavailable")
	db.items[0].ProcessStatus = store.ProcessStatusReady
	_, err = kb.ReprocessItem(ctx, scope, item.ID)
	require.ErrorIs(t, err, queue.err)
	require.Equal(t, store.ProcessStatusPending, db.items[0].ProcessStatus)

	queue.tasks = nil
	db.items[0].ProcessStatus = store.ProcessStatusFailed
	noWorker := knowledge.New(knowledge.WithKnowStore(db))
	_, err = noWorker.ReprocessItem(ctx, scope, item.ID)
	require.ErrorContains(t, err, "worker")
	require.Equal(t, store.ProcessStatusFailed, db.items[0].ProcessStatus)

	_, err = knowledge.New(knowledge.WithWorker(queue)).Maintain(ctx, scope)
	require.ErrorContains(t, err, "store")

	_, err = kb.ReindexItem(ctx, scope, 0)
	require.Error(t, err)
	_, err = kb.RestoreItem(ctx, scope, item.ID, "bad-key")
	require.Error(t, err)
	_, err = kb.ReprocessItem(ctx, store.Scope{}, item.ID)
	require.Error(t, err)
	require.Empty(t, queue.tasks)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = kb.Maintain(canceled, scope)
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, queue.tasks)
}
