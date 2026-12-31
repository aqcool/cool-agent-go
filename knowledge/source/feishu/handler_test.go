package feishu_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/feishu"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

type stream struct {
	io.Reader
	close func() error
}

func (s *stream) Close() error { return s.close() }

func handlerFor(doc feishu.Document) feishu.Handler {
	return feishu.Handler{
		ReadDocument: func(context.Context, store.Scope, string) (feishu.Document, error) { return doc, nil },
		Select: func(_ context.Context, _ store.Scope, info source.FileInfo) (string, error) {
			return info.Filename, nil
		},
		Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
			_, err := io.Copy(io.Discard, r)
			return "db://original", "", err
		},
	}
}

func TestFolderOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{TenantID: 1, KnowledgeID: 2}
	var events []string
	open := func(name string) feishu.OpenFile {
		return func(context.Context, store.Scope) (source.FileInfo, io.ReadCloser, error) {
			events = append(events, "open "+name)
			return source.FileInfo{Filename: name}, &stream{strings.NewReader("data"), func() error {
				events = append(events, "close")
				return nil
			}}, nil
		}
	}
	h := handlerFor(feishu.Document{Title: "Online", Markdown: " \n", Attachments: []feishu.OpenFile{open("a"), open("a")}})
	h.ListFolder = func(got context.Context, s store.Scope, folder, page string) ([]feishu.Entry, string, error) {
		require.Same(t, ctx, got)
		require.Equal(t, scope, s)
		require.Equal(t, "drive", folder)
		events = append(events, "page"+page)
		switch page {
		case "":
			return []feishu.Entry{{DocumentID: "doc"}}, "2", nil
		case "2":
			return nil, "3", nil
		case "3":
			return []feishu.Entry{{OpenFile: open("word.docx")}}, "", nil
		default:
			t.Fatal("unexpected page")
			return nil, "", nil
		}
	}
	err := h.Read(ctx, scope, feishu.Input{FolderToken: "drive"}, func(m source.Material) error {
		events = append(events, m.Item.Title)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, []string{"page", "open a", "Online / a", "close", "open a", "Online / a", "close",
		"page2", "page3", "open word.docx", "word.docx", "close"}, events)
}

func TestValidation(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{KnowledgeID: 1}
	doc := feishu.Input{DocumentID: "doc"}
	folder := feishu.Input{FolderToken: "folder"}
	yield := func(source.Material) error { t.Fatal("unexpected delivery"); return nil }
	open := func(context.Context, store.Scope) (source.FileInfo, io.ReadCloser, error) {
		t.Fatal("unexpected download")
		return source.FileInfo{}, nil, nil
	}
	h := handlerFor(feishu.Document{})
	h.ReadDocument = func(context.Context, store.Scope, string) (feishu.Document, error) {
		t.Fatal("unexpected document read")
		return feishu.Document{}, nil
	}
	require.Error(t, h.Read(ctx, scope, folder, yield))
	h.ListFolder = func(context.Context, store.Scope, string, string) ([]feishu.Entry, string, error) {
		t.Fatal("unexpected listing")
		return nil, "", nil
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, h.Read(canceled, scope, doc, yield), context.Canceled)
	for _, input := range []feishu.Input{{}, {FolderToken: " "}, {DocumentID: " "}, {DocumentID: "id", FolderToken: "folder"}} {
		require.Error(t, h.Read(ctx, scope, input, yield))
	}
	require.Error(t, h.Read(ctx, scope, doc, nil))
	for _, invalid := range []feishu.Handler{
		{ListFolder: h.ListFolder, ReadDocument: h.ReadDocument, Select: h.Select},
		{ListFolder: h.ListFolder, ReadDocument: h.ReadDocument, Save: h.Save},
		{ListFolder: h.ListFolder, Save: h.Save, Select: h.Select},
	} {
		require.Error(t, invalid.Read(ctx, scope, folder, yield))
	}
	for _, entry := range []feishu.Entry{{}, {DocumentID: " "}, {DocumentID: "id", OpenFile: open}} {
		h.ListFolder = func(context.Context, store.Scope, string, string) ([]feishu.Entry, string, error) {
			return []feishu.Entry{entry}, "", nil
		}
		require.Error(t, h.Read(ctx, scope, folder, yield))
	}
	h.ListFolder = func(context.Context, store.Scope, string, string) ([]feishu.Entry, string, error) {
		return nil, "", nil
	}
	require.NoError(t, h.Read(ctx, scope, folder, yield))
	for _, invalid := range []feishu.Document{
		{Title: " ", Attachments: []feishu.OpenFile{open}}, {Title: "ok", Markdown: "\n"},
		{Title: "ok", Markdown: "\xff", Attachments: []feishu.OpenFile{open}},
		{Title: "ok", Markdown: "body", Attachments: []feishu.OpenFile{open, nil}},
	} {
		h := handlerFor(invalid)
		h.Select = func(context.Context, store.Scope, source.FileInfo) (string, error) {
			t.Fatal("selected before validating document")
			return "", nil
		}
		require.Error(t, h.Read(ctx, scope, doc, yield))
	}
}

