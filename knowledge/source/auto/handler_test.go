package auto_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/auto"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestAutoDetection(t *testing.T) {
	scope := store.Scope{KnowledgeID: 3}
	ctx := context.Background()
	root := fstest.MapFS{
		"docs/a.txt":     {Data: []byte("a")},
		"docs/sub/b.txt": {Data: []byte("b")},
		"link":           {Mode: fs.ModeSymlink},
		"pipe":           {Mode: fs.ModeNamedPipe},
	}
	var saved []string
	h := auto.Handler{
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "p", nil },
		Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
			data, err := io.ReadAll(r)
			saved = append(saved, string(data))
			return "db://42", "", err
		},
	}
	yield := func(source.Material) error { return nil }
	require.NoError(t, h.Read(ctx, scope, auto.Input{}, yield))
	require.NoError(t, h.Read(ctx, scope, auto.Input{Values: []string{"handler.go"}}, yield))
	in := auto.Input{Root: root, Values: []string{"./docs/", "missing.txt", "multi\nline", "see https://example.org"}}
	require.NoError(t, h.Read(ctx, scope, in, yield))
	require.Equal(t, []string{"handler.go", "a", "missing.txt", "multi\nline", "see https://example.org"}, saved)
	saved = nil
	for _, value := range []string{" ", "../outside", "/abs", "link", "link/a", "pipe", "ftp://example.org", "http://", "https://example.org", " https://example.org/?sig=secret"} {
		in.Values = []string{value, "later"}
		require.Error(t, h.Read(ctx, scope, in, yield))
	}
	require.Empty(t, saved)
}

func TestAutoStopsBeforeNextSource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls []string
	denied := errors.New("denied")
	h := auto.Handler{
		Fetch: func(context.Context, store.Scope, string) (source.FileInfo, io.ReadCloser, error) {
			calls = append(calls, "fetch")
			return source.FileInfo{}, nil, denied
		},
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "p", nil },
		Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
			calls = append(calls, "save")
			_, err := io.Copy(io.Discard, r)
			return "db://42", "", err
		},
	}
	scope := store.Scope{KnowledgeID: 3}
	in := auto.Input{Values: []string{"plain", "https://example.org/?sig=secret", "later"}}
	yield := func(source.Material) error { return nil }
	require.Error(t, h.Read(ctx, scope, in, nil))
	require.Error(t, auto.Handler{Fetch: h.Fetch}.Read(ctx, scope, in, yield))
	err := h.Read(ctx, scope, in, yield)
	require.ErrorIs(t, err, denied)
	require.ErrorContains(t, err, "input 2")
	require.NotContains(t, err.Error(), "secret")
	require.Equal(t, []string{"save", "fetch"}, calls)
	calls = nil
	require.ErrorIs(t, h.Read(ctx, scope, in, func(source.Material) error { return io.ErrClosedPipe }), io.ErrClosedPipe)
	require.Equal(t, []string{"save"}, calls)
	calls = nil
	require.ErrorIs(t, h.Read(ctx, scope, in, func(source.Material) error { cancel(); return nil }), context.Canceled)
	require.Equal(t, []string{"save"}, calls)
}
