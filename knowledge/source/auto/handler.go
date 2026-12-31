// Package auto routes mixed text, path and URL inputs to source handlers.
package auto

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/scan"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	urlsource "github.com/aqcool/cool-agent-go/knowledge/source/url"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input describes a batch of URLs, authorized paths and literal text.
type Input struct {
	// Values are processed in order. An empty batch yields nothing.
	Values []string
	// Root enables path detection within a caller-authorized, stable filesystem.
	// Paths use slash separators. A nil Root disables filesystem access unless ResolveRoot is set.
	Root fs.FS
	// Recursive includes subdirectories of matched directories.
	Recursive bool
	// Metadata is shallow-copied per material. Nested values remain shared.
	Metadata store.Metadata
}

// Handler routes each value to the URL, directory, file or plain text handler.
// Callbacks must support concurrent calls.
type Handler struct {
	// ResolveRoot optionally supplies a borrowed, authorized filesystem when Input.Root is nil.
	// It must support concurrent calls and return a non-nil root on success.
	ResolveRoot func(context.Context, store.Scope) (fs.FS, error)
	// Fetch is required for URLs and follows the url.Handler.Fetch contract.
	Fetch func(ctx context.Context, scope store.Scope, target string) (source.FileInfo, io.ReadCloser, error)
	// Save stores each original after parser selection.
	Save source.OriginalSaver
	// Select chooses a parser for each original.
	Select source.ParserSelector
}

// Read requires Save, Select and yield. It resolves URLs first, then looks up
// paths in Root. Unmatched values are saved verbatim as plain text titled
// "Text N" using their one-based input position. Errors and cancellation stop
// the batch without retrying a failed source as text.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h.Save == nil || h.Select == nil || yield == nil {
		return errors.New("auto source requires a saver, a selector and a callback")
	}
	if in.Root == nil && h.ResolveRoot != nil {
		root, err := h.ResolveRoot(ctx, scope)
		if err != nil {
			return err
		}
		in.Root = root
	}
	if in.Root != nil || h.ResolveRoot != nil {
		if err := scan.CheckRoot(in.Root); err != nil {
			return err
		}
	}
	tree := scan.Tree{
		Root: in.Root, Recursive: in.Recursive, Metadata: in.Metadata,
		Upload: file.Handler{Save: h.Save, Select: h.Select},
	}
	for i, value := range in.Values {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := h.readValue(ctx, scope, tree, i+1, value, yield); err != nil {
			return fmt.Errorf("auto input %d: %w", i+1, err)
		}
	}
	return ctx.Err()
}

func (h Handler) readValue(ctx context.Context, scope store.Scope, tree scan.Tree, index int,
	value string, yield func(source.Material) error) error {
	scheme, rest, hasScheme := strings.Cut(strings.TrimSpace(value), ":")
	if hasScheme && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https") ||
		(strings.HasPrefix(rest, "//") && !strings.ContainsAny(scheme, " \t\r\n/"))) {
		web := urlsource.Handler{Fetch: h.Fetch, Save: h.Save, Select: h.Select}
		return web.Read(ctx, scope, urlsource.Input{URL: value, Metadata: maps.Clone(tree.Metadata)}, yield)
	}
	if tree.Root != nil && !strings.ContainsAny(value, "\r\n") && !strings.Contains(value, "://") {
		name, err := scan.RelativePath(value)
		if err != nil {
			return err
		}
		entry, err := scan.Lookup(ctx, tree.Root, name)
		if err != nil {
			return err
		}
		if entry != nil {
			switch {
			case entry.IsDir():
				return tree.Walk(ctx, scope, name, yield)
			case entry.Type().IsRegular():
				return tree.ReadFile(ctx, scope, name, entry, yield)
			default:
				return errors.New("unsupported file type")
			}
		}
	}
	plain := text.Handler{Save: h.Save, Select: h.Select}
	return plain.Read(ctx, scope, text.Input{
		Title: fmt.Sprintf("Text %d", index), Content: value, Metadata: maps.Clone(tree.Metadata),
	}, yield)
}
