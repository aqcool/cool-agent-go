package source

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Material describes one original resource before parsing or chunking.
type Material struct {
	// Item references a durable original accessible in the requested scope.
	Item store.NewItem
	// Parser identifies the parser selected for this item in the knowledge instance.
	Parser string
}

// Handler reads a source-specific input and selects a parser for each material.
// Implementations must support concurrent calls with independent inputs.
type Handler[T any] interface {
	// Read must respect ctx and scope, call yield serially, and stop on its first error.
	// It must not call yield after returning or mutate material after delivery.
	// It closes resources it opens, leaving caller-provided streams open.
	Read(ctx context.Context, scope store.Scope, input T, yield func(Material) error) error
}
