package asynq_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	adapter "github.com/aqcool/cool-agent-go/knowledge/worker/asynq"
	"github.com/hibiken/asynq"
)

func TestAsynqRoundTrip(t *testing.T) {
	redis := miniredis.RunT(t)
	conn := asynq.RedisClientOpt{Addr: redis.Addr()}
	client := asynq.NewClient(conn)
	defer client.Close()
	inspector := asynq.NewInspector(conn)
	defer inspector.Close()
	opts := []asynq.Option{asynq.Queue("documents"), asynq.MaxRetry(4)}
	var w worker.Worker = adapter.New(client, opts...)
	opts[0] = asynq.Queue("other")
	task := worker.Task{Type: worker.ItemIngest, Scope: store.Scope{TenantID: 2, KnowledgeID: 3}, ItemID: math.MaxInt64}
	ctx := context.Background()
	id, err := w.Enqueue(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	info, err := inspector.GetTaskInfo("documents", id)
	if err != nil {
		t.Fatal(err)
	}
	if info.Type != adapter.TaskName || info.MaxRetry != 4 || info.State != asynq.TaskStatePending {
		t.Fatalf("unexpected queued task %+v", info)
	}

	want := errors.New("retry")
	mux := asynq.NewServeMux()
	mux.Handle(adapter.TaskName, adapter.NewHandler(func(got context.Context, input worker.Task) error {
		if got != ctx || input != task {
			t.Fatalf("unexpected delivery %+v", input)
		}
		return want
	}))
	if err := mux.ProcessTask(ctx, asynq.NewTask(info.Type, info.Payload)); err != want {
		t.Fatalf("handler error lost: %v", err)
	}
	if _, err := w.Enqueue(ctx, worker.Task{}); err == nil {
		t.Fatal("accepted invalid task")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := w.Enqueue(canceled, task); !errors.Is(err, context.Canceled) {
		t.Fatalf("enqueue after cancellation: %v", err)
	}
	if err := mux.ProcessTask(canceled, asynq.NewTask(info.Type, info.Payload)); !errors.Is(err, context.Canceled) {
		t.Fatalf("delivery after cancellation: %v", err)
	}
	sourceTask := worker.Task{Type: worker.SourceIngest, Scope: task.Scope, SourceKey: "folder", Input: `{"id":9223372036854775807}`}
	sourceID, err := w.Enqueue(ctx, sourceTask)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := inspector.GetTaskInfo("documents", sourceID)
	if err != nil || queued.Type != adapter.SourceTaskName || queued.MaxRetry != 0 {
		t.Fatalf("source task %+v, %v", queued, err)
	}
	mux.Handle(adapter.SourceTaskName, adapter.NewHandler(func(_ context.Context, input worker.Task) error {
		if input != sourceTask {
			t.Fatalf("wrong source: %+v", input)
		}
		return want
	}))
	if err := mux.ProcessTask(ctx, asynq.NewTask(queued.Type, queued.Payload)); err != want {
		t.Fatal(err)
	}
	if err := mux.ProcessTask(ctx, asynq.NewTask(adapter.TaskName, queued.Payload)); !errors.Is(err, asynq.SkipRetry) {
		t.Fatal(err)
	}
	cleanup := worker.Task{Type: worker.Cleanup, Scope: task.Scope, ItemID: task.ItemID}
	cleanupID, err := w.Enqueue(ctx, cleanup)
	if err != nil {
		t.Fatal(err)
	}
	queued, err = inspector.GetTaskInfo("documents", cleanupID)
	if err != nil || queued.Type != adapter.CleanupTaskName || queued.MaxRetry != 4 {
		t.Fatalf("cleanup task %+v, %v", queued, err)
	}
	mux.Handle(adapter.CleanupTaskName, adapter.NewHandler(func(_ context.Context, input worker.Task) error {
		if input != cleanup {
			t.Fatalf("wrong cleanup: %+v", input)
		}
		return want
	}))
	if err := mux.ProcessTask(ctx, asynq.NewTask(queued.Type, queued.Payload)); err != want {
		t.Fatal(err)
	}
	for kind, name := range map[worker.TaskType]string{worker.Maintain: adapter.MaintainTaskName, worker.Audit: adapter.AuditTaskName, worker.Restore: adapter.RestoreTaskName} {
		op := worker.Task{Scope: task.Scope, Type: kind}
		if kind == worker.Restore {
			op.Input = "history:key"
			op.ItemID = task.ItemID
		}
		nextID, err := w.Enqueue(ctx, op)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := inspector.GetTaskInfo("documents", nextID)
		if err != nil || msg.Type != name {
			t.Fatalf("task %+v: %v", msg, err)
		}
		handler := adapter.NewHandler(func(_ context.Context, received worker.Task) error {
			if received != op {
				t.Fatalf("got %+v", received)
			}
			return want
		})
		if err = handler(ctx, asynq.NewTask(msg.Type, msg.Payload)); err != want {
			t.Fatal(err)
		}
	}
	duplicate := adapter.New(client, asynq.Queue("documents"), asynq.TaskID(id))
	if _, err := duplicate.Enqueue(ctx, task); !errors.Is(err, asynq.ErrTaskIDConflict) {
		t.Fatalf("lost backend error: %v", err)
	}
}

func TestAsynqRejectsInvalidDeliveries(t *testing.T) {
	handle := adapter.NewHandler(func(context.Context, worker.Task) error {
		t.Fatal("invalid task reached handler")
		return nil
	})
	for _, invalid := range []*asynq.Task{
		nil,
		asynq.NewTask(adapter.TaskName, []byte("{")),
		asynq.NewTask(adapter.TaskName, []byte(`{"knowledge_id":"1","item_id":"2","type":"item.ingest"}`)),
		asynq.NewTask(adapter.TaskName+":other", []byte(`{"tenant_id":"0","knowledge_id":"1","item_id":"2","type":"item.ingest"}`)),
	} {
		if err := handle(context.Background(), invalid); !errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("expected a permanent error, got %v", err)
		}
	}
	if _, err := adapter.New(nil).Enqueue(context.Background(), worker.Task{}); err == nil {
		t.Fatal("accepted nil client")
	}
}
