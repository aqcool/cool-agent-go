package knowledge_test

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestDispatchOriginals(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 1, KnowledgeID: 2}
	plain, pdf, ocr := &dispatchParser{}, &dispatchParser{}, &dispatchParser{}
	parsers := []knowledge.ParserBinding{
		{Key: "text", Parser: plain}, {Key: "pdf", Parser: pdf}, {Key: "ocr", Parser: ocr},
	}
	var saved []string
	save := func(_ context.Context, _ store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
		_, err := io.Copy(io.Discard, r)
		saved = append(saved, info.Filename)
		return "db://" + info.Filename, "", err
	}
	scan := source.FileInfo{Filename: "scan.pdf", ContentType: "application/pdf"}
	resolve := func(context.Context, store.Scope, string) (source.FileInfo, string, error) {
		return scan, "", nil
	}
	selectParser := func(_ context.Context, _ store.Scope, info source.FileInfo) (string, error) {
		switch info.ContentType {
		case "text/plain":
			return "text", nil
		case "application/pdf":
			return "ocr", nil
		default:
			return "missing", nil
		}
	}
	handlers := []knowledge.SourceBinding{
		knowledge.BindSource("paste", text.Handler{Save: save, Select: selectParser}),
		knowledge.BindSource("file", file.Handler{Save: save, Resolve: resolve, Select: selectParser}),
	}
	for i := 0; i < 2; i++ {
		saved = nil
		kb := knowledge.New(knowledge.WithKnowStore(dispatchStore{scope: scope}),
			knowledge.WithSourceHandlers(handlers), knowledge.WithParsers(parsers))
		var delivered []string
		consume := func(m source.Material, p extractor.Parser) error {
			delivered = append(delivered, m.Item.URI)
			if m.Item.ContentType == "application/pdf" {
				require.Same(t, ocr, p)
			} else {
				require.Same(t, plain, p)
			}
			return nil
		}
		note := text.Input{Title: "note", Content: "body"}
		require.NoError(t, kb.DispatchSource(ctx, scope, "paste", note, consume))
		upload := file.Input{Info: scan, Reader: strings.NewReader("scan")}
		require.NoError(t, kb.DispatchSource(ctx, scope, "file", upload, consume))
		require.NoError(t, kb.DispatchSource(ctx, scope, "file", file.Input{URI: "db://42"}, consume))
		note.ContentType = "text/markdown"
		require.ErrorContains(t, kb.DispatchSource(ctx, scope, "paste", note, consume), "unknown parser")
		require.Equal(t, []string{"content.txt", "scan.pdf", "content.md"}, saved)
		require.Equal(t, []string{"db://content.txt", "db://scan.pdf", "db://42"}, delivered)
		slices.Reverse(parsers)
	}
}
