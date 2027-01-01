// Package hatchet connects knowledge tasks to a caller-owned Hatchet client and worker.
package hatchet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/aqcool/cool-agent-go/knowledge/internal/delivery"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/aqcool/cool-agent-go/knowledge/worker/internal/payload"
	sdk "github.com/hatchet-dev/hatchet/sdks/go"
)

func name(kind worker.TaskType) string {
	switch kind {
	case worker.Restore:
		return "knowledge-restore"
	case worker.Audit:
		return "knowledge-audit"
	case worker.Maintain:
		return "knowledge-maintain"
	case worker.Cleanup:
		return "knowledge-cleanup"
	case worker.SourceIngest:
		return "knowledge-source-ingest"
	}
	return "knowledge-item-ingest"
}

// Worker submits knowledge tasks through Hatchet. Use New to supply a client.
type Worker struct {
	run func(context.Context, string, any, ...sdk.RunOptFunc) (*sdk.WorkflowRunRef, error)
}

// New borrows client. A nil client causes Enqueue to fail.
func New(client *sdk.Client) *Worker {
	if client == nil {
		return &Worker{}
	}
	return &Worker{run: client.RunNoWait}
}

// Enqueue starts a standalone task and returns its Hatchet run ID without waiting
// for completion. An in-flight trigger may succeed even if ctx is canceled.
func (w *Worker) Enqueue(ctx context.Context, task worker.Task) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if w == nil || w.run == nil {
		return "", errors.New("missing hatchet client")
	}
	msg, err := payload.Encode(task)
	if err != nil {
		return "", err
	}
	ref, err := w.run(ctx, name(task.Type), msg)
	if err != nil {
		return "", fmt.Errorf("trigger knowledge task: %w", err)
	}
	if ref == nil || ref.RunId == "" {
		return "", errors.New("missing hatchet run ID")
	}
	return ref.RunId, nil
}

// NewTask creates an item task for sdk.WithWorkflows. The host owns the
// client and starts the worker. Supply task options such as sdk.WithRetries.
// A nil client or handler is rejected before registration. Invalid SDK options
// can panic as in sdk.Client.NewStandaloneTask.
func NewTask(client *sdk.Client, handle worker.Handler, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	return newTask(client, handle, worker.ItemIngest, opts...)
}

// NewSourceTask creates the source task for sdk.WithWorkflows under the same
// rules as NewTask, forcing zero retries to avoid replaying partial batches.
func NewSourceTask(client *sdk.Client, handle worker.Handler, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	return newTask(client, handle, worker.SourceIngest, append(slices.Clip(opts), sdk.WithRetries(0))...)
}

// NewCleanupTask creates the cleanup task with the same registration and retry rules as NewTask.
func NewCleanupTask(client *sdk.Client, handle worker.Handler, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	return newTask(client, handle, worker.Cleanup, opts...)
}

func newTask(client *sdk.Client, handle worker.Handler, kind worker.TaskType, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	if client == nil || handle == nil {
		return nil, errors.New("hatchet task requires a client and handler")
	}
	// Decode here so malformed ID types become permanent errors before SDK reflection converts them.
	run := func(ctx sdk.Context, input any) (struct{}, error) {
		if err := ctx.Err(); err != nil {
			return struct{}{}, err
		}
		data, err := json.Marshal(input)
		if err != nil {
			return struct{}{}, sdk.NewNonRetryableError(err)
		}
		task, err := payload.Decode(data)
		if err != nil {
			return struct{}{}, sdk.NewNonRetryableError(err)
		}
		if task.Type != kind {
			return struct{}{}, sdk.NewNonRetryableError(errors.New("knowledge task type mismatch"))
		}
		// Preserve the SDK context and keep retry metadata local to this call.
		parent := ctx.GetContext()
		ctx.SetContext(delivery.WithRetry(parent, ctx.WorkflowRunId(), ctx.RetryCount()))
		defer ctx.SetContext(parent)
		return struct{}{}, handle(ctx, task)
	}
	return client.NewStandaloneTask(name(kind), run, opts...), nil
}

// NewMaintainTask creates a maintenance workflow under the same rules as NewTask.
func NewMaintainTask(client *sdk.Client, handle worker.Handler, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	return newTask(client, handle, worker.Maintain, opts...)
}

// NewAuditTask creates an audit workflow under the same rules as NewTask.
func NewAuditTask(client *sdk.Client, handle worker.Handler, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	return newTask(client, handle, worker.Audit, opts...)
}

// NewRestoreTask creates a restore workflow under the same rules as NewTask.
func NewRestoreTask(client *sdk.Client, handle worker.Handler, opts ...sdk.StandaloneTaskOption) (*sdk.StandaloneTask, error) {
	return newTask(client, handle, worker.Restore, opts...)
}
