package url_test

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	urlsource "github.com/aqcool/cool-agent-go/knowledge/source/url"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

type trackedBody struct {
	io.Reader
	close func() error
}

func (b *trackedBody) Close() error {
	return b.close()
}

func TestURLRejectsBeforeFetch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{KnowledgeID: 1}
	h := urlsource.Handler{
		Fetch: func(context.Context, store.Scope, string) (source.FileInfo, io.ReadCloser, error) {
			t.Fatal("unexpected fetch")
			return source.FileInfo{}, nil, nil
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
	yield := func(source.Material) error { t.Fatal("unexpected delivery"); return nil }
	for _, raw := range []string{
		"", "/relative", "//example.org", "file:///secret", "ftp://example.org",
		"http:opaque", "https:///path", "https://:443", "https://example.org:65536",
		"https://user:secret@example.org", "http://@example.org", "https://example.org/a b",
		"https://example.org/%ZZ?key=secret", "https://example.org/?key=%xy", "http://host\n",
	} {
		err := h.Read(ctx, scope, urlsource.Input{URL: raw}, yield)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "secret")
	}
	valid := urlsource.Input{URL: "https://example.org"}
	require.Error(t, h.Read(ctx, scope, valid, nil))
	require.Error(t, urlsource.Handler{Select: h.Select, Save: h.Save}.Read(ctx, scope, valid, yield))
	require.Error(t, urlsource.Handler{Fetch: h.Fetch, Save: h.Save}.Read(ctx, scope, valid, yield))
	require.Error(t, urlsource.Handler{Fetch: h.Fetch, Select: h.Select}.Read(ctx, scope, valid, yield))
	cancel()
	require.ErrorIs(t, h.Read(ctx, scope, valid, yield), context.Canceled)
}

func TestURLBodyLifecycle(t *testing.T) {
	const target = "https://example.org/page?signature=secret"
	denied := errors.New("denied")
	stop := errors.New("stop")
	networkErr := &url.Error{Op: "Get", URL: target, Err: denied}
	for _, tc := range []struct {
		stage string
		calls string
		want  error
	}{
		{"success", "fetch select save yield close", nil},
		{"fetch", "fetch", denied},
		{"nil body", "fetch", nil},
		{"typed nil", "fetch", nil},
		{"bad name", "fetch close", nil},
		{"cancel", "fetch close", context.Canceled},
		{"select", "fetch select close", stop},
		{"read", "fetch select save close", denied},
		{"save", "fetch select save close", stop},
		{"yield and close", "fetch select save yield close", stop},
		{"close", "fetch select save yield close", denied},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			content := strings.NewReader("original")
			var calls []string
			body := &trackedBody{Reader: content, close: func() error {
				calls = append(calls, "close")
				if tc.stage == "close" || tc.stage == "yield and close" {
					return networkErr
				}
				return nil
			}}
			h := urlsource.Handler{
				Fetch: func(context.Context, store.Scope, string) (source.FileInfo, io.ReadCloser, error) {
					calls = append(calls, "fetch")
					info := source.FileInfo{Filename: "page.html"}
					switch tc.stage {
					case "fetch":
						return info, nil, networkErr
					case "nil body":
						return info, nil, nil
					case "typed nil":
						return info, (*trackedBody)(nil), nil
					case "bad name":
						info.Filename = "../page.html"
					case "cancel":
						cancel()
					case "read":
						body.Reader = io.MultiReader(content, iotest.ErrReader(networkErr))
					}
					return info, body, nil
				},
				Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
					calls = append(calls, "select")
					if tc.stage == "select" {
						return "", stop
					}
					return "html", nil
				},
				Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
					calls = append(calls, "save")
					if tc.stage == "save" {
						return "", "", stop
					}
					_, err := io.Copy(io.Discard, r)
					return "db://42", "", err
				},
			}
			err := h.Read(ctx, store.Scope{KnowledgeID: 1}, urlsource.Input{URL: target}, func(source.Material) error {
				calls = append(calls, "yield")
				if tc.stage == "yield and close" {
					return stop
				}
				return nil
			})
			require.Equal(t, tc.calls, strings.Join(calls, " "))
			if tc.stage == "success" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.NotContains(t, err.Error(), "secret")
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
			}
			if tc.stage == "yield and close" {
				require.ErrorIs(t, err, denied)
			}
			if tc.stage == "select" {
				require.Equal(t, len("original"), content.Len())
			}
		})
	}
}
