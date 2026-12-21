// Package store defines PromptIter run persistence contracts.
package store

import (
	"context"

	"github.com/aqcool/cool-agent-go/evaluation/workflow/promptiter/engine"
)

// Store stores persisted PromptIter runs.
type Store interface {
	// Create persists one new PromptIter run.
	Create(ctx context.Context, appName string, run *engine.RunResult) error
	// Get loads one persisted PromptIter run by app name and run ID.
	Get(ctx context.Context, appName, runID string) (*engine.RunResult, error)
	// Update persists changes to one existing PromptIter run.
	Update(ctx context.Context, appName string, run *engine.RunResult) error
	// Close releases store resources.
	Close() error
}
