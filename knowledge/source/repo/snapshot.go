package repo

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/scan"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func snapshot(ctx context.Context, scope store.Scope, tree scan.Tree, start string, r Repository, yield func(source.Material) error) (err error) {
	tmp, err := os.CreateTemp("", "knowledge-repo-*.tar")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tmp.Close(), os.Remove(tmp.Name())) }()
	name := r.RepoName
	if name == "" {
		name = filepath.Base(r.Dir)
	}
	if name == "" || name == "." {
		return errors.New("repository snapshot requires a repository name")
	}
	kind, target := resolveCheckoutTarget(r)
	// Keep the checkout address and local paths out of the archive.
	attrs := map[string]string{"repo.name": name, "repo.kind": string(kind), "repo.target": target}
	w := tar.NewWriter(tmp)
	err = tree.Visit(ctx, start, func(path string, entry fs.DirEntry) (err error) {
		f, err := tree.Root.Open(path)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		stat, err := f.Stat()
		if err != nil {
			return err
		}
		if !stat.Mode().IsRegular() {
			return errors.New("invalid snapshot entry")
		}
		if err := w.WriteHeader(&tar.Header{Name: path, Mode: 0600, Size: stat.Size(), PAXRecords: attrs}); err != nil {
			return err
		}
		attrs = nil
		_, err = io.CopyN(w, f, stat.Size())
		return err
	})
	if err != nil || attrs != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return tree.Upload.Read(ctx, scope, file.Input{Title: name, Metadata: tree.Metadata, Reader: tmp,
		Info: source.FileInfo{Filename: "repository.tar", ContentType: "application/x-tar", Size: size}}, yield)
}
