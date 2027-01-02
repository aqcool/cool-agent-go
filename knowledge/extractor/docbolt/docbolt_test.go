package docbolt_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/docbolt"
)

func TestOCRAndConvert(t *testing.T) {
	var img bytes.Buffer
	require.NoError(t, png.Encode(&img, image.NewGray(image.Rect(0, 0, 100, 200))))
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/ocr/raw", r.URL.Path)
		assert.Equal(t, "1", r.URL.Query().Get("words"))
		assert.Empty(t, r.URL.Query().Get("as_blocks"))
		data, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, img.Bytes(), data)
		fmt.Fprint(w, `{"results":[{"text":"后","confidence":0,"bounding_box":[[10,20],[40,15],[45,50],[11,49]],"words":[{"text":"后","confidence":0.8}]},{"text":"先"}],"reading_order":[1,0]}`)
	}))
	defer s.Close()
	c := docbolt.New(docbolt.WithEndpoint(s.URL + "/api/"))
	require.True(t, extractor.Supports(c, ".png"))
	page, err := c.Recognize(context.Background(), bytes.NewReader(img.Bytes()), docbolt.Options{Words: true})
	require.NoError(t, err)
	require.Equal(t, "后", page.Results[0].Words[0].Text)
	require.Equal(t, float32(45), page.Results[0].Box[2][0])
	doc, err := docbolt.Convert([]docbolt.Page{*page})
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 2)
	require.Equal(t, "先", doc.Blocks[0].Text)
	require.Equal(t, float32(0), *doc.Blocks[1].Confidence)
	require.Equal(t, [4]float32{.1, .075, .45, .25}, *doc.Blocks[1].Locations[0].Box)
}

func TestParsePDF(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/ocr/pdf", r.URL.Path)
		assert.Equal(t, "application/pdf", r.Header.Get("Content-Type"))
		assert.Equal(t, "auto", r.URL.Query().Get("mode"))
		assert.Equal(t, "1", r.URL.Query().Get("as_blocks"))
		assert.Equal(t, "true", r.URL.Query().Get("tables"))
		assert.Empty(t, r.URL.Query().Get("route_table"))
		fmt.Fprint(w, `{"pages":[
          {"page":1,"width":100,"height":100,"orientation_deg":90,
           "results":[{"layout_id":0,"text":"重复"},{"layout_id":1,"text":"旧表格"}],
           "layout":[{"id":0,"class":"doc_title"},{"id":1,"class":"table"},{"id":2,"class":"seal","bounding_box":[[20,20],[30,30]]},{"id":3,"class":"display_formula"}],
           "blocks":[{"layout_id":0,"class":"doc_title","content":"标题","bounding_box":[[1,2],[10,5]]},{"layout_id":1,"class":"table","content":"旧表格","bounding_box":[[1,60],[10,90]]}],
           "tables":[{"layout_id":1,"html":"<table>001</table>"}],
           "formulas":[{"layout_id":3,"latex":"x=2"}]},
          {"page":2,"results":[]},
          {"page":3,"results":[{"text":"正文","layout_id":0}]}]}`)
	}))
	defer s.Close()
	on := true
	c := docbolt.New(docbolt.WithEndpoint(s.URL), docbolt.WithParseOptions(docbolt.ParseOptions{
		Options: docbolt.Options{Tables: &on, RouteTable: "image-only"},
	}))
	doc, err := c.Parse(context.Background(), extractor.Input{Filename: "a.PDF", Reader: strings.NewReader("%PDF-")})
	require.NoError(t, err)
	require.Len(t, doc.Pages, 3)
	require.Equal(t, 90, doc.Pages[0].Rotation)
	require.Len(t, doc.Blocks, 5)
	require.Equal(t, extractor.BlockTitle, doc.Blocks[0].Type)
	require.Equal(t, extractor.BlockSeal, doc.Blocks[1].Type)
	require.Equal(t, "<table>001</table>", doc.Blocks[2].Table.HTML)
	require.Empty(t, doc.Blocks[2].Text)
	require.Equal(t, "x=2", doc.Blocks[3].Text)
	require.Equal(t, "5", doc.Blocks[4].ID)
	require.Equal(t, 3, doc.Blocks[4].Locations[0].Page)
}

