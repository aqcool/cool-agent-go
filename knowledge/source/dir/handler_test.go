package dir_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/dir"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

type trackedRoot struct {
	fstest.MapFS
	events   []string
	closeErr error
}

func (r *trackedRoot) Open(name string) (fs.File, error) {
	r.events = append(r.events, "open "+name)
	f, err := r.MapFS.Open(name)
	if err != nil {
		return nil, err
	}
	return &trackedFile{File: f, root: r}, nil
}

type trackedFile struct {
	fs.File
	root *trackedRoot
}

func (f *trackedFile) Close() error {
	f.root.events = append(f.root.events, "close")
	return errors.Join(f.File.Close(), f.root.closeErr)
}

func TestDirectoryStopsAndClosesFiles(t *testing.T) {
	for _, stage := range []string{"select", "save", "yield", "cancel", "close"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			root := &trackedRoot{MapFS: fstest.MapFS{
				"a": {Data: []byte("first")},
				"b": {Data: []byte("second")},
				"c": {Data: []byte("third")},
				"0": {Mode: fs.ModeNamedPipe},
			}}
			stop := errors.New("stop")
			h := dir.Handler{
				Select: func(_ context.Context, _ store.Scope, info source.FileInfo) (string, error) {
					root.events = append(root.events, "select")
					if info.Filename == "b" && stage == "select" {
						return "", stop
					}
					return "plain", nil
				},
				Save: func(_ context.Context, _ store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
					root.events = append(root.events, "save")
					if info.Filename == "b" && stage == "save" {
						return "", "", stop
					}
					_, err := io.Copy(io.Discard, r)
					return "db://" + info.Filename, "", err
				},
			}
			err := h.Read(ctx, store.Scope{KnowledgeID: 1}, dir.Input{Root: root}, func(m source.Material) error {
				root.events = append(root.events, "yield")
				if m.Item.Title == "b" {
					switch stage {
					case "yield":
						return fs.SkipAll
					case "cancel":
						cancel()
					case "close":
						root.closeErr = stop
					}
				}
				return nil
			})
			want := []string{"open a", "select", "save", "yield", "close", "open b", "select"}
			if stage != "select" {
				want = append(want, "save")
			}
			if stage != "select" && stage != "save" {
				want = append(want, "yield")
			}
			switch stage {
			case "cancel":
				require.ErrorIs(t, err, context.Canceled)
			case "yield":
				require.ErrorIs(t, err, fs.SkipAll)
			default:
				require.ErrorIs(t, err, stop)
				require.ErrorContains(t, err, `"b"`)
			}
			require.Equal(t, append(want, "close"), root.events)
		})
	}
}

func TestDirectoryEmptyAndInvalidScans(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{KnowledgeID: 2}
	h := dir.Handler{
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
			t.Fatal("unexpected selection")
			return "", nil
		},
		Save: func(context.Context, store.Scope, source.FileInfo, io.Reader) (string, string, error) {
			t.Fatal("unexpected save")
			return "", "", nil
		},
	}
	yield := func(source.Material) error { t.Fatal("unexpected material"); return nil }
	in := dir.Input{Root: fstest.MapFS{}}
	require.NoError(t, h.Read(ctx, scope, in, yield))
	require.Error(t, h.Read(ctx, scope, in, nil))
	require.Error(t, dir.Handler{Save: h.Save}.Read(ctx, scope, in, yield))
	require.Error(t, dir.Handler{Select: h.Select}.Read(ctx, scope, in, yield))
	require.Error(t, h.Read(ctx, scope, dir.Input{}, yield))
	require.Error(t, h.Read(ctx, scope, dir.Input{Root: (*trackedRoot)(nil)}, yield))
	for _, ext := range []string{"", "txt", ".", ".a/b", ".tar.gz"} {
		require.Error(t, h.Read(ctx, scope, dir.Input{Root: in.Root, FileExtensions: []string{ext}}, yield))
	}
	in.Root = os.DirFS(filepath.Join(t.TempDir(), "missing"))
	require.ErrorIs(t, h.Read(ctx, scope, in, yield), fs.ErrNotExist)
	cancel()
	require.ErrorIs(t, h.Read(ctx, scope, in, yield), context.Canceled)
}

func TestDirectorySkipsSymlinks(t *testing.T) {
	outside, root := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "private.txt")
	require.NoError(t, os.WriteFile(target, []byte("private"), 0600))
	if err := os.Symlink(outside, filepath.Join(root, "sub")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.NoError(t, os.Symlink(target, filepath.Join(root, "file.txt")))
	h := dir.Handler{
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
			return "", errors.New("unexpected selection")
		},
		Save: func(context.Context, store.Scope, source.FileInfo, io.Reader) (string, string, error) {
			return "", "", errors.New("unexpected save")
		},
	}
	err := h.Read(context.Background(), store.Scope{KnowledgeID: 1}, dir.Input{Root: os.DirFS(root), Recursive: true},
		func(source.Material) error { return errors.New("unexpected material") })
	require.NoError(t, err)
}