func TestFolderStopsBeforeInvalidPage(t *testing.T) {
	for _, stage := range []string{"cycle", "denied", "revision changed", "cancel", "cancel empty page"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			failure := errors.New("private-secret")
			listed, read := 0, 0
			h := handlerFor(feishu.Document{})
			h.ListFolder = func(_ context.Context, _ store.Scope, _, page string) ([]feishu.Entry, string, error) {
				listed++
				require.LessOrEqual(t, listed, 3)
				switch stage {
				case "denied":
					return nil, "", failure
				case "cancel":
					cancel()
				case "cancel empty page":
					cancel()
					return nil, "secret", nil
				case "cycle":
					if page == "" {
						return nil, "secret", nil
					}
					if page == "secret" {
						return nil, "second", nil
					}
				}
				return []feishu.Entry{{DocumentID: "doc"}}, "secret", nil
			}
			h.ReadDocument = func(context.Context, store.Scope, string) (feishu.Document, error) {
				read++
				return feishu.Document{}, failure
			}
			err := h.Read(ctx, store.Scope{}, feishu.Input{FolderToken: "folder"}, func(source.Material) error {
				t.Fatal("unexpected delivery")
				return nil
			})
			require.Error(t, err)
			require.NotContains(t, err.Error(), "secret")
			if stage == "revision changed" {
				require.Equal(t, 1, read)
			} else {
				require.Zero(t, read)
			}
			switch stage {
			case "cycle":
				require.Equal(t, 3, listed)
			case "cancel", "cancel empty page":
				require.ErrorIs(t, err, context.Canceled)
			default:
				require.ErrorIs(t, err, failure)
			}
			if stage != "cycle" {
				require.Equal(t, 1, listed)
			}
		})
	}
}

func TestAttachmentFailure(t *testing.T) {
	stop := errors.New("stop")
	downloadErr := errors.New("https://private?secret=download")
	closeErr := errors.New("secret close")
	for _, tc := range []struct {
		stage                     string
		want                      error
		opens, closes, deliveries int
	}{
		{"body rejected", stop, 0, 0, 1},
		{"cancel after body", context.Canceled, 0, 0, 1},
		{"second download", downloadErr, 2, 1, 2},
		{"nil stream", nil, 1, 0, 1},
		{"invalid file", nil, 1, 1, 1},
		{"cancel", context.Canceled, 1, 1, 1},
		{"select", stop, 1, 1, 1},
		{"read", downloadErr, 1, 1, 1},
		{"close", closeErr, 1, 1, 2},
		{"yield and close", stop, 1, 1, 2},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opens, closes, deliveries := 0, 0, 0
			open := func(context.Context, store.Scope) (source.FileInfo, io.ReadCloser, error) {
				opens++
				require.LessOrEqual(t, opens, tc.opens)
				info := source.FileInfo{Filename: "a.pdf"}
				data := strings.NewReader("original")
				body := &stream{data, func() error {
					closes++
					if tc.stage == "select" || tc.stage == "cancel" {
						require.Zero(t, data.Size()-int64(data.Len()))
					}
					if tc.stage == "close" || tc.stage == "yield and close" {
						return closeErr
					}
					return nil
				}}
				switch tc.stage {
				case "second download":
					if opens == 2 {
						return source.FileInfo{}, nil, downloadErr
					}
				case "nil stream":
					return info, (*stream)(nil), nil
				case "invalid file":
					info.Filename = "../file"
				case "cancel":
					cancel()
				case "read":
					body.Reader = iotest.ErrReader(downloadErr)
				}
				return info, body, nil
			}
			h := handlerFor(feishu.Document{Title: "Doc", Markdown: "body", Attachments: []feishu.OpenFile{open, open, open}})
			h.ListFolder = func(_ context.Context, _ store.Scope, _, page string) ([]feishu.Entry, string, error) {
				require.Empty(t, page)
				return []feishu.Entry{{DocumentID: "doc"}}, "next", nil
			}
			h.Select = func(_ context.Context, _ store.Scope, info source.FileInfo) (string, error) {
				if tc.stage == "select" && info.Filename == "a.pdf" {
					return "", stop
				}
				return "parser", nil
			}
			err := h.Read(ctx, store.Scope{}, feishu.Input{FolderToken: "folder"}, func(source.Material) error {
				deliveries++
				if tc.stage == "cancel after body" {
					cancel()
				}
				if tc.stage == "body rejected" || (tc.stage == "yield and close" && deliveries == 2) {
					return stop
				}
				return nil
			})
			require.Error(t, err)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
			}
			if tc.stage == "yield and close" {
				require.ErrorIs(t, err, closeErr)
			}
			require.NotContains(t, err.Error(), "secret")
			require.Equal(t, tc.opens, opens)
			require.Equal(t, tc.closes, closes)
			require.Equal(t, tc.deliveries, deliveries)
		})
	}
}
