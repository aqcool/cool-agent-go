package knowledge_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/auto"
	"github.com/aqcool/cool-agent-go/knowledge/source/repo"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestDispatchAutoAndRepo(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 1, KnowledgeID: 3}
	root := t.TempDir()
	for _, name := range []string{
		"readme.txt", "docs/a.txt", "docs/sub/b.PDF",
		"src/main.go", "src/main_test.go", "src/sub/lib.go", "src/sub/.git",
		"src/vendor/dep.go", "src/.git/hidden.go", "src/skip.log", "outside.go",
	} {
		dst := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(dst), 0700))
		require.NoError(t, os.WriteFile(dst, []byte(name), 0600))
	}
	var saved []string
	save := func(_ context.Context, s store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
		require.Equal(t, scope, s)
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, path.Base(info.Filename), info.Filename)
		saved = append(saved, string(data))
		return fmt.Sprintf("db://%d", len(saved)), "", nil
	}
	selectParser := func(_ context.Context, s store.Scope, info source.FileInfo) (string, error) {
		require.Equal(t, scope, s)
		return strings.ToLower(path.Ext(info.Filename)), nil
	}
	automatic := auto.Handler{Save: save, Select: selectParser,
		Fetch: func(_ context.Context, s store.Scope, address string) (source.FileInfo, io.ReadCloser, error) {
			require.Equal(t, scope, s)
			require.Equal(t, "https://example.org/guide", address)
			return source.FileInfo{Filename: "guide.txt"}, io.NopCloser(strings.NewReader("web")), nil
		},
	}
	repository := repo.Repository{Dir: root, Subdir: "src"}
	checked := 0
	code := repo.Handler{Save: save, Select: selectParser,
		Authorize: func(_ context.Context, s store.Scope, r repo.Repository) error {
			checked++
			require.Equal(t, scope, s)
			require.Equal(t, repository, r)
			return nil
		},
	}
	plain, pdf, goCode := &dispatchParser{}, &dispatchParser{}, &dispatchParser{}
	kb := knowledge.New(
		knowledge.WithKnowStore(dispatchStore{scope: scope}),
		knowledge.WithParsers([]knowledge.ParserBinding{
			{Key: ".go", Parser: goCode}, {Key: ".txt", Parser: plain}, {Key: ".pdf", Parser: pdf},
		}),
		knowledge.WithSourceHandlers([]knowledge.SourceBinding{
			knowledge.BindSource("auto", automatic), knowledge.BindSource("repo", code),
		}),
	)
	var titles []string
	var parsers []extractor.Parser
	meta := store.Metadata{"tag": "source"}
	consume := func(m source.Material, p extractor.Parser) error {
		require.Equal(t, "source", m.Item.Metadata["tag"])
		m.Item.Metadata["tag"] = "changed"
		titles = append(titles, m.Item.Title)
		parsers = append(parsers, p)
		return nil
	}
	mixed := auto.Input{
		Values: []string{"  交接记录  ", "readme.txt", "docs", "https://example.org/guide#section"},
		Root:   os.DirFS(root), Recursive: true, Metadata: meta,
	}
	require.NoError(t, kb.DispatchSource(ctx, scope, "auto", mixed, consume))
	in := repo.Input{
		Repository: repository, Metadata: meta, FileExtensions: []string{".GO"},
		SkipDirs: []string{"vendor"}, SkipSuffixes: []string{"_test.go"},
	}
	require.ErrorIs(t, kb.DispatchSource(ctx, store.Scope{KnowledgeID: 3}, "repo", in, consume), store.ErrNotFound)
	require.Zero(t, checked)
	require.NoError(t, kb.DispatchSource(ctx, scope, "repo", in, consume))
	require.Equal(t, 1, checked)
	require.Equal(t, []string{"Text 1", "readme.txt", "docs/a.txt", "docs/sub/b.PDF", "guide.txt", "src/main.go", "src/sub/lib.go"}, titles)
	require.Equal(t, []string{"  交接记录  ", "readme.txt", "docs/a.txt", "docs/sub/b.PDF", "web", "src/main.go", "src/sub/lib.go"}, saved)
	want := []extractor.Parser{plain, plain, plain, pdf, plain, goCode, goCode}
	for i, parser := range want {
		require.Same(t, parser, parsers[i])
	}
	require.Equal(t, "source", meta["tag"])
}
