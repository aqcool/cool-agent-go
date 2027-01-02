package mineru_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/mineru"
)

func archive(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, value := range map[string]string{"structured_content.json": content, "images/a b.png": "pixels", "markdown.md": "忽略"} {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = io.WriteString(f, value)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func TestTasksParse(t *testing.T) {
	data := archive(t, `{"extensions":{"docvortex_layout":{"pages":[{"page_idx":0,"width_pt":500,"height_pt":720}]}},
    "pages":[
        {"page_idx":0,"blocks":[
            {"type":"paragraph_title","level":2,"content":"档案卷","bbox":[0,0,1,0.1]},
            {"type":"table","content":"<table>01</table>","image_source":"images/a%20b.png","captions":[{"content":"表一"}],"footnotes":[{"content":"备注"}]},
            {"type":"footer","content":"页脚"}]},
        {"page_idx":1,"blocks":[
            {"type":"header","content":"页眉"},
            {"type":"table","content":"<table>02</table>","continues_prev":true},
            {"type":"equation","content":"x=1"}]},
        {"page_idx":2,"blocks":[]}]}`)
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/original":
			assert.Equal(t, "PUT", r.Method)
			assert.Equal(t, "signed", r.Header.Get("X-Sign"))
			assert.Equal(t, int64(3), r.ContentLength)
			b, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Equal(t, "pdf", string(b))
		case "/result":
			w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer storage.Close()
	polls := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer key", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/api/v1/tasks":
			b, _ := io.ReadAll(r.Body)
			assert.JSONEq(t, `{"files":[{"file_name":"test.pdf","bytes":3}],"ocr_mode":"auto","tier":"standard"}`, string(b))
			w.WriteHeader(202)
			fmt.Fprintf(w, `{"task_id":"j","files":[{"file_id":"f","status":"waiting-file","upload":{"url":"%s/original","headers":{"X-Sign":"signed"}}}]}`, storage.URL)
		case "/api/v1/tasks/j":
			polls++
			if polls == 1 {
				fmt.Fprint(w, `{"task_id":"j","status":"running"}`)
				return
			}
			fmt.Fprintf(w, `{"task_id":"j","status":"completed","files":[{"file_id":"f","status":"completed","result_url":"http://%s/api/v1/files/f/content"}]}`, r.Host)
		case "/api/v1/files/f/content":
			http.Redirect(w, r, storage.URL+"/result", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	save := func(ctx context.Context, name string, r io.Reader) (string, error) {
		require.Equal(t, "images/a b.png", name)
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, "pixels", string(b))
		return "s3://demo/img.png", nil
	}
	c := mineru.New(mineru.WithEndpoint(api.URL+"/api/"), mineru.WithAPIKey("key"), mineru.WithPollInterval(time.Millisecond),
		mineru.WithParseOptions(mineru.ParseOptions{OCRMode: "auto", Tier: "standard"}))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	doc, err := c.Parse(ctx, extractor.Input{Filename: "path/test.pdf", SaveAsset: save, Reader: io.NopCloser(strings.NewReader("pdf"))})
	require.NoError(t, err)
	require.Len(t, doc.Pages, 3)
	require.Equal(t, float64(720), doc.Pages[0].Height)
	require.Len(t, doc.Blocks, 8)
	require.Equal(t, 2, doc.Blocks[0].Level)
	require.Equal(t, [4]float32{0, 0, 1, .1}, *doc.Blocks[0].Locations[0].Box)
	require.Equal(t, "<table>01</table>", doc.Blocks[1].Table.HTML)
	require.Equal(t, "s3://demo/img.png", doc.Blocks[1].URI)
	require.Equal(t, doc.Blocks[1].ID, doc.Blocks[2].TargetID)
	require.Equal(t, doc.Blocks[1].ID, doc.Blocks[3].TargetID)
	require.Equal(t, doc.Blocks[1].ID, doc.Blocks[6].ContinuedFrom)
	require.Equal(t, extractor.BlockFormula, doc.Blocks[7].Type)
}

func TestFileParse(t *testing.T) {
	data := archive(t, `{"pages":[{"page_idx":2,"blocks":[{"type":"image","image_source":"images/a.png"}]}]}`)
	for _, async := range []bool{true, false} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/file_parse":
				f, h, err := r.FormFile("file")
				if !assert.NoError(t, err) {
					return
				}
				defer f.Close()
				assert.Equal(t, "a.pdf", h.Filename)
				b, _ := io.ReadAll(f)
				assert.Equal(t, "source", string(b))
				assert.Equal(t, "3", r.FormValue("page_range"))
				if async {
					w.WriteHeader(202)
					fmt.Fprint(w, `{"request_id":"req","status":"running"}`)
					return
				}
				w.Write(data)
			case "/v1/file_parse/req":
				fmt.Fprint(w, `{"request_id":"req","status":"completed"}`)
			case "/v1/file_parse/req/result":
				w.Write(data)
			default:
				http.NotFound(w, r)
			}
		}))
		defer s.Close()
		c := mineru.New(mineru.WithEndpoint(s.URL), mineru.WithFileParse(), mineru.WithPollInterval(time.Millisecond), mineru.WithParseOptions(mineru.ParseOptions{PageRange: "3"}))
		doc, err := c.Parse(context.Background(), extractor.Input{Filename: "a.pdf", Reader: strings.NewReader("source")})
		require.NoError(t, err)
		require.Len(t, doc.Pages, 3)
		require.Empty(t, doc.Blocks[0].URI)
		require.Equal(t, 3, doc.Blocks[0].Locations[0].Page)
	}
}

