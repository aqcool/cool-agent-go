package file_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

type uploadStream struct {
	io.Reader
	closed bool
}

func (s *uploadStream) Close() error {
	s.closed = true
	return nil
}

func TestUpload(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{TenantID: 3, KnowledgeID: 5}
	body := strings.NewReader("data")
	stream := &uploadStream{Reader: body}
	info := source.FileInfo{Filename: "合同.PDF", ContentType: "application/octet-stream"}
	var calls []string
	h := file.Handler{
		Select: func(c context.Context, s store.Scope, got source.FileInfo) (string, error) {
			calls = append(calls, "select")
			require.Same(t, ctx, c)
			require.Equal(t, scope, s)
			require.Equal(t, info, got)
			require.Equal(t, 4, body.Len())
			return "ocr", nil
		},
		Save: func(c context.Context, s store.Scope, got source.FileInfo, r io.Reader) (string, string, error) {
			calls = append(calls, "save")
			require.Same(t, ctx, c)
			require.Equal(t, scope, s)
			require.Equal(t, info, got)
			b, err := io.ReadAll(r)
			require.NoError(t, err)
			require.Equal(t, "data", string(b))
			return "db://42", "", nil
		},
	}
	in := file.Input{Info: source.FileInfo{Filename: info.Filename}, Reader: stream}
	stop := errors.New("stop")
	err := h.Read(ctx, scope, in, func(m source.Material) error {
		calls = append(calls, "yield")
		require.Equal(t, "ocr", m.Parser)
		require.Equal(t, store.ItemSpec{Title: info.Filename, URI: "db://42", ContentType: info.ContentType}, m.Item.ItemSpec)
		return stop
	})
	require.ErrorIs(t, err, stop)
	require.Equal(t, []string{"select", "save", "yield"}, calls)
	require.False(t, stream.closed)
}

func TestExistingOriginal(t *testing.T) {
	scope := store.Scope{TenantID: 3, KnowledgeID: 5}
	in := file.Input{URI: "db://42", Title: "合同", Metadata: store.Metadata{"tag": "test"}}
	info := source.FileInfo{Filename: "document.PDF", ContentType: "Application/PDF; version=1.5", Size: 72}
	var calls []string
	h := file.Handler{
		Resolve: func(_ context.Context, s store.Scope, uri string) (source.FileInfo, string, error) {
			calls = append(calls, "resolve")
			require.Equal(t, in.URI, uri)
			if s != scope {
				return source.FileInfo{}, "", store.ErrNotFound
			}
			return info, "hash", nil
		},
		Select: func(_ context.Context, s store.Scope, got source.FileInfo) (string, error) {
			calls = append(calls, "select")
			require.Equal(t, scope, s)
			require.Equal(t, source.FileInfo{Filename: info.Filename, ContentType: "application/pdf", Size: 72}, got)
			return "pdf", nil
		},
	}
	yield := func(m source.Material) error {
		calls = append(calls, "yield")
		require.Equal(t, "pdf", m.Parser)
		require.Equal(t, store.ItemSpec{Title: in.Title, URI: in.URI, ContentHash: "hash", ContentType: "application/pdf"}, m.Item.ItemSpec)
		require.Equal(t, in.Metadata, m.Item.Metadata)
		return nil
	}
	ctx := context.Background()
	require.ErrorIs(t, h.Read(ctx, store.Scope{TenantID: 4, KnowledgeID: 5}, in, yield), store.ErrNotFound)
	info.Filename = "../bad"
	require.Error(t, h.Read(ctx, scope, in, yield))
	info.Filename = "document.PDF"
	require.NoError(t, h.Read(ctx, scope, in, yield))
	require.Equal(t, []string{"resolve", "resolve", "resolve", "select", "yield"}, calls)
}

