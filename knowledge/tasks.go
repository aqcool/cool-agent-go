package knowledge

import (
	"context"
	"errors"
	"fmt"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

func (k *BuiltinKnowledge) checkTask(ctx context.Context, task worker.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := task.Validate(); err != nil {
		return err
	}
	if isNil(k.worker) {
		return errors.New("knowledge worker not configured")
	}
	if isNil(k.knowStore) {
		return errors.New("knowledge store not configured")
	}
	return nil
}

func (k *BuiltinKnowledge) submitTask(ctx context.Context, task worker.Task) (string, error) {
	if err := k.checkTask(ctx, task); err != nil {
		return "", err
	}
	if _, err := k.sourceKnowledge(ctx, task.Scope); err != nil {
		return "", err
	}
	return k.worker.Enqueue(ctx, task)
}

// ReindexItem submits ItemIngest for one authorized item without changing its status.
// Ready items reuse their stored chunks and refresh configured indexes; other items
// are processed from their originals. The caller owns per-item serialization.
func (k *BuiltinKnowledge) ReindexItem(ctx context.Context, scope store.Scope, itemID int64) (string, error) {
	task := worker.Task{Scope: scope, ItemID: itemID, Type: worker.ItemIngest}
	if err := k.checkTask(ctx, task); err != nil {
		return "", err
	}
	if _, err := k.knowStore.GetItem(ctx, scope, itemID); err != nil {
		return "", err
	}
	return k.worker.Enqueue(ctx, task)
}

// ReprocessItem marks one authorized item pending and submits ItemIngest so its
// original is parsed again, including when it was ready. If submission fails after
// the status change, the item remains pending and can be submitted again with
// ReindexItem or worker.ItemIngest.
func (k *BuiltinKnowledge) ReprocessItem(ctx context.Context, scope store.Scope, itemID int64) (string, error) {
	task := worker.Task{Scope: scope, ItemID: itemID, Type: worker.ItemIngest}
	if err := k.checkTask(ctx, task); err != nil {
		return "", err
	}
	if _, err := k.knowStore.SetItemProcessStatus(ctx, scope, itemID, store.ProcessStatusPending); err != nil {
		return "", err
	}
	id, err := k.worker.Enqueue(ctx, task)
	if err != nil {
		return "", fmt.Errorf("knowledge item marked pending but task submission failed: %w", err)
	}
	return id, nil
}

// RestoreItem submits Restore for one authorized generated item using a retained
// history key from its Artifacts. HandleTask verifies the revision and its sources.
func (k *BuiltinKnowledge) RestoreItem(ctx context.Context, scope store.Scope, itemID int64, revision string) (string, error) {
	return k.submitTask(ctx, worker.Task{Scope: scope, ItemID: itemID, Type: worker.Restore, Input: revision})
}

// Maintain submits Maintain to reconcile derived items for one authorized scope.
func (k *BuiltinKnowledge) Maintain(ctx context.Context, scope store.Scope) (string, error) {
	return k.submitTask(ctx, worker.Task{Scope: scope, Type: worker.Maintain})
}

// Audit submits Audit to inspect one authorized scope without modifying content.
func (k *BuiltinKnowledge) Audit(ctx context.Context, scope store.Scope) (string, error) {
	return k.submitTask(ctx, worker.Task{Scope: scope, Type: worker.Audit})
}
