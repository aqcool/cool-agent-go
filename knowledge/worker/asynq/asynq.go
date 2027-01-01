// Package asynq connects knowledge tasks to a caller-owned Asynq client and server.
package asynq

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/aqcool/cool-agent-go/knowledge/internal/delivery"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/aqcool/cool-agent-go/knowledge/worker/internal/payload"
	"github.com/hibiken/asynq"
)

// TaskName is the Asynq item task type to bind to NewHandler on a ServeMux.
const TaskName = "knowledge:item:ingest"

// SourceTaskName is the Asynq source task type to bind to the same NewHandler.
const SourceTaskName = "knowledge:source:ingest"

// CleanupTaskName is the Asynq deletion task type to bind to NewHandler.
const CleanupTaskName = "knowledge:cleanup"

// MaintainTaskName binds maintain deliveries to NewHandler.
const MaintainTaskName = "knowledge:maintain"

// AuditTaskName binds audit deliveries to NewHandler.
const AuditTaskName = "knowledge:audit"

// RestoreTaskName binds restore deliveries to NewHandler.
const RestoreTaskName = "knowledge:restore"

func name(kind worker.TaskType) string {
	switch kind {
	case worker.Restore:
		return RestoreTaskName
	case worker.Audit:
		return AuditTaskName
	case worker.Maintain:
		return MaintainTaskName
	case worker.Cleanup:
		return CleanupTaskName
	case worker.SourceIngest:
		return SourceTaskName
	}
	return TaskName
}

// Worker submits knowledge tasks through Asynq. Use New to supply a client.
type Worker struct {
	client *asynq.Client
	opts   []asynq.Option
}

// New borrows client and copies the enqueue options, including queue and retry settings.
// Source tasks override retries to zero. A nil client causes Enqueue to fail.
func New(client *asynq.Client, opts ...asynq.Option) *Worker {
	return &Worker{client: client, opts: slices.Clone(opts)}
}

// Enqueue submits one task and returns its Asynq task ID on acceptance.
func (w *Worker) Enqueue(ctx context.Context, task worker.Task) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if w == nil || w.client == nil {
		return "", errors.New("missing asynq client")
	}
	data, err := payload.Encode(task)
	if err != nil {
		return "", err
	}
	opts := w.opts
	if task.Type == worker.SourceIngest {
		// Replaying a partially completed source would create duplicate items.
		opts = append(slices.Clip(opts), asynq.MaxRetry(0))
	}
	info, err := w.client.EnqueueContext(ctx, asynq.NewTask(name(task.Type), data), opts...)
	if err != nil {
		return "", fmt.Errorf("enqueue knowledge task: %w", err)
	}
	return info.ID, nil
}

// NewHandler adapts handle for registration under the configured task names. Invalid deliveries
// and a nil handler skip retries. Handler errors pass through unchanged.
func NewHandler(handle worker.Handler) asynq.HandlerFunc {
	return func(ctx context.Context, taskMsg *asynq.Task) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if handle == nil || taskMsg == nil {
			return fmt.Errorf("invalid knowledge task or handler: %w", asynq.SkipRetry)
		}
		task, err := payload.Decode(taskMsg.Payload())
		if err != nil {
			return fmt.Errorf("%w: %w", err, asynq.SkipRetry)
		}
		if taskMsg.Type() != name(task.Type) {
			return fmt.Errorf("knowledge task type mismatch: %w", asynq.SkipRetry)
		}
		if id, ok := asynq.GetTaskID(ctx); ok {
			retries, _ := asynq.GetRetryCount(ctx)
			ctx = delivery.WithRetry(ctx, id, retries)
		}
		return handle(ctx, task)
	}
}
