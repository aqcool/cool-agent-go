package ocr_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/ocr"
	pb "github.com/aqcool/cool-agent-go/knowledge/extractor/ocr/internal/pb"
	"google.golang.org/grpc"
)

func TestImageProviders(t *testing.T) {
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing credential")
		}
		switch r.URL.Path {
		case "/ocr":
			io.WriteString(w, `{"result":{"ocrResults":[{"prunedResult":{"overall_ocr_res":{"rec_texts":["Hello"],"rec_polys":[[[1,2],[9,8]]]}}}]}}`)
		case "/layout-parsing":
			io.WriteString(w, `{"result":{"layoutParsingResults":[{"prunedResult":{"parsing_res_list":[{"block_content":"first"}]},"markdown":{"text":"duplicate"}},{"markdown":{"text":"# Title"}}]}}`)
		case "/chat/completions":
			var request struct{ Model string }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			text := `[{"box":[100,200,900,800],"text":"Hello"}]`
			if request.Model == "invalid" {
				text = `[{"box":[-1,2,3,4],"text":"bad"}]`
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	input := func() extractor.Input {
		return extractor.Input{Filename: "x.png", Reader: bytes.NewReader(raw.Bytes())}
	}
	h := ocr.Hunyuan{Client: srv.Client(), Endpoint: srv.URL, Model: "vision", APIKey: "secret"}
	p := ocr.Paddle{Client: srv.Client(), Endpoint: srv.URL, SelfHosted: true, Token: "secret"}
	for _, parser := range []extractor.Parser{h, p} {
		doc, err := parser.Parse(context.Background(), input())
		if err != nil {
			t.Fatal(err)
		}
		b := doc.Blocks[0]
		if b.ID != "1" || b.Text != "Hello" || b.Regions[0].Page != 1 {
			t.Fatal(b)
		}
		loc := b.Metadata["layout"].(map[string]any)
		bounds := loc["coordinate"].(map[string]any)["bounds"].([]float64)
		if bounds[0] != 0.1 || bounds[3] != 0.8 {
			t.Fatal(bounds)
		}
	}
	h.Model = "invalid"
	if doc, err := h.Parse(context.Background(), input()); err == nil || doc != nil {
		t.Fatal("accepted invalid box")
	}
	p.Document = true
	doc, err := p.Parse(context.Background(), input())
	if err != nil || len(doc.Blocks) != 2 || doc.Blocks[0].Text != "first" || doc.Blocks[1].Text != "# Title" || doc.Blocks[1].Regions[0].Page != 2 {
		t.Fatal(doc, err)
	}
}

type service struct {
	pb.UnimplementedOCRServiceServer
}

func (service) RecognizePDF(context.Context, *pb.OCRPDFRequest) (*pb.OCRPDFResponse, error) {
	return &pb.OCRPDFResponse{Pages: []*pb.OCRPageResult{{PageNumber: 2, Results: []*pb.OCRResult{{Text: "hello"}}}, {PageNumber: 3, JsonResponse: []byte(`{"blocks":[{"layout_id":3,"content":"fallback"}],"tables":[{"layout_id":3,"html":"<table/>"}]}`)}}}, nil
}

func TestTurboPDF(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterOCRServiceServer(server, service{})
	go server.Serve(l)
	defer server.Stop()
	p := ocr.Turbo{Endpoint: l.Addr().String(), Features: []string{"grpc", "pdf", "json_bytes", "layout"}}
	doc, err := p.Parse(context.Background(), extractor.Input{Filename: "scan.pdf", Reader: strings.NewReader("pdf")})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 2 || doc.Blocks[0].Text != "hello" || doc.Blocks[1].Text != "<table/>" || doc.Blocks[1].Regions[0].Page != 3 {
		t.Fatal(doc)
	}
}
