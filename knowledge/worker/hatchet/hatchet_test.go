package hatchet

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"testing"

	details "github.com/aqcool/cool-agent-go/knowledge/internal/delivery"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	sdk "github.com/hatchet-dev/hatchet/sdks/go"
)

type testContext struct {
	sdk.Context
	parent context.Context
	data   []byte
	err    error
}

func (c *testContext) GetContext() context.Context    { return c.parent }
func (c *testContext) SetContext(ctx context.Context) { c.parent = ctx }
func (c *testContext) Value(key any) any              { return c.parent.Value(key) }
func (c *testContext) WorkflowRunId() string          { return "run-1" }
func (c *testContext) RetryCount() int                { return 2 }
func (c *testContext) Err() error                     { return c.err }
func (c *testContext) WorkflowInput(dst any) error    { return json.Unmarshal(c.data, dst) }

func TestHatchetRoundTrip(t *testing.T) {
	// Only build the SDK declaration. No worker or remote connection is started.
	t.Setenv(sdk.EmbeddedDatabaseURLEnv, "")
	const config = `{"server_url":"http://localhost:8080","grpc_broadcast_address":"localhost:7070","sub":"00000000-0000-0000-0000-000000000001","exp":4102444800}`
	client, err := sdk.NewClient(sdk.WithToken("test."+base64.RawURLEncoding.EncodeToString([]byte(config))+".test"), sdk.WithNamespace("kb"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close(context.Background())
	ctx := context.Background()
	task := worker.Task{Scope: store.Scope{TenantID: math.MaxInt64, KnowledgeID: 9007199254740993}, ItemID: math.MaxInt64, Type: worker.ItemIngest}
	delivery := &testContext{parent: ctx}
	want := errors.New("retry")
	calls := 0
	definition, err := NewTask(client, func(got context.Context, received worker.Task) error {
		calls++
		if id, n := details.Attempt(got); id != "run-1" || n != 3 {
			t.Fatalf("unexpected delivery id %q attempt %d", id, n)
		}
		if got != delivery || received != task {
			t.Fatalf("unexpected delivery %+v", received)
		}
		return want
	}, sdk.WithRetries(3))
	if err != nil {
		t.Fatal(err)
	}
	w := New(client)
	w.run = func(got context.Context, name string, input any, opts ...sdk.RunOptFunc) (*sdk.WorkflowRunRef, error) {
		if got != ctx || "kb_"+name != definition.GetName() {
			t.Fatalf("unexpected submission %s for %s", name, definition.GetName())
		}
		data, err := json.Marshal(input)
		delivery.data = data
		return &sdk.WorkflowRunRef{RunId: "run-1"}, err
	}
	id, err := w.Enqueue(ctx, task)
	if id != "run-1" || err != nil {
		t.Fatalf("enqueue got %q, %v", id, err)
	}
	_, functions, _, _ := definition.Dump()
	if len(functions) != 1 {
		t.Fatalf("expected one task, got %d", len(functions))
	}
	run := functions[0].Fn
	if _, err := run(delivery); err != want || calls != 1 {
		t.Fatalf("delivery got %v, calls %d", err, calls)
	}
	if delivery.GetContext() != ctx {
		t.Fatal("delivery metadata leaked into the next attempt")
	}
	delivery.err = context.Canceled
	if _, err := run(delivery); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation got %v", err)
	}
	delivery.err = nil
	for _, data := range []string{`{}`, `{"tenant_id":1,"knowledge_id":"2","item_id":"3","type":"item.ingest"}`} {
		delivery.data = []byte(data)
		if _, err := run(delivery); !sdk.IsNonRetryableError(err) {
			t.Fatalf("expected permanent error, got %v", err)
		}
	}
	if calls != 1 {
		t.Fatal("invalid delivery reached handler")
	}

	task = worker.Task{Type: worker.SourceIngest, Scope: task.Scope, SourceKey: "folder", Input: `{"id":9223372036854775807}`}
	definition, err = NewSourceTask(client, func(_ context.Context, received worker.Task) error {
		if received != task {
			t.Fatalf("wrong source: %+v", received)
		}
		return want
	}, sdk.WithRetries(3))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := run(delivery); !sdk.IsNonRetryableError(err) {
		t.Fatalf("wrong route: %v", err)
	}
	spec, functions, _, _ := definition.Dump()
	if spec.Tasks[0].Retries != 0 {
		t.Fatal("source retries enabled")
	}
	if _, err := functions[0].Fn(delivery); err != want {
		t.Fatalf("source delivery: %v", err)
	}
	task = worker.Task{Type: worker.Cleanup, Scope: task.Scope}
	definition, err = NewCleanupTask(client, func(_ context.Context, received worker.Task) error {
		if received != task {
			t.Fatalf("wrong cleanup: %+v", received)
		}
		return want
	}, sdk.WithRetries(3))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	spec, functions, _, _ = definition.Dump()
	if _, err := functions[0].Fn(delivery); err != want || spec.Tasks[0].Retries != 3 {
		t.Fatalf("cleanup delivery: %v, retries %d", err, spec.Tasks[0].Retries)
	}
	for kind, newWorkflow := range map[worker.TaskType]func(*sdk.Client, worker.Handler, ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error){
		worker.Audit: NewAuditTask, worker.Maintain: NewMaintainTask, worker.Restore: NewRestoreTask,
	} {
		task = worker.Task{Type: kind, Scope: task.Scope}
		if kind == worker.Restore {
			task.ItemID = 8
			task.Input = "history:one"
		}
		definition, err = newWorkflow(client, func(_ context.Context, received worker.Task) error {
			if received != task {
				t.Fatalf("got %+v", received)
			}
			return want
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Enqueue(ctx, task); err != nil {
			t.Fatal(err)
		}
		_, functions, _, _ = definition.Dump()
		if _, err = functions[0].Fn(delivery); err != want {
			t.Fatal(err)
		}
	}
}

func TestHatchetSubmissionFailure(t *testing.T) {
	task := worker.Task{Scope: store.Scope{KnowledgeID: 3}, ItemID: 4, Type: worker.ItemIngest}
	want := errors.New("unavailable")
	calls := 0
	w := &Worker{run: func(context.Context, string, any, ...sdk.RunOptFunc) (*sdk.WorkflowRunRef, error) {
		calls++
		return nil, want
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.Enqueue(ctx, task); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := w.Enqueue(context.Background(), worker.Task{}); err == nil || calls != 0 {
		t.Fatal("invalid task submitted")
	}
	if _, err := w.Enqueue(context.Background(), task); !errors.Is(err, want) || calls != 1 {
		t.Fatalf("submission failure got %v, calls %d", err, calls)
	}
	if _, err := New(nil).Enqueue(context.Background(), task); err == nil {
		t.Fatal("accepted nil client")
	}
	if _, err := NewTask(nil, nil); err == nil {
		t.Fatal("accepted nil client and handler")
	}
}