func TestNativeMethods(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health/ready":
			w.WriteHeader(503)
		case "/capabilities":
			fmt.Fprint(w, `{"backend":"gpu"}`)
		case "/ocr/pixels":
			assert.Equal(t, "3", r.URL.Query().Get("channels"))
			fmt.Fprint(w, `{"results":[]}`)
		case "/ocr/batch":
			b, _ := io.ReadAll(r.Body)
			assert.JSONEq(t, `{"images":["YQ==","Yg=="]}`, string(b))
			fmt.Fprint(w, `{"batch_results":[{"results":[]},null],"errors":[null,"decode_failed"]}`)
		case "/ocr/markdown", "/ocr/pdf":
			fmt.Fprint(w, "# 标题")
		case "/infer":
			var request map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			assert.Equal(t, "formula", request["modality"])
			fmt.Fprint(w, `{"latex":"x"}`)
		case "/ocr":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"code":"BAD_IMAGE","message":"bad image"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	c := docbolt.New(docbolt.WithEndpoint(s.URL))
	ctx := context.Background()
	ready, err := c.Ready(ctx)
	require.NoError(t, err)
	require.False(t, ready)
	caps, err := c.Capabilities(ctx)
	require.NoError(t, err)
	require.JSONEq(t, `{"backend":"gpu"}`, string(caps))
	p, err := c.RecognizePixels(ctx, strings.NewReader("abc"), 1, 1, 3, docbolt.Options{})
	require.NoError(t, err)
	require.Equal(t, 1, p.Height)
	batch, err := c.RecognizeBatch(ctx, [][]byte{{'a'}, {'b'}}, docbolt.Options{})
	require.NoError(t, err)
	require.Nil(t, batch.Results[1])
	require.Equal(t, "decode_failed", *batch.Errors[1])
	md, err := c.Markdown(ctx, strings.NewReader("a"), docbolt.Options{})
	require.NoError(t, err)
	pdf, err := c.RecognizePDF(ctx, strings.NewReader("a"), docbolt.PDFOptions{Markdown: true})
	require.NoError(t, err)
	require.Equal(t, md, pdf.Markdown)
	raw, err := c.InferRegion(ctx, []byte("a"), "formula", "default")
	require.NoError(t, err)
	require.JSONEq(t, `{"latex":"x"}`, string(raw))
	_, err = c.RecognizeBase64(ctx, "YQ==", docbolt.Options{})
	var e *docbolt.Error
	require.ErrorAs(t, err, &e)
	require.Equal(t, "BAD_IMAGE", e.Code)
}

func TestStream(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/ocr/stream", r.URL.Path)
		_, _ = io.Copy(w, r.Body)
	}))
	defer s.Close()
	c := docbolt.New(docbolt.WithEndpoint(s.URL))
	ctx := context.Background()
	const events = `{"event":"meta","pages":2}
{"event":"page","page_index":1,"results":[{"text":"二"}]}
{"event":"page","page_index":0,"results":[{"text":"一"}]}
`
	var pages []docbolt.Page
	err := c.Stream(ctx, strings.NewReader(events+`{"event":"end","pages":2}`), docbolt.PDFOptions{}, func(e docbolt.Event) error {
		if e.Event == "page" {
			pages = append(pages, e.Page)
		}
		return nil
	})
	require.NoError(t, err)
	doc, err := docbolt.Convert(pages)
	require.NoError(t, err)
	require.Equal(t, "一", doc.Blocks[0].Text)
	for _, body := range []string{events, events + `{"event":"end","pages":3}`, `{"event":"page_error","page_index":0}{"event":"end","pages":1,"failed":1}`} {
		require.Error(t, c.Stream(ctx, strings.NewReader(body), docbolt.PDFOptions{}, func(docbolt.Event) error { return nil }))
	}
	stop := errors.New("stop")
	require.ErrorIs(t, c.Stream(ctx, strings.NewReader(events), docbolt.PDFOptions{}, func(docbolt.Event) error { return stop }), stop)
}

