package knowledge_test

import (
	"context"
	"fmt"
	"io"
	"path"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/feishu"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestDispatchFeishu(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 3, KnowledgeID: 5}
	const markdown = "  # 交接\n\n    details\n"
	open := func(name, content string) feishu.OpenFile {
		return func(got context.Context, s store.Scope) (source.FileInfo, io.ReadCloser, error) {
			require.Equal(t, ctx, got)
			require.Equal(t, scope, s)
			return source.FileInfo{Filename: name, Size: int64(len(content))}, io.NopCloser(strings.NewReader(content)), nil
		}
	}
	var saved []string
	newKB := func(title string, bindings []knowledge.ParserBinding) *knowledge.BuiltinKnowledge {
		h := feishu.Handler{
			ReadDocument: func(got context.Context, s store.Scope, id string) (feishu.Document, error) {
				require.Equal(t, ctx, got)
				require.Equal(t, scope, s)
				require.Equal(t, "doc", id)
				return feishu.Document{Title: title, Markdown: markdown, Attachments: []feishu.OpenFile{
					open("预算.xlsx", "sheet"), open("合同.pdf", "scan"),
				}}, nil
			},
			Select: func(_ context.Context, s store.Scope, info source.FileInfo) (string, error) {
				require.Equal(t, scope, s)
				if info.Filename == "content.md" {
					require.Equal(t, "text/markdown", info.ContentType)
				}
				return map[string]string{".md": "markdown", ".xlsx": "office", ".pdf": "ocr"}[path.Ext(info.Filename)], nil
			},
			Save: func(_ context.Context, s store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
				require.Equal(t, scope, s)
				data, err := io.ReadAll(r)
				require.NoError(t, err)
				require.Equal(t, info.Size, int64(len(data)))
				saved = append(saved, string(data))
				return fmt.Sprintf("db://%s/%d", title, len(saved)), "", nil
			},
		}
		return knowledge.New(knowledge.WithKnowStore(dispatchStore{scope: scope}),
			knowledge.WithSourceHandlers([]knowledge.SourceBinding{knowledge.BindSource("feishu", h)}),
			knowledge.WithParsers(bindings))
	}
	md, office, ocr := &dispatchParser{}, &dispatchParser{}, &dispatchParser{}
	bindings := []knowledge.ParserBinding{{Key: "markdown", Parser: md}, {Key: "office", Parser: office}, {Key: "ocr", Parser: ocr}}
	a := newKB("A", bindings)
	b := newKB("B", []knowledge.ParserBinding{bindings[2], bindings[1], bindings[0]})
	input := feishu.Input{DocumentID: "doc", Metadata: store.Metadata{"team": "dev"}}
	other := store.Scope{TenantID: 4, KnowledgeID: scope.KnowledgeID}
	err := a.DispatchSource(ctx, other, "feishu", input, func(source.Material, extractor.Parser) error {
		t.Fatal("cross-tenant delivery")
		return nil
	})
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Empty(t, saved)
	for title, kb := range map[string]*knowledge.BuiltinKnowledge{"A": a, "B": b} {
		saved = nil
		var titles, uris []string
		want := []extractor.Parser{md, office, ocr}
		err := kb.DispatchSource(ctx, scope, "feishu", input, func(m source.Material, p extractor.Parser) error {
			require.Same(t, want[len(titles)], p)
			require.Equal(t, store.Metadata{"team": "dev"}, m.Item.Metadata)
			m.Item.Metadata["team"] = "changed"
			titles = append(titles, m.Item.Title)
			uris = append(uris, m.Item.URI)
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, []string{title, title + " / 预算.xlsx", title + " / 合同.pdf"}, titles)
		require.Equal(t, []string{"db://" + title + "/1", "db://" + title + "/2", "db://" + title + "/3"}, uris)
		require.Equal(t, []string{markdown, "sheet", "scan"}, saved)
		require.Equal(t, "dev", input.Metadata["team"])
	}
}
