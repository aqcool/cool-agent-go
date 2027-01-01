package knowledge

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/graphstore"
	"github.com/aqcool/cool-agent-go/knowledge/internal/evidence"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

// WithArtifactCleaner releases an item's derived assets during cleanup. The
// host must authorize each reference, retain shared assets and tolerate retries.
// Original URIs are excluded. Without a cleaner, items with derived assets
// remain in the store and HandleTask returns an error.
func WithArtifactCleaner(release func(context.Context, store.Scope, int64, map[string]string) error) Option {
	return func(k *BuiltinKnowledge) { k.cleanArtifacts = release }
}

// WithReplacementCleanup releases old vectors, graph evidence and superseded
// assets when ItemIngest explicitly reparses a non-ready item. It is off by
// default. Ready-item retries only refresh the existing index. Use the same
// backends as for deletion and serialize writes to the item. Cleanup runs
// after parsing, before ReplaceChunks discards the old IDs. A failure leaves
// those IDs available for retry. External operations must be idempotent.
func WithReplacementCleanup() Option {
	return func(k *BuiltinKnowledge) { k.cleanReplaced = true }
}

// DeleteItem soft-deletes an authorized item and enqueues cleanup, returning
// the task ID. If submission fails after deletion, resubmit worker.Cleanup
// with the same scope and item ID. The original remains caller-owned.
func (k *BuiltinKnowledge) DeleteItem(ctx context.Context, scope store.Scope, itemID int64) (string, error) {
	if itemID <= 0 {
		return "", store.ErrInvalid
	}
	return k.delete(ctx, scope, itemID)
}

// DeleteKnowledge hides an authorized knowledge base and enqueues cleanup of
// all its items. As with DeleteItem, retry submission with worker.Cleanup,
// leaving ItemID zero.
func (k *BuiltinKnowledge) DeleteKnowledge(ctx context.Context, scope store.Scope) (string, error) {
	return k.delete(ctx, scope, 0)
}

func (k *BuiltinKnowledge) delete(ctx context.Context, scope store.Scope, itemID int64) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if scope.KnowledgeID <= 0 {
		return "", store.ErrInvalid
	}
	if isNil(k.worker) {
		return "", errors.New("knowledge worker not configured")
	}
	if cleaner, ok := k.knowStore.(store.Cleaner); !ok || isNil(cleaner) {
		return "", fmt.Errorf("knowledge cleanup: %w", store.ErrUnsupported)
	}
	var err error
	if itemID == 0 {
		err = k.knowStore.DeleteKnowledge(ctx, scope)
	} else {
		err = k.knowStore.DeleteItem(ctx, scope, itemID)
	}
	if err != nil {
		return "", err
	}
	id, err := k.worker.Enqueue(ctx, worker.Task{Type: worker.Cleanup, Scope: scope, ItemID: itemID})
	if err != nil {
		return "", fmt.Errorf("knowledge deleted but cleanup submission failed: %w", err)
	}
	return id, nil
}

func (k *BuiltinKnowledge) cleanup(ctx context.Context, task worker.Task) error {
	s, ok := k.knowStore.(store.Cleaner)
	if !ok || isNil(s) {
		return fmt.Errorf("knowledge cleanup: %w", store.ErrUnsupported)
	}
	return s.PurgeDeleted(ctx, task.Scope, task.ItemID, func(ctx context.Context, item store.Item, chunks []store.Chunk) error {
		if item.Scope != task.Scope || item.ID <= 0 || (task.ItemID != 0 && item.ID != task.ItemID) {
			return store.ErrNotFound
		}
		return k.releaseItem(ctx, item, chunks, nil)
	})
}

func (k *BuiltinKnowledge) releaseReplaced(ctx context.Context, item *store.Item, next map[string]string) error {
	var chunks []store.Chunk
	var page store.Page
	for {
		result, err := k.knowStore.ListChunks(ctx, item.Scope, item.ID, page)
		if err != nil {
			return err
		}
		chunks = append(chunks, result.Rows...)
		if result.NextCursor == "" {
			break
		}
		page.Cursor = result.NextCursor
	}
	if len(chunks) == 0 && len(item.Artifacts) == 0 {
		return nil
	}
	return k.releaseItem(ctx, *item, chunks, next)
}

func (k *BuiltinKnowledge) releaseItem(ctx context.Context, item store.Item, chunks []store.Chunk, next map[string]string) error {
	for _, c := range chunks {
		if c.Scope != item.Scope || c.ItemID != item.ID || c.ID <= 0 {
			return store.ErrNotFound
		}
	}
	if !isNil(k.vectorStore) {
		filter := map[string]any{
			"tenant_id":    strconv.FormatInt(item.TenantID, 10),
			"knowledge_id": strconv.FormatInt(item.KnowledgeID, 10),
			"item_id":      strconv.FormatInt(item.ID, 10),
		}
		if err := k.vectorStore.DeleteByFilter(ctx, vectorstore.WithDeleteFilter(filter)); err != nil {
			return fmt.Errorf("delete chunk vectors: %w", err)
		}
	}
	if err := k.removeEvidence(ctx, chunks); err != nil {
		return fmt.Errorf("delete graph evidence: %w", err)
	}
	retained := make(map[string]bool, len(next))
	for _, uri := range next {
		retained[uri] = true
	}
	refs := make(map[string]string)
	for name, uri := range item.Artifacts {
		if managed(item.Metadata) && strings.HasPrefix(name, "history:") {
			continue
		}
		if uri != "" && uri != item.URI && !retained[uri] {
			refs[name] = uri
		}
	}
	if len(refs) == 0 {
		return nil
	}
	if k.cleanArtifacts == nil {
		return errors.New("knowledge artifact cleaner not configured")
	}
	return k.cleanArtifacts(ctx, item.Scope, item.ID, refs)
}

func (k *BuiltinKnowledge) removeEvidence(ctx context.Context, chunks []store.Chunk) error {
	sources, relations, entities, err := evidence.IDs(chunks)
	if err != nil || len(sources)+len(relations)+len(entities) == 0 {
		return err
	}
	if k.graphIndex == nil || isNil(k.graphIndex.vectorStore) {
		return errors.New("graph index not configured")
	}
	pruner, ok := k.graphIndex.store.(graphstore.EvidencePruner)
	if !ok {
		return store.ErrUnsupported
	}
	ids, err := pruner.PruneEvidence(ctx, sources, relations, entities)
	if err != nil || len(ids) == 0 {
		return err
	}
	return k.graphIndex.vectorStore.DeleteByFilter(ctx, vectorstore.WithDeleteDocumentIDs(ids))
}
