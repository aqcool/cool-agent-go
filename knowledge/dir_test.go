package knowledge_test

import (
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/dir"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestDispatchDirectory(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "sub"), 0700))
	for _, name := range []string{"a.txt", "skip.csv", "sub/a.txt", "sub/b.PDF"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0600))
	}
	scope := store.Scope{TenantID: 3, KnowledgeID: 7}
	plain, ocr := &dispatchParser{}, &dispatchParser{}
	h := dir.Handler{
		Select: func(_ context.Context, s store.Scope, info source.FileInfo) (string, error) {
			require.Equal(t, scope, s)
			require.Equal(t, "application/octet-stream", info.ContentType)
			return strings.ToLower(path.Ext(info.Filename)), nil
		},
		Save: func(_ context.Context, s store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
			require.Equal(t, scope, s)
			data, err := io.ReadAll(r)
			require.NoError(t, err)
			require.Equal(t, path.Base(string(data)), info.Filename)
			require.Equal(t, int64(len(data)), info.Size)
			return "db://" + string(data), "hash", nil
		},
	}
	kb := knowledge.New(
		knowledge.WithKnowStore(dispatchStore{scope: scope}),
		knowledge.WithSourceHandlers([]knowledge.SourceBinding{knowledge.BindSource("folder", h)}),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: ".pdf", Parser: ocr}, {Key: ".txt", Parser: plain}}),
	)
	in := dir.Input{
		Root: os.DirFS(root), FileExtensions: []string{".TXT", ".pdf"},
		Metadata: store.Metadata{"tag": "draft"},
	}
	var items []store.NewItem
	consume := func(m source.Material, p extractor.Parser) error {
		if m.Parser == ".txt" {
			require.Same(t, plain, p)
		} else {
			require.Same(t, ocr, p)
		}
		require.Equal(t, "db://"+m.Item.Title, m.Item.URI)
		require.Equal(t, "hash", m.Item.ContentHash)
		items = append(items, m.Item)
		return nil
	}
	ctx := context.Background()
	require.NoError(t, kb.DispatchSource(ctx, scope, "folder", in, consume))
	require.Len(t, items, 1)
	require.Equal(t, "a.txt", items[0].Title)
	items = nil
	in.Recursive = true
	require.NoError(t, kb.DispatchSource(ctx, scope, "folder", in, consume))
	require.Len(t, items, 3)
	require.Equal(t, []string{"a.txt", "sub/a.txt", "sub/b.PDF"}, []string{items[0].Title, items[1].Title, items[2].Title})
	items[0].Metadata["tag"] = "changed"
	require.Equal(t, store.Metadata{"tag": "draft"}, items[1].Metadata)
	require.Equal(t, items[1].Metadata, in.Metadata)
}
