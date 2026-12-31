// Package scan streams authorized filesystem entries through the file handler.
package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Tree holds the filters and upload callbacks for one scan.
type Tree struct {
	Root       fs.FS
	Recursive  bool
	Extensions map[string]bool
	Skip       func(fs.DirEntry) bool
	Metadata   store.Metadata
	Upload     file.Handler
}

// CheckRoot rejects missing filesystems before a scan starts.
func CheckRoot(root fs.FS) error {
	v := reflect.ValueOf(root)
	if !v.IsValid() || (v.Kind() == reflect.Pointer && v.IsNil()) {
		return errors.New("missing directory root")
	}
	return nil
}

// Walk scans an authorized directory, preserving root-relative titles.
// Call Lookup before passing a start other than "." to avoid following links.
func (in Tree) Walk(ctx context.Context, scope store.Scope, start string, yield func(source.Material) error) error {
	return in.Visit(ctx, start, func(name string, entry fs.DirEntry) error {
		return in.ReadFile(ctx, scope, name, entry, yield)
	})
}

// Visit applies the same path and file filters to individual and snapshot ingestion.
func (in Tree) Visit(ctx context.Context, start string, visit func(string, fs.DirEntry) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := fs.WalkDir(in.Root, start, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("scan %q: %w", name, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name != start && in.Skip != nil && in.Skip(entry) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if name != start && !in.Recursive {
				return fs.SkipDir
			}
			return nil
		}
		if name == start {
			return errors.New("scan root is not a directory")
		}
		if !entry.Type().IsRegular() || (len(in.Extensions) > 0 && !in.Extensions[strings.ToLower(path.Ext(name))]) {
			return nil
		}
		if err := visit(name, entry); err != nil {
			return fmt.Errorf("ingest %q: %w", name, err)
		}
		return ctx.Err()
	})
	if err != nil {
		return err
	}
	return ctx.Err()
}

// ReadFile opens a regular file and closes it after synchronous delivery.
func (in Tree) ReadFile(ctx context.Context, scope store.Scope, name string, entry fs.DirEntry,
	yield func(source.Material) error) (err error) {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := in.Root.Open(name)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	return in.Upload.Read(ctx, scope, file.Input{
		Title: name, Metadata: maps.Clone(in.Metadata),
		Info:   source.FileInfo{Filename: entry.Name(), Size: info.Size()},
		Reader: f,
	}, yield)
}

// Extensions validates and normalizes a list of final extensions.
func Extensions(list []string) (map[string]bool, error) {
	extensions := make(map[string]bool, len(list))
	for _, ext := range list {
		if len(ext) < 2 || ext[0] != '.' || strings.ContainsAny(ext[1:], "./\\") {
			return nil, errors.New("expected a single file extension with a leading dot")
		}
		extensions[strings.ToLower(ext)] = true
	}
	return extensions, nil
}

// RelativePath accepts a leading "./" and a trailing slash, but never resolves
// parent references or absolute paths against the authorized root.
func RelativePath(name string) (string, error) {
	name = strings.TrimPrefix(strings.TrimSuffix(name, "/"), "./")
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") || (len(name) >= 2 && name[1] == ':') {
		return "", fs.ErrInvalid
	}
	return name, nil
}

// Lookup checks each component of a RelativePath without following symlinks. A missing
// entry returns nil, nil so Auto can distinguish literal text from I/O errors.
func Lookup(ctx context.Context, root fs.FS, name string) (fs.DirEntry, error) {
	if name == "." {
		info, err := fs.Stat(root, name)
		if err != nil {
			return nil, err
		}
		return fs.FileInfoToDirEntry(info), nil
	}
	parent := "."
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part, rest, more := strings.Cut(name, "/")
		entries, err := fs.ReadDir(root, parent)
		if err != nil {
			return nil, err
		}
		var match fs.DirEntry
		for _, entry := range entries {
			if entry.Name() == part {
				match = entry
				break
			}
		}
		if match == nil {
			return nil, nil
		}
		if match.Type()&fs.ModeSymlink != 0 {
			return nil, fs.ErrPermission
		}
		if !more {
			return match, nil
		}
		if !match.IsDir() {
			return nil, fs.ErrInvalid
		}
		parent, name = path.Join(parent, part), rest
	}
}
