package repo

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/scan"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input selects a repository snapshot and the files to ingest.
type Input struct {
	// Repository must specify exactly one of Dir and URL. Subdir is a
	// slash-separated path relative to the repository root.
	Repository Repository
	// FileExtensions matches final extensions such as ".go" case-insensitively.
	// An empty list includes all regular files.
	FileExtensions []string
	// SkipDirs excludes directories by base name. Git metadata is always skipped.
	SkipDirs []string
	// SkipSuffixes excludes filenames ending in one of these exact suffixes.
	SkipSuffixes []string
	// Metadata is shallow-copied per material. Nested values remain shared.
	Metadata store.Metadata
}

// Handler delivers selected files individually or as a repository snapshot.
// All callbacks are required and must support concurrent calls.
type Handler struct {
	// Snapshot delivers all selected files as one tar original for cross-file
	// parsers. Set a unique RepoName for remote repositories. The default
	// delivers one original per file. Empty scans yield none.
	Snapshot bool
	// Authorize must approve the local root or Git remote, revision and subdirectory
	// for this scope. Only allow trusted, stable local trees and trusted Git transports.
	Authorize func(ctx context.Context, scope store.Scope, repository Repository) error
	// Save stores each selected original.
	Save source.OriginalSaver
	// Select receives the file information or repository.tar for snapshots.
	Select source.ParserSelector
}

// Read scans recursively in lexical order and uses repository-relative titles.
// Local trees are read as-is. Remote checkouts prefer Commit, then Tag, then
// Branch. Temporary checkouts are removed even on cancellation or delivery failure.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h.Authorize == nil || h.Save == nil || h.Select == nil || yield == nil {
		return errors.New("repository source requires authorization, a saver, a selector and a callback")
	}
	r := in.Repository
	start, err := in.scanRoot()
	if err != nil {
		return err
	}
	extensions, err := scan.Extensions(in.FileExtensions)
	if err != nil {
		return err
	}
	if err := h.Authorize(ctx, scope, r); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := r.Dir
	if r.URL != "" {
		dir, _, err = checkoutRemote(ctx, r)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return checkoutError{err}
		}
		defer func() {
			if releaseErr := os.RemoveAll(dir); releaseErr != nil {
				err = errors.Join(err, releaseErr)
			}
		}()
	}
	root := os.DirFS(dir)
	if start != "." {
		entry, err := scan.Lookup(ctx, root, start)
		if err != nil {
			return err
		}
		if entry == nil {
			return fs.ErrNotExist
		}
		if !entry.IsDir() {
			return errors.New("repository subdirectory is not a directory")
		}
	}
	tree := scan.Tree{
		Root: root, Recursive: true, Extensions: extensions, Skip: in.skip,
		Metadata: in.Metadata, Upload: file.Handler{Save: h.Save, Select: h.Select},
	}
	if h.Snapshot {
		return snapshot(ctx, scope, tree, start, r, yield)
	}
	return tree.Walk(ctx, scope, start, yield)
}

func (in Input) skipDir(name string) bool {
	return strings.EqualFold(name, ".git") || slices.Contains(in.SkipDirs, name)
}

func (in Input) skip(entry fs.DirEntry) bool {
	if entry.IsDir() {
		return in.skipDir(entry.Name())
	}
	return strings.EqualFold(entry.Name(), ".git") || slices.ContainsFunc(in.SkipSuffixes, func(suffix string) bool {
		return strings.HasSuffix(entry.Name(), suffix)
	})
}

func (in Input) scanRoot() (string, error) {
	r := in.Repository
	if (r.Dir == "") == (r.URL == "") || strings.TrimSpace(r.Dir+r.URL) == "" {
		return "", errors.New("repository must set exactly one of URL and Dir")
	}
	if r.URL != "" {
		_, target := resolveCheckoutTarget(r)
		if strings.HasPrefix(r.URL, "-") || strings.HasPrefix(target, "-") {
			return "", errors.New("invalid repository URL or revision")
		}
	}
	if r.Subdir == "" {
		return ".", nil
	}
	start, err := scan.RelativePath(r.Subdir)
	if err != nil || slices.ContainsFunc(strings.Split(start, "/"), in.skipDir) {
		return "", errors.New("invalid or excluded repository subdirectory")
	}
	return start, nil
}

// Git diagnostics can contain credentials and paths.
type checkoutError struct{ cause error }

func (e checkoutError) Error() string        { return "repository checkout failed" }
func (e checkoutError) Is(target error) bool { return errors.Is(e.cause, target) }
