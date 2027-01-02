package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/model/openai"
)

const fixtures = "../../../../knowledge/extractor/media/testdata/"

func TestMediaHooks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			defer f.Close()
			var header [12]byte
			if _, err := io.ReadFull(f, header[:]); err != nil || string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
				t.Errorf("audio header %q, err %v", header, err)
			}
			if r.FormValue("model") != "asr" || r.FormValue("response_format") != "verbose_json" || r.FormValue("timestamp_granularities[]") != "segment" {
				t.Errorf("unexpected transcription request: %v", r.MultipartForm.Value)
			}
			fmt.Fprint(w, `{"text":"hello","segments":[{"start":0.125,"end":1.75,"text":"hello"}]}`)
		case "/v1/chat/completions":
			body, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Contains(body, []byte("data:image/jpeg;base64,/9j/")) || !bytes.Contains(body, []byte(`"vision"`)) {
				t.Errorf("missing JPEG or model, err %v", err)
			}
			fmt.Fprint(w, `{"object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"a person"},"finish_reason":"stop"}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("OPENAI_API_KEY", "test")
	t.Setenv("OPENAI_BASE_URL", srv.URL+"/v1/")
	vision := openai.New("vision", openai.WithBaseURL(srv.URL+"/v1/"))
	binding := mediaBinding("asr", vision)
	var out bytes.Buffer
	if err := run(t.Context(), binding, fixtures+"sample.mp4", &out); err != nil {
		t.Fatal(err)
	}
	var chunks []store.ChunkSpec
	if err := json.Unmarshal(out.Bytes(), &chunks); err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 || chunks[0].Content != "hello\na person" || len(chunks[0].Locations) != 2 {
		t.Fatalf("unexpected chunks %+v", chunks)
	}
	var start, end int64
	for i, span := range chunks[0].Locations {
		if span.StartMS == nil || span.EndMS == nil {
			t.Fatalf("missing time span: %+v", span)
		}
		if i == 0 || *span.StartMS < start {
			start = *span.StartMS
		}
		if i == 0 || *span.EndMS > end {
			end = *span.EndMS
		}
	}
	if start != 125 || end != 1750 {
		t.Fatalf("unexpected time range %d..%d in %+v", start, end, chunks[0].Locations)
	}
	if extractor.Supports(mediaBinding("", vision).Parser, ".m4a") {
		t.Fatal("vision-only parser advertised audio")
	}
}

func TestTranscriptionTiming(t *testing.T) {
	if b, err := transcript(`{"segments":[]}`); err != nil || len(b) != 0 {
		t.Fatal(b, err)
	}
	for _, raw := range []string{`{"text":"no timestamps"}`, `{"segments":[{"end":1}]}`, `{"segments":[{"start":1,"end":0}]}`} {
		if _, err := transcript(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestVisionError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"invalid image","type":"invalid_request_error"}}`)
	}))
	defer srv.Close()
	vision := openai.New("vision", openai.WithAPIKey("test"), openai.WithBaseURL(srv.URL+"/v1/"))
	var out bytes.Buffer
	err := run(t.Context(), mediaBinding("", vision), fixtures+"sample.mp4", &out)
	if err == nil || !strings.Contains(err.Error(), "invalid image") || out.Len() != 0 {
		t.Fatalf("err=%v, output=%s", err, out.String())
	}
}
