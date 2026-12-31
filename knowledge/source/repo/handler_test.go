package repo

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestRepoHandlerRemote(t *testing.T) {
	remote, tags := createRemoteRepo(t, []repoCommit{
		{branch: "main", tag: "v1", files: map[string]string{"notes.txt": "one"}},
		{branch: "main", tag: "v2", files: map[string]string{"notes.txt": "two"}},
	}, nil)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	scope := store.Scope{TenantID: 2, KnowledgeID: 5}
	stop := errors.New("stop")
	var saved []string
	h := Handler{
		Authorize: func(_ context.Context, got store.Scope, r Repository) error {
			require.Equal(t, scope, got)
			require.Equal(t, remote, r.URL)
			return nil
		},
		Select: func(_ context.Context, _ store.Scope, info source.FileInfo) (string, error) {
			require.Equal(t, "notes.txt", info.Filename)
			return "plain", nil
		},
		Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
			b, err := io.ReadAll(r)
			saved = append(saved, string(b))
			return "db://1", "", err
		},
	}
	for _, tc := range []struct {
		repo Repository
		want string
		fail bool
	}{
		{Repository{URL: remote, Commit: tags["v1"], Tag: "v2", Branch: "main"}, "one", false},
		{Repository{URL: remote, Tag: "v1", Branch: "main"}, "one", false},
		{Repository{URL: remote, Branch: "main"}, "two", true},
		{Repository{URL: remote, Branch: "missing"}, "", false},
	} {
		saved = nil
		err := h.Read(context.Background(), scope, Input{Repository: tc.repo}, func(m source.Material) error {
			require.Equal(t, "notes.txt", m.Item.Title)
			require.Nil(t, m.Item.Metadata)
			if tc.fail {
				return stop
			}
			return nil
		})
		switch {
		case tc.want == "":
			require.Error(t, err)
			require.NotContains(t, err.Error(), remote)
			require.Empty(t, saved)
		case tc.fail:
			require.ErrorIs(t, err, stop)
		default:
			require.NoError(t, err)
		}
		if tc.want != "" {
			require.Equal(t, []string{tc.want}, saved)
		}
		leftovers, err := filepath.Glob(filepath.Join(tmp, "cool-agent-go-repo-*"))
		require.NoError(t, err)
		require.Empty(t, leftovers)
	}
}

func TestRepoHandlerAccess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{KnowledgeID: 2}
	root := t.TempDir()
	denied := errors.New("denied")
	var checks int
	h := Handler{
		Authorize: func(context.Context, store.Scope, Repository) error {
			checks++
			return denied
		},
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
			t.Fatal("unexpected selection")
			return "", nil
		},
		Save: func(context.Context, store.Scope, source.FileInfo, io.Reader) (string, string, error) {
			t.Fatal("unexpected save")
			return "", "", nil
		},
	}
	yield := func(source.Material) error { t.Fatal("unexpected yield"); return nil }
	for _, r := range []Repository{
		{}, {Dir: root, URL: "remote"}, {URL: "--bad"}, {URL: "remote", Commit: "--bad"},
		{Dir: root, Subdir: "../outside"}, {Dir: root, Subdir: "/abs"},
		{Dir: root, Subdir: ".git/objects"}, {Dir: root, Subdir: "src/vendor"},
	} {
		require.Error(t, h.Read(ctx, scope, Input{Repository: r, SkipDirs: []string{"vendor"}}, yield))
	}
	in := Input{Repository: Repository{Dir: root}}
	require.Error(t, h.Read(ctx, scope, in, nil))
	require.Error(t, Handler{Save: h.Save, Select: h.Select}.Read(ctx, scope, in, yield))
	require.Error(t, Handler{Authorize: h.Authorize}.Read(ctx, scope, in, yield))
	require.Zero(t, checks)
	require.ErrorIs(t, h.Read(ctx, scope, in, yield), denied)
	require.Equal(t, 1, checks)
	h.Authorize = func(context.Context, store.Scope, Repository) error { return nil }
	in.Repository.Subdir = "missing"
	require.ErrorIs(t, h.Read(ctx, scope, in, yield), fs.ErrNotExist)
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err == nil {
		in.Repository.Subdir = "link/outside"
		require.ErrorIs(t, h.Read(ctx, scope, in, yield), fs.ErrPermission)
	}
	h.Authorize = func(context.Context, store.Scope, Repository) error { cancel(); return nil }
	require.ErrorIs(t, h.Read(ctx, scope, in, yield), context.Canceled)
}
