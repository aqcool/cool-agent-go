package source

import (
	"context"
	"io"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// FileInfo describes an original before parsing. It contains no access credentials.
type FileInfo struct {
	// Filename is the original base name, never a path or storage key.
	Filename string
	// ContentType is the lowercase media type without parameters in callbacks.
	// Handlers use application/octet-stream for files with an unknown type.
	ContentType string
	// Size is the byte count, or zero if unknown. Negative sizes are invalid.
	Size int64
}

// OriginalSaver stores one original in scope and returns a durable, credential-free
// URI and an optional content hash. It must consume r synchronously without seeking
// or closing it, enforce byte limits, reject empty or mismatched sizes and clean up
// partial writes on error or cancellation. It must support concurrent calls.
type OriginalSaver func(ctx context.Context, scope store.Scope, info FileInfo, r io.Reader) (uri, contentHash string, err error)

// ParserSelector returns the exact registered parser key for an original in scope.
// It must support concurrent calls and reject unsupported or conflicting formats.
// An error or blank key stops the handler before it saves the original.
type ParserSelector func(ctx context.Context, scope store.Scope, info FileInfo) (string, error)
