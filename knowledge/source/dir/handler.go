// Package dir scans authorized directory trees for originals.
package dir

import (
	"context"
	"errors"
	"io/fs"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/scan"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input describes one directory scan.
type Input struct {
	// Root is a caller-owned filesystem rooted at the directory authorized for
	// this scope. It must prevent escapes during the scan. Use os.DirFS only
	// with trusted, stable trees since it can follow symlinks on open.
	Root fs.FS
	// Recursive includes subdirectories. The default scans only the top level.
	Recursive bool
	// FileExtensions matches final extensions such as ".pdf" without regard to
	// case. An empty list includes all regular files.
	FileExtensions []string
	// Metadata is shallow-copied for each material. Nested values remain shared.
	Metadata store.Metadata
}

// Handler ingests regular files one at a time. Save and Select are required
// and must support concurrent scans.
type Handler struct {
	// ResolveRoot optionally supplies a borrowed, authorized filesystem when Input.Root is nil.
	// It must support concurrent calls and return a non-nil root on success.
	ResolveRoot func(context.Context, store.Scope) (fs.FS, error)
	// Save stores each selected original before delivery.
	Save source.OriginalSaver
	// Select receives the base name, size and application/octet-stream.
	Select source.ParserSelector
}

// Read walks Root in lexical order, skipping symbolic links and special files.
// It uses slash-separated relative paths as titles and closes each file before
// advancing. A root and yield are required. An empty scan succeeds.
// Cancellation or the first error stops the scan without rolling back earlier deliveries.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h.Save == nil || h.Select == nil || yield == nil {
		return errors.New("directory source requires a saver, a selector and a callback")
	}
	if in.Root == nil && h.ResolveRoot != nil {
		root, err := h.ResolveRoot(ctx, scope)
		if err != nil {
			return err
		}
		in.Root = root
	}
	if err := scan.CheckRoot(in.Root); err != nil {
		return err
	}
	extensions, err := scan.Extensions(in.FileExtensions)
	if err != nil {
		return err
	}
	tree := scan.Tree{
		Root: in.Root, Recursive: in.Recursive, Extensions: extensions, Metadata: in.Metadata,
		Upload: file.Handler{Save: h.Save, Select: h.Select},
	}
	return tree.Walk(ctx, scope, ".", yield)
}