func TestFileRejectsBeforeCallbacks(t *testing.T) {
	body := strings.NewReader("data")
	info := source.FileInfo{Filename: "file.txt"}
	upload := file.Input{Reader: body, Info: info}
	h := file.Handler{
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
			t.Fatal("unexpected selection")
			return "", nil
		},
		Save: func(context.Context, store.Scope, source.FileInfo, io.Reader) (string, string, error) {
			t.Fatal("unexpected save")
			return "", "", nil
		},
		Resolve: func(context.Context, store.Scope, string) (source.FileInfo, string, error) {
			t.Fatal("unexpected resolution")
			return source.FileInfo{}, "", nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{KnowledgeID: 1}
	yield := func(source.Material) error { t.Fatal("unexpected yield"); return nil }
	for _, in := range []file.Input{
		{}, {URI: " "}, {URI: "db://42", Info: info}, {URI: "db://42", Reader: body, Info: info},
		{Reader: (*strings.Reader)(nil), Info: info},
		{Reader: body, Info: source.FileInfo{Filename: "x", Size: -1}},
		{Reader: body, Info: source.FileInfo{Filename: "x", ContentType: "bad"}},
		{Reader: body, Info: source.FileInfo{Filename: "x", ContentType: "text/plain; bad"}},
	} {
		require.Error(t, h.Read(ctx, scope, in, yield))
	}
	for _, name := range []string{"", " ", ".", "..", "../a", `C:\dir\file`, "a\x00b", "a\nb", "\xff"} {
		require.Error(t, h.Read(ctx, scope, file.Input{Reader: body, Info: source.FileInfo{Filename: name}}, yield))
	}
	require.Error(t, h.Read(ctx, scope, upload, nil))
	require.Error(t, file.Handler{Select: h.Select}.Read(ctx, scope, upload, yield))
	require.Error(t, file.Handler{Select: h.Select}.Read(ctx, scope, file.Input{URI: "db://42"}, yield))
	require.Error(t, file.Handler{Resolve: h.Resolve}.Read(ctx, scope, file.Input{URI: "db://42"}, yield))
	cancel()
	require.ErrorIs(t, h.Read(ctx, scope, upload, yield), context.Canceled)
	require.Equal(t, 4, body.Len())
}

func TestFileStopsOnFailure(t *testing.T) {
	stop := errors.New("stop")
	for _, tc := range []struct {
		stage string
		calls []string
		want  error
	}{
		{"cancel resolve", []string{"resolve"}, context.Canceled},
		{"cancel select", []string{"select"}, context.Canceled},
		{"select error", []string{"select"}, stop},
		{"blank key", []string{"select"}, nil},
		{"read error", []string{"select", "save"}, io.ErrUnexpectedEOF},
		{"cancel save", []string{"select", "save"}, context.Canceled},
		{"blank URI", []string{"select", "save"}, nil},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var calls []string
			info := source.FileInfo{Filename: "a.pdf"}
			body := strings.NewReader("data")
			stream := &uploadStream{Reader: body}
			in := file.Input{Reader: stream, Info: info}
			if tc.stage == "cancel resolve" {
				in = file.Input{URI: "db://42"}
			}
			if tc.stage == "read error" {
				stream.Reader = io.MultiReader(body, iotest.ErrReader(io.ErrUnexpectedEOF))
			}
			h := file.Handler{
				Resolve: func(context.Context, store.Scope, string) (source.FileInfo, string, error) {
					calls = append(calls, "resolve")
					cancel()
					return info, "", nil
				},
				Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
					calls = append(calls, "select")
					switch tc.stage {
					case "cancel select":
						cancel()
					case "select error":
						return "", stop
					case "blank key":
						return " ", nil
					}
					return "pdf", nil
				},
				Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
					calls = append(calls, "save")
					_, err := io.Copy(io.Discard, r)
					if tc.stage == "cancel save" {
						cancel()
					}
					if tc.stage == "blank URI" {
						return "\t", "", nil
					}
					return "db://42", "", err
				},
			}
			err := h.Read(ctx, store.Scope{KnowledgeID: 1}, in, func(source.Material) error {
				t.Fatal("unexpected yield")
				return nil
			})
			require.Error(t, err)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
			}
			require.Equal(t, tc.calls, calls)
			require.False(t, stream.closed)
			if len(calls) == 1 {
				require.Equal(t, 4, body.Len())
			}
		})
	}
}