func TestNativeTaskStates(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			fmt.Fprint(w, `{"task_id":"a","files":[{"file_id":"1","status":"pending"}]}`)
		case "/v1/tasks/a":
			fmt.Fprint(w, `{"task_id":"a","status":"failed","files":[{"file_id":"1","status":"failed","error":{"code":"bad_format","message":"unsupported"}}]}`)
		case "/v1/tasks/b":
			fmt.Fprint(w, `{"task_id":"b","status":"partial","files":[{"file_id":"2","status":"completed","result_url":"https://example.com/result"},{"file_id":"3","status":"failed"}]}`)
		case "/v1/tasks/b/cancel":
			assert.Equal(t, "POST", r.Method)
			fmt.Fprint(w, `{"task_id":"b","status":"canceled"}`)
		case "/v1/tasks/wait":
			fmt.Fprint(w, `{"task_id":"wait","status":"pending"}`)
		default:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"code":"invalid_request","message":"bad input","param":"tier"}}`)
		}
	}))
	defer s.Close()
	ctx := context.Background()
	c := mineru.New(mineru.WithEndpoint(s.URL))
	_, err := c.Parse(ctx, extractor.Input{Filename: "test.pdf", Reader: strings.NewReader("pdf")})
	var e *mineru.Error
	require.ErrorAs(t, err, &e)
	require.Equal(t, "bad_format", e.Code)
	task, err := c.WaitTask(ctx, "b")
	require.NoError(t, err)
	require.Equal(t, mineru.StatusPartial, task.Status)
	require.Equal(t, "https://example.com/result", task.Files[0].ResultURL)
	task, err = c.CancelTask(ctx, "b")
	require.NoError(t, err)
	require.Equal(t, mineru.StatusCanceled, task.Status)
	_, err = c.GetTask(ctx, "bad")
	require.ErrorAs(t, err, &e)
	require.Equal(t, "tier", e.Param)
	deadline, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_, err = c.WaitTask(deadline, "wait")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestConvertArchiveErrors(t *testing.T) {
	for _, content := range []string{`{}`, `{"pages":[{"page_idx":-2}]}`, `{"pages":[{"page_idx":0,"blocks":[{"type":"image","image_source":"images/../a"}]}]}`, `{"pages":[{"page_idx":0,"blocks":[{"type":"image","image_source":"data:image/png;base64,YQ=="}]}]}`} {
		b := archive(t, content)
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err)
		_, err = mineru.Convert(context.Background(), z, func(_ context.Context, name string, r io.Reader) (string, error) {
			require.Equal(t, "images/1.png", name)
			return "", errors.New("save failed")
		}, mineru.Limits{})
		require.Error(t, err)
		if strings.Contains(content, "base64") {
			require.ErrorContains(t, err, "save failed")
		}
	}
}

func TestNativeResources(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health", "/v1/models", "/v1/models/test", "/v1/tiers", "/v1/usage", "/v1/files/f":
			fmt.Fprintf(w, `{"path":%q}`, r.URL.Path)
		case "/v1/files/f/content":
			fmt.Fprint(w, "raw content")
		case "/upload":
			assert.Equal(t, "PUT", r.Method)
			assert.Equal(t, int64(3), r.ContentLength)
			b, _ := io.ReadAll(r.Body)
			assert.Equal(t, "abc", string(b))
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	c := mineru.New(mineru.WithEndpoint(s.URL), mineru.WithHTTPClient(s.Client()))
	ctx := context.Background()
	routes := map[string]func(context.Context) (json.RawMessage, error){
		"health": c.Health, "models": c.Models, "tiers": c.Tiers, "usage": c.Usage,
	}
	for name, get := range routes {
		raw, err := get(ctx)
		require.NoError(t, err)
		require.Contains(t, string(raw), "/v1/"+name)
	}
	_, err := c.Model(ctx, "test")
	require.NoError(t, err)
	_, err = c.FileInfo(ctx, "f")
	require.NoError(t, err)
	body, err := c.FileContent(ctx, "f")
	require.NoError(t, err)
	defer body.Close()
	b, err := io.ReadAll(body)
	require.NoError(t, err)
	require.Equal(t, "raw content", string(b))
	require.NoError(t, c.Upload(ctx, mineru.UploadLink{URL: s.URL + "/upload"}, strings.NewReader("abc")))
	_, err = c.Download(ctx, "file:///tmp/invalid")
	require.Error(t, err)
}

func TestAssetsBelongToEachInput(t *testing.T) {
	data := archive(t, `{"pages":[{"page_idx":0,"blocks":[
        {"type":"image","image_source":"images/a%20b.png"},
        {"type":"image","image_source":"images/a%20b.png"}]}]}`)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write(data)
	}))
	t.Cleanup(s.Close)
	client := mineru.New(mineru.WithEndpoint(s.URL), mineru.WithFileParse())
	for _, name := range []string{"first", "second"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			in := extractor.Input{
				Filename: name + ".pdf",
				Reader:   strings.NewReader("pdf"),
				SaveAsset: func(_ context.Context, path string, r io.Reader) (string, error) {
					calls++
					_, err := io.Copy(io.Discard, r)
					return name + "/" + path, err
				},
			}
			doc, err := client.Parse(context.Background(), in)
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			require.Len(t, doc.Blocks, 2)
			for _, b := range doc.Blocks {
				require.Equal(t, name+"/images/a b.png", b.URI)
			}
		})
	}
	t.Run("skipped", func(t *testing.T) {
		t.Parallel()
		doc, err := client.Parse(context.Background(), extractor.Input{Filename: "third.pdf", Reader: strings.NewReader("pdf")})
		require.NoError(t, err)
		require.Empty(t, doc.Blocks[0].URI)
	})
}

func TestConversionLimits(t *testing.T) {
	const content = `{"pages":[{"page_idx":2,"blocks":[{"type":"image","image_source":"images/a%20b.png"}]}]}`
	data := archive(t, content)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	save := func(_ context.Context, name string, r io.Reader) (string, error) {
		_, err := io.Copy(io.Discard, r)
		return name, err
	}
	ctx := context.Background()
	_, err = mineru.Convert(ctx, z, save, mineru.Limits{MaxPages: 3, MaxContentBytes: int64(len(content)), MaxImageBytes: 6})
	require.NoError(t, err)
	_, err = mineru.Convert(ctx, z, save, mineru.Limits{MaxContentBytes: int64(len(content)) - 1})
	require.ErrorContains(t, err, "structured content exceeds")
	_, err = mineru.Convert(ctx, z, save, mineru.Limits{MaxImageBytes: 5})
	require.ErrorContains(t, err, "exceeds 5 bytes")
	inline := archive(t, `{"pages":[{"page_idx":0,"blocks":[{"type":"image","image_source":"data:image/png;base64,YWI="}]}]}`)
	inlineZIP, err := zip.NewReader(bytes.NewReader(inline), int64(len(inline)))
	require.NoError(t, err)
	_, err = mineru.Convert(ctx, inlineZIP, save, mineru.Limits{MaxImageBytes: 1})
	require.ErrorContains(t, err, "inline image exceeds")

	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write(data)
	}))
	defer s.Close()
	client := mineru.New(mineru.WithEndpoint(s.URL), mineru.WithFileParse(), mineru.WithLimits(mineru.Limits{MaxPages: 2}))
	_, err = client.Parse(ctx, extractor.Input{Filename: "a.pdf", Reader: strings.NewReader("pdf")})
	require.ErrorContains(t, err, "max pages 2")
}

func TestParseMissingUploadLink(t *testing.T) {
	for _, upload := range []string{`null`, `{"url":""}`} {
		t.Run(upload, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("unexpected poll: %s", r.URL.Path)
					http.Error(w, "unexpected poll", http.StatusBadRequest)
					return
				}
				fmt.Fprintf(w, `{"task_id":"a","files":[{"file_id":"1","status":"waiting-file","upload":%s}]}`, upload)
			}))
			defer s.Close()
			client := mineru.New(mineru.WithEndpoint(s.URL))
			_, err := client.Parse(context.Background(), extractor.Input{Filename: "a.pdf", Reader: strings.NewReader("pdf")})
			require.ErrorContains(t, err, "missing upload URL")
		})
	}
}

func TestConvertChecksPagesBeforeSavingImages(t *testing.T) {
	data := archive(t, `{"pages":[
		{"page_idx":0,"blocks":[{"type":"image","image_source":"images/a%20b.png"}]},
		{"page_idx":0,"blocks":[]}
	]}`)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	_, err = mineru.Convert(context.Background(), z, func(context.Context, string, io.Reader) (string, error) {
		t.Fatal("saved an image before checking all page indices")
		return "", nil
	}, mineru.Limits{})
	require.ErrorContains(t, err, "invalid page index")
}

func TestContentListInputSize(t *testing.T) {
	c := mineru.New(mineru.WithLegacyFileParse("pipeline"))
	for _, size := range []int64{0, 250<<20 + 1} {
		r := io.NewSectionReader(strings.NewReader(""), 0, size)
		_, err := c.Parse(context.Background(), extractor.Input{Reader: r})
		require.ErrorContains(t, err, "invalid input size")
	}
}

func TestContentListProtocols(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		name, content := "doc_content_list.json", `[{"page_idx":1,"type":"text","text":"answer","bbox":[100,200,900,800]}]`
		if hosted {
			name, content = "doc_content_list_v2.json", `[[],[{"type":"text","content":{"text":"answer"},"bbox":[100,200,900,800]}]]`
		}
		f, err := zw.Create(name)
		require.NoError(t, err)
		_, err = io.WriteString(f, content)
		require.NoError(t, err)
		require.NoError(t, zw.Close())
		signed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Empty(t, r.Header.Get("Authorization"))
			if r.Method == "PUT" {
				b, _ := io.ReadAll(r.Body)
				assert.Equal(t, "test", string(b))
				return
			}
			w.Write(buf.Bytes())
		}))
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
			switch r.URL.Path {
			case "/file_parse":
				assert.Equal(t, "pipeline", r.FormValue("backend"))
				file, header, err := r.FormFile("files")
				if !assert.NoError(t, err) {
					return
				}
				defer file.Close()
				assert.Equal(t, "test.pdf", header.Filename)
				b, err := io.ReadAll(file)
				assert.NoError(t, err)
				assert.Equal(t, "test", string(b))
				assert.Equal(t, "true", r.FormValue("return_content_list"))
				w.Write(buf.Bytes())
			case "/api/v4/file-urls/batch":
				fmt.Fprintf(w, `{"data":{"batch_id":"job","file_urls":["%s/upload"]}}`, signed.URL)
			case "/api/v4/extract-results/batch/job":
				fmt.Fprintf(w, `{"data":{"batch_id":"job","extract_result":[{"state":"done","full_zip_url":"%s/document"}]}}`, signed.URL)
			default:
				http.NotFound(w, r)
			}
		}))
		protocol := mineru.WithLegacyFileParse("pipeline")
		if hosted {
			protocol = mineru.WithBatchUpload("pipeline")
		}
		c := mineru.New(mineru.WithEndpoint(srv.URL), mineru.WithAPIKey("secret"), protocol)
		var input io.Reader = strings.NewReader("test")
		if hosted {
			input = io.LimitReader(input, 4)
		}
		doc, err := c.Parse(context.Background(), extractor.Input{Filename: "test.pdf", Reader: input})
		srv.Close()
		signed.Close()
		require.NoError(t, err)
		require.Len(t, doc.Blocks, 1)
		b := doc.Blocks[0]
		assert.Equal(t, "answer", b.Text)
		assert.Equal(t, 2, b.Locations[0].Page)
		assert.NotNil(t, b.Locations[0].Box)
		assert.NotEmpty(t, b.Locations[0].Polygon)
	}
}
