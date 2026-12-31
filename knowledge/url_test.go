package knowledge_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	urlsource "github.com/aqcool/cool-agent-go/knowledge/source/url"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestDispatchURLSnapshots(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{TenantID: 2, KnowledgeID: 7}
	const pageURL = "https://docs.example.org/g%2fuide?sig=a%2Bb+z&x=2&x=1&u=%23"
	const pdfURL = "http://docs.example.org:8080/download/42"
	const first = "<html>\r\n  使用指南\n</html>"
	page := first
	html, pdf := &dispatchParser{}, &dispatchParser{}
	var calls []string
	snapshots := make(map[string]string)
	h := urlsource.Handler{
		Fetch: func(c context.Context, s store.Scope, target string) (source.FileInfo, io.ReadCloser, error) {
			require.Same(t, ctx, c)
			require.Equal(t, scope, s)
			calls = append(calls, "fetch")
			switch target {
			case pageURL:
				return source.FileInfo{Filename: "page.html", ContentType: "Text/HTML; charset=utf-8"},
					io.NopCloser(strings.NewReader(page)), nil
			case pdfURL:
				return source.FileInfo{Filename: "manual.pdf", ContentType: "application/pdf", Size: 4},
					io.NopCloser(strings.NewReader("%PDF")), nil
			default:
				t.Fatal("unexpected fetch target")
				return source.FileInfo{}, nil, nil
			}
		},
		Select: func(_ context.Context, s store.Scope, info source.FileInfo) (string, error) {
			require.Equal(t, scope, s)
			calls = append(calls, "select")
			if info.Filename == "page.html" {
				require.Equal(t, "text/html", info.ContentType)
				return "html-v1", nil
			}
			require.Equal(t, source.FileInfo{Filename: "manual.pdf", ContentType: "application/pdf", Size: 4}, info)
			return "pdf-v1", nil
		},
		Save: func(_ context.Context, s store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
			require.Equal(t, scope, s)
			calls = append(calls, "save")
			data, err := io.ReadAll(r)
			require.NoError(t, err)
			uri := fmt.Sprintf("db://originals/%d", len(snapshots)+1)
			snapshots[uri] = string(data)
			return uri, "hash", nil
		},
	}
	kb := knowledge.New(
		knowledge.WithKnowStore(dispatchStore{scope: scope}),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: "html-v1", Parser: html}, {Key: "pdf-v1", Parser: pdf}}),
		knowledge.WithSourceHandlers([]knowledge.SourceBinding{knowledge.BindSource("url", h)}),
	)
	var items []store.NewItem
	consume := func(m source.Material, p extractor.Parser) error {
		calls = append(calls, "yield")
		if m.Item.ContentType == "text/html" {
			require.Equal(t, "html-v1", m.Parser)
			require.Same(t, html, p)
		} else {
			require.Equal(t, "application/pdf", m.Item.ContentType)
			require.Equal(t, "pdf-v1", m.Parser)
			require.Same(t, pdf, p)
		}
		items = append(items, m.Item)
		return nil
	}
	in := urlsource.Input{URL: pageURL + "#section", Title: "指南", Metadata: store.Metadata{"team": "ops"}}
	require.ErrorIs(t, kb.DispatchSource(ctx, store.Scope{KnowledgeID: 7}, "url", in, consume), store.ErrNotFound)
	require.Empty(t, calls)
	dispatch := func(input urlsource.Input) {
		t.Helper()
		calls = nil
		require.NoError(t, kb.DispatchSource(ctx, scope, "url", input, consume))
		require.Equal(t, []string{"fetch", "select", "save", "yield"}, calls)
	}
	dispatch(in)
	page = "<p>updated</p>"
	dispatch(in)
	dispatch(urlsource.Input{URL: pdfURL})
	require.Len(t, items, 3)
	require.Equal(t, store.ItemSpec{Title: "指南", ContentType: "text/html", URI: "db://originals/1", ContentHash: "hash"}, items[0].ItemSpec)
	require.Equal(t, store.Metadata{"team": "ops"}, items[0].Metadata)
	require.Equal(t, first, snapshots[items[0].URI])
	require.Equal(t, page, snapshots[items[1].URI])
	require.Equal(t, "%PDF", snapshots[items[2].URI])
	require.Equal(t, "manual.pdf", items[2].Title)
	require.Nil(t, items[2].Metadata)
}
