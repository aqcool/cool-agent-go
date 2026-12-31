// Package worker defines asynchronous knowledge task submission.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Worker accepts concurrent submissions. The caller owns the backend connection.
type Worker interface {
	// Enqueue returns the backend task ID on acceptance, before processing completes.
	// Canceling ctx does not recall an accepted task.
	Enqueue(ctx context.Context, task Task) (string, error)
}

// TaskType identifies the operation to run on a knowledge base.
type TaskType string

// ItemIngest requests ingestion of one stored item.
const ItemIngest TaskType = "item.ingest"

// SourceIngest requests one ordered pass over a source, including all its materials.
const SourceIngest TaskType = "source.ingest"

// Cleanup reclaims one deleted item, or all items of a deleted knowledge base when ItemID is zero.
const Cleanup TaskType = "cleanup"

// Task identifies an operation in an authorized scope.
// Tenant IDs follow the host's store.Scope convention.
type Task struct {
	// Scope identifies the authorized tenant and knowledge base.
	Scope store.Scope
	// ItemID identifies the stored item within Scope.
	ItemID int64
	// Type selects the operation. The zero value is invalid.
	Type TaskType
	// SourceKey selects a registered handler for SourceIngest only.
	SourceKey string
	// Input holds the JSON-encoded source arguments as an opaque string.
	// Do not include credentials or process-local resources.
	Input string
}

// Validate checks the task envelope, leaving authorization and typed decoding to Knowledge.
func (t Task) Validate() error {
	if t.Scope.KnowledgeID <= 0 {
		return errors.New("invalid knowledge task scope")
	}
	switch t.Type {
	case ItemIngest:
		if t.ItemID <= 0 || t.SourceKey != "" || t.Input != "" {
			return errors.New("invalid knowledge item task")
		}
	case Cleanup:
		if t.ItemID < 0 || t.SourceKey != "" || t.Input != "" {
			return errors.New("invalid knowledge cleanup task")
		}
	case SourceIngest:
		if t.ItemID != 0 || strings.TrimSpace(t.SourceKey) == "" || !json.Valid([]byte(t.Input)) || strings.TrimSpace(t.Input) == "null" {
			return errors.New("invalid knowledge source task")
		}
	default:
		return errors.New("unsupported knowledge task type")
	}
	return nil
}

// Handler processes one delivery. It must check ownership in the supplied
// scope, honor cancellation and tolerate concurrent or repeated deliveries.
// The adapter passes errors back to the backend for its retry policy.
type Handler func(context.Context, Task) error
