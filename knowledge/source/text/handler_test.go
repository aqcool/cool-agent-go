package text_test

import (
	"context"
	"io"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestTextRead(t *testing.T) {
	scope := store.Scope{TenantID: 5, KnowledgeID: 9}
	const content = "  # 交接记录\r\n\t- e\u0301  \n"
	for _, tc := range []struct{ input, name, media string }{
		{"", "content.txt", "text/plain"},
		{"TEXT/Plain; charset=utf-8", "content.txt", "text/plain"},
		{`Text/Markdown; charset="UTF-8"`, "content.md", "text/markdown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := source.FileInfo{Filename: tc.name, ContentType: tc.media, Size: int64(len(content))}
			var calls []string
			h := text.Handler{
				Select: func(_ context.Context, s store.Scope, info source.FileInfo) (string, error) {
					calls = append(calls, "select")
					require.Equal(t, scope, s)
					require.Equal(t, want, info)
					return "selected", nil
				},
				Save: func(_ context.Context, s store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
					calls = append(calls, "save")
					require.Equal(t, scope, s)
					require.Equal(t, want, info)
					b, err := io.ReadAll(r)
					require.NoError(t, err)
					require.Equal(t, content, string(b))
					return "db://42", "hash", nil
				},
			}
			in := text.Input{Title: "A/B", Content: content, ContentType: tc.input, Metadata: store.Metadata{"team": "ops"}}
			err := h.Read(context.Background(), scope, in, func(m source.Material) error {
				calls = append(calls, "yield")
				require.Equal(t, "selected", m.Parser)
				require.Equal(t, store.ItemSpec{Title: in.Title, ContentType: tc.media, URI: "db://42", ContentHash: "hash"}, m.Item.ItemSpec)
				require.Equal(t, store.Metadata{"team": "ops"}, m.Item.Metadata)
				return nil
			})
			require.NoError(t, err)
			require.Equal(t, []string{"select", "save", "yield"}, calls)
		})
	}
}

func TestTextRejectsInvalidInput(t *testing.T) {
	h := text.Handler{
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
			t.Fatal("unexpected selection")
			return "", nil
		},
		Save: func(context.Context, store.Scope, source.FileInfo, io.Reader) (string, string, error) {
			t.Fatal("unexpected save")
			return "", "", nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{KnowledgeID: 1}
	yield := func(source.Material) error {
		t.Fatal("unexpected material")
		return nil
	}
	for _, in := range []text.Input{
		{Title: " ", Content: "ok"},
		{Title: "note", Content: "\u3000\n"},
		{Title: "note", Content: "\xff"},
		{Title: "note", Content: "ok", ContentType: "text/html"},
		{Title: "note", Content: "ok", ContentType: "text/plain; charset"},
		{Title: "note", Content: "ok", ContentType: "text/plain; charset=latin1"},
	} {
		require.Error(t, h.Read(ctx, scope, in, yield))
	}
	valid := text.Input{Title: "note", Content: "hello"}
	require.Error(t, text.Handler{Select: h.Select}.Read(ctx, scope, valid, yield))
	require.Error(t, text.Handler{Save: h.Save}.Read(ctx, scope, valid, yield))
	require.Error(t, h.Read(ctx, scope, valid, nil))
	cancel()
	require.ErrorIs(t, h.Read(ctx, scope, valid, yield), context.Canceled)
}
