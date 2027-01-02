package cooldoc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	native "github.com/aqcool/cool-doc-go"
)

func ExampleNew() {
	var parser extractor.Parser = cooldoc.New()
	doc, err := parser.Parse(context.Background(), extractor.Input{
		Filename: "notes.md",
		Reader:   strings.NewReader("# Meeting notes"),
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(doc.Blocks[0].Text)
	// Output: Meeting notes
}

func TestSupportedFormats(t *testing.T) {
	p := cooldoc.New()
	formats := p.SupportedFormats()
	want := native.SupportedFormats()
	for i, ext := range want {
		want[i] = "." + ext
	}
	if !slices.Equal(formats, want) {
		t.Fatalf("unexpected formats: %v", formats)
	}
	formats[0] = ".changed"
	if !slices.Equal(p.SupportedFormats(), want) {
		t.Fatal("modifying the returned slice changed the supported formats")
	}
}

func TestParsePDFUnsupported(t *testing.T) {
	p := cooldoc.New()
	if extractor.Supports(p, ".pdf") {
		t.Fatal("CoolDoc no longer handles PDF")
	}
	_, err := p.Parse(t.Context(), extractor.Input{Filename: "file.pdf", Reader: strings.NewReader("%PDF-1.7")})
	if err == nil {
		t.Fatal("expected PDF to be rejected")
	}
}

func TestParseImageLimit(t *testing.T) {
	p := cooldoc.New(cooldoc.WithParseOptions(cooldoc.ParseOptions{MaxImageBytes: 1}))
	doc, err := p.Parse(t.Context(), extractor.Input{
		Filename: "drawing.svg",
		Reader:   strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"><text>图纸</text></svg>`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Text != "图纸" {
		t.Fatalf("expected text without the oversized image, got %+v", doc.Blocks)
	}
}

func TestParseImage(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 5, 3))); err != nil {
		t.Fatal(err)
	}
	p := cooldoc.New()
	doc, err := p.Parse(t.Context(), extractor.Input{
		Filename: "scan.PNG",
		Reader:   bytes.NewReader(buf.Bytes()),
		SaveAsset: func(ctx context.Context, name string, r io.Reader) (string, error) {
			data, err := io.ReadAll(r)
			if name != "images/1.png" || !bytes.Equal(data, buf.Bytes()) {
				t.Fatalf("unexpected saved image %q", name)
			}
			return "s3://archive/" + name, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 1 || doc.Pages[0].Width != 5 || doc.Pages[0].Height != 3 {
		t.Fatalf("unexpected image dimensions: %+v", doc.Pages)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Type != extractor.BlockImage ||
		doc.Blocks[0].URI != "s3://archive/images/1.png" || doc.Blocks[0].Text != "" {
		t.Fatalf("expected a single image without text, got %+v", doc.Blocks)
	}
	regions := doc.Blocks[0].Locations
	if len(regions) != 1 || regions[0].Page != 1 || regions[0].Box == nil ||
		*regions[0].Box != [4]float32{0, 0, 1, 1} {
		t.Fatalf("expected a full-page image, got %+v", regions)
	}
}

func TestConvertLayout(t *testing.T) {
	confidence := float32(0)
	src := &native.Document{
		Pages: []native.Page{{Name: "Sheet1", Width: 100, Height: 200, Rotation: 90}, {}},
		Blocks: []native.Block{
			{ID: "a", Type: native.BlockTable, Table: &native.Table{
				Rows: [][]string{{"001", ""}}, HeaderRows: 1, Merges: [][4]int{{0, 0, 1, 2}},
			}, Regions: []native.Region{{Page: 1, Range: "A1:B1", Box: &[4]float32{0, 0, 1, 1}}}},
			{ID: "b", Type: native.BlockTable, ContinuedFrom: "a", Confidence: &confidence},
			{ID: "c", Type: native.BlockCaption, Text: "表一", TargetID: "a", Level: 1},
			{ID: "d", Type: native.BlockImage, URI: "https://example.org/a.png"},
		},
	}
	doc, err := cooldoc.Convert(t.Context(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 2 || doc.Pages[0] != (extractor.Page{Name: "Sheet1", Width: 100, Height: 200, Rotation: 90}) || doc.Pages[1] != (extractor.Page{}) {
		t.Fatalf("pages changed: %+v", doc.Pages)
	}
	if len(doc.Blocks) != 4 || doc.Blocks[0].ID != "a" || doc.Blocks[0].Table == nil ||
		!reflect.DeepEqual(doc.Blocks[0].Locations, []location.Span{{Page: 1, Range: "A1:B1", Box: &[4]float32{0, 0, 1, 1}}}) {
		t.Fatalf("block layout changed: %+v", doc.Blocks)
	}
	if doc.Blocks[1].ContinuedFrom != "a" || doc.Blocks[1].Confidence == nil || *doc.Blocks[1].Confidence != 0 ||
		doc.Blocks[2].TargetID != "a" || doc.Blocks[3].URI != "https://example.org/a.png" {
		t.Fatalf("block relations changed: %+v", doc.Blocks)
	}
	raw, err := json.Marshal(doc)
	if err != nil || bytes.Contains(raw, []byte(`"regions"`)) || !bytes.Contains(raw, []byte(`"locations"`)) {
		t.Fatalf("unexpected layout JSON: %s, %v", raw, err)
	}
}

func TestConvertInlineAssets(t *testing.T) {
	const data = "data:image/png;base64,YQ=="
	src := &native.Document{Blocks: []native.Block{
		{ID: "a", Type: native.BlockImage, URI: data},
		{ID: "b", Type: native.BlockChart, URI: data},
	}}
	doc, err := cooldoc.Convert(t.Context(), src, nil)
	if err != nil || len(doc.Blocks) != 2 || doc.Blocks[0].URI != "" || src.Blocks[0].URI != data {
		t.Fatalf("without saver: %+v, %v", doc, err)
	}
	calls := 0
	save := func(context.Context, string, io.Reader) (string, error) {
		calls++
		return "saved", nil
	}
	doc, err = cooldoc.Convert(t.Context(), src, save)
	if err != nil || calls != 1 || doc.Blocks[0].URI != "saved" || doc.Blocks[1].URI != "saved" {
		t.Fatalf("reused asset: %+v, %v, calls=%d", doc, err, calls)
	}
	fail := func(context.Context, string, io.Reader) (string, error) { return "", io.ErrClosedPipe }
	if _, err := cooldoc.Convert(t.Context(), src, fail); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("save error: %v", err)
	}
}

func TestParseBoundaries(t *testing.T) {
	p := cooldoc.New(cooldoc.WithParseOptions(cooldoc.ParseOptions{MaxFileBytes: 4}))
	in := extractor.Input{Filename: "file.txt", Reader: strings.NewReader("abcd")}
	if _, err := p.Parse(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	r := strings.NewReader("abcdefgh")
	in.Reader = r
	if _, err := p.Parse(t.Context(), in); err == nil || r.Len() != 3 {
		t.Fatalf("unknown size: unread=%d, err=%v", r.Len(), err)
	}
	in.Size = 8
	if _, err := p.Parse(t.Context(), in); err == nil || r.Len() != 3 {
		t.Fatalf("known size: unread=%d, err=%v", r.Len(), err)
	}
	in = extractor.Input{Filename: "file.txt", Reader: iotest.ErrReader(io.ErrUnexpectedEOF)}
	if _, err := p.Parse(t.Context(), in); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read error: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Parse(ctx, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
