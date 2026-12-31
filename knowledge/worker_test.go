package knowledge_test

import (
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

type borrowedWorker struct{ closed bool }

func (*borrowedWorker) Enqueue(context.Context, worker.Task) (string, error) { return "id", nil }
func (w *borrowedWorker) Close() error                                       { w.closed = true; return nil }

func TestWithWorker(t *testing.T) {
	first, second := &borrowedWorker{}, &borrowedWorker{}
	opt := knowledge.WithWorker(first)
	a := knowledge.New(opt)
	b := knowledge.New(opt, knowledge.WithWorker(second))
	if a.Worker() != first || b.Worker() != second {
		t.Fatal("worker registration leaked between instances")
	}
	if knowledge.New().Worker() != nil || knowledge.New(opt, knowledge.WithWorker((*borrowedWorker)(nil))).Worker() != nil {
		t.Fatal("unexpected worker")
	}
	if err := a.Close(); err != nil || first.closed {
		t.Fatal("closing knowledge must leave the worker with its owner", err)
	}
}