func TestNativeInputOwnershipAndProbes(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health", "/health/live", "/health/ready":
			fmt.Fprint(w, "ok")
		case "/metrics":
			fmt.Fprint(w, "metric 1")
		case "/profile":
			fmt.Fprint(w, `{"cpu":true}`)
		case "/ocr/pdf":
			fmt.Fprint(w, `{"pages":[{"page":1,"results":[]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	c := docbolt.New(docbolt.WithEndpoint(s.URL), docbolt.WithHTTPClient(s.Client()), docbolt.WithTimeout(0))
	f, err := os.CreateTemp(t.TempDir(), "*.pdf")
	require.NoError(t, err)
	defer f.Close()
	ctx := context.Background()
	_, err = c.Parse(ctx, extractor.Input{Reader: f, ContentType: "application/pdf"})
	require.NoError(t, err)
	_, err = f.Stat()
	require.NoError(t, err)
	require.NoError(t, c.Health(ctx))
	require.NoError(t, c.Live(ctx))
	ok, err := c.Ready(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	metrics, err := c.Metrics(ctx)
	require.NoError(t, err)
	require.Equal(t, "metric 1", metrics)
	profile, err := c.Profile(ctx)
	require.NoError(t, err)
	require.JSONEq(t, `{"cpu":true}`, string(profile))
}

func TestParseOptionsAreSeparateFromNativeOCR(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/ocr/raw", r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		q := r.URL.Query()
		if string(raw) == "layout" {
			assert.Equal(t, "1", q.Get("layout"))
			assert.Equal(t, "false", q.Get("text"))
			assert.Equal(t, "false", q.Get("tables"))
			assert.Equal(t, "image-only", q.Get("route_table"))
			assert.Empty(t, q.Get("as_blocks"))
			assert.Empty(t, q.Get("mode"))
		} else {
			assert.Equal(t, "words=1", q.Encode())
		}
		fmt.Fprint(w, `{"results":[],"layout":[{"id":0,"class":"image"}]}`)
	}))
	defer s.Close()
	off := false
	client := docbolt.New(docbolt.WithEndpoint(s.URL), docbolt.WithParseOptions(docbolt.ParseOptions{
		Options: docbolt.Options{Text: &off, Tables: &off, RouteTable: "image-only"},
		Mode:    "auto",
	}))
	ctx := context.Background()
	doc, err := client.Parse(ctx, extractor.Input{Filename: "image.png", Reader: strings.NewReader("layout")})
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 1)
	require.Equal(t, extractor.BlockImage, doc.Blocks[0].Type)
	_, err = client.Recognize(ctx, strings.NewReader("ocr"), docbolt.Options{Words: true})
	require.NoError(t, err)
}

func TestConvertUncoveredLinesAndRegions(t *testing.T) {
	const raw = `{"results":[
        {"layout_id":1,"text":"乙"},{"layout_id":1,"text":"甲"},
        {"layout_id":2,"text":"表头"},{"layout_id":2,"text":"表内数据"},
        {"text":"未分区"}],
        "reading_order":[1,0,2,3],
        "layout":[{"id":1,"class":"text"},{"id":2,"class":"table"},{"id":3,"class":"seal"}],
        "tables":[{"layout_id":2,"html":"<table>表格</table>"}],
        "formulas":[{"layout_id":4,"latex":"y=x"}]}`
	var p docbolt.Page
	require.NoError(t, json.Unmarshal([]byte(raw), &p))
	doc, err := docbolt.Convert([]docbolt.Page{p})
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 6)
	require.Equal(t, "甲", doc.Blocks[0].Text)
	require.Equal(t, "乙", doc.Blocks[1].Text)
	require.Equal(t, "<table>表格</table>", doc.Blocks[2].Table.HTML)
	require.Equal(t, "未分区", doc.Blocks[3].Text)
	require.Equal(t, extractor.BlockSeal, doc.Blocks[4].Type)
	require.Equal(t, "y=x", doc.Blocks[5].Text)
}

func TestConvertRepeatedStructuredRegions(t *testing.T) {
	page := docbolt.Page{
		Blocks: []docbolt.Block{
			{LayoutID: 0, Class: "table", Content: "A"},
			{LayoutID: 0, Class: "table", Content: "B"},
			{LayoutID: 1, Class: "display_formula", Content: "x"},
			{LayoutID: 1, Class: "display_formula", Content: "y"},
			{LayoutID: 2, Class: "text", Content: "第一段"},
			{LayoutID: 2, Class: "text", Content: "第二段"},
		},
		Tables:   []docbolt.Region{{LayoutID: 0, HTML: "<table>AB</table>"}},
		Formulas: []docbolt.Region{{LayoutID: 1, LaTeX: "x=y"}},
	}
	doc, err := docbolt.Convert([]docbolt.Page{page})
	require.NoError(t, err)
	require.Len(t, doc.Blocks, 4)
	require.Equal(t, "<table>AB</table>", doc.Blocks[0].Table.HTML)
	require.Equal(t, "x=y", doc.Blocks[1].Text)
	require.Equal(t, "第一段", doc.Blocks[2].Text)
	require.Equal(t, "第二段", doc.Blocks[3].Text)
}

func TestConvertMixedReadingOrder(t *testing.T) {
	const raw = `{"width":100,"height":100,
		"blocks":[
			{"layout_id":1,"class":"text","content":"第一段","bounding_box":[[1,30],[10,40]]},
			{"layout_id":2,"class":"text","content":"第二段","bounding_box":[[1,90],[10,99]]}],
		"results":[
			{"layout_id":3,"text":"中间","bounding_box":[[1,60],[10,70]]},
			{"text":"开头","bounding_box":[[1,1],[10,10]]},
			{"layout_id":1,"text":"重复"},
			{"text":"下一栏","bounding_box":[[50,5],[60,20]]}],
		"reading_order":[1,2,0,3]}`
	var page docbolt.Page
	require.NoError(t, json.Unmarshal([]byte(raw), &page))
	doc, err := docbolt.Convert([]docbolt.Page{page})
	require.NoError(t, err)
	var text []string
	for _, b := range doc.Blocks {
		text = append(text, b.Text)
	}
	require.Equal(t, []string{"开头", "第一段", "中间", "下一栏", "第二段"}, text)
}
