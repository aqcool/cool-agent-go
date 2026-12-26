package json

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

type errorTransformer struct {
	preprocessErr  error `desc:"预处理错误"`
	postprocessErr error `desc:"后处理错误"`
}

func (e *errorTransformer) Preprocess(docs []*document.Document) ([]*document.Document, error) {
	if e.preprocessErr != nil {
		return nil, e.preprocessErr
	}
	return docs, nil
}

func (e *errorTransformer) Postprocess(docs []*document.Document) ([]*document.Document, error) {
	if e.postprocessErr != nil {
		return nil, e.postprocessErr
	}
	return docs, nil
}

func (e *errorTransformer) Name() string { return "ErrorTransformer" }

func TestJSONReader_TransformerErrors(t *testing.T) {
	tests := []struct {
		name        string            `desc:"测试用例名称"`
		transformer *errorTransformer `desc:"文档转换器"`
		wantErr     string            `desc:"是否预期出错"`
	}{
		{
			name:        "preprocess error",
			transformer: &errorTransformer{preprocessErr: errors.New("preprocess failed")},
			wantErr:     "failed to apply preprocess",
		},
		{
			name:        "postprocess error",
			transformer: &errorTransformer{postprocessErr: errors.New("postprocess failed")},
			wantErr:     "failed to apply postprocess",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rdr := New(reader.WithTransformers(tt.transformer))
			jsonData := `{"key":"val"}`

			// Test ReadFromReader
			// 测试从输入流读取。
			_, err := rdr.ReadFromReader("test", strings.NewReader(jsonData))
			if err == nil {
				t.Error("ReadFromReader expected error, got nil")
			} else if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ReadFromReader expected error containing %q, got %q", tt.wantErr, err.Error())
			}

			// Test ReadFromFile
			// 测试从文件读取。
			tmp, _ := os.CreateTemp(t.TempDir(), "*.json")
			tmp.WriteString(jsonData)
			tmp.Close()
			_, err = rdr.ReadFromFile(tmp.Name())
			if err == nil {
				t.Error("ReadFromFile expected error, got nil")
			} else if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ReadFromFile expected error containing %q, got %q", tt.wantErr, err.Error())
			}
		})
	}
}

func TestJSONReader_WithTransformers(t *testing.T) {
	data := `{"key":"val"}`

	// Dummy transform
	// 用于测试的简单转换。
	t1 := transform.NewCharFilter("\n")

	rdr := New(reader.WithTransformers(t1))
	docs, err := rdr.ReadFromReader("test", strings.NewReader(data))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected docs")
	}
}

func TestJSONReadFromReaderNoChunk(t *testing.T) {
	data := `{"name":"Alice","age":30}`

	rdr := New(
		reader.WithChunk(false),
	)

	docs, err := rdr.ReadFromReader("person", strings.NewReader(data))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 document, got %d", len(docs))
	}
	// jsonToText should pretty-print JSON, so content will have newlines and spaces.
	// 格式化后的 JSON 应包含换行和空格。
	if !strings.Contains(docs[0].Content, "\"name\": \"Alice\"") {
		t.Errorf("pretty JSON content mismatch: %s", docs[0].Content)
	}
	if rdr.Name() != "JSONReader" {
		t.Errorf("unexpected reader name")
	}
}

func TestJSONReaderRejectsNegativeChunkConfig(t *testing.T) {
	tests := []struct {
		name    string        `desc:"测试用例名称"`
		option  reader.Option `desc:"配置选项"`
		wantErr error         `desc:"是否预期出错"`
	}{
		{
			name:    "negative chunk size",
			option:  reader.WithChunkSize(-1),
			wantErr: chunking.ErrInvalidChunkSize,
		},
		{
			name:    "negative overlap",
			option:  reader.WithChunkOverlap(-1),
			wantErr: chunking.ErrInvalidOverlap,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rdr := New(tt.option)
			_, err := rdr.ReadFromReader(
				"test.json",
				strings.NewReader(`{"value":"text"}`),
			)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ReadFromReader() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestJSONReader_FileAndURL(t *testing.T) {
	data := `{"k":"v"}`

	tmp, err := os.CreateTemp(t.TempDir(), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp.WriteString(data)
	tmp.Close()

	rdr := New()

	docs, err := rdr.ReadFromFile(tmp.Name())
	if err != nil || len(docs) != 1 {
		t.Fatalf("ReadFromFile error: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(data))
	}))
	defer srv.Close()

	docsURL, err := rdr.ReadFromURL(srv.URL + "/conf.json")
	if err != nil || len(docsURL) != 1 {
		t.Fatalf("ReadFromURL error: %v", err)
	}
	if docsURL[0].Name != "conf" {
		t.Errorf("expected extracted name conf, got %s", docsURL[0].Name)
	}
}

// mockChunker returns err to ensure chunkDocument path executed.
// 模拟分块器返回错误，确认进入文档分块路径。
type errChunker struct{}

func (e errChunker) Chunk(doc *document.Document) ([]*document.Document, error) {
	return nil, errors.New("fail")
}

func TestJSONReader_jsonToTextError(t *testing.T) {
	rdr := New().(*Reader)
	_, err := rdr.jsonToText("{invalid json}")
	if err == nil {
		t.Fatalf("expected error for invalid json")
	}
}

func TestJSONReader_CustomChunkerError(t *testing.T) {
	rdr := New(reader.WithCustomChunkingStrategy(errChunker{}))
	// use simple valid json
	// 使用简单且合法的 JSON。
	docs, err := rdr.ReadFromReader("n", strings.NewReader(`{"a":1}`))
	if err == nil {
		t.Fatalf("expected chunker error, got nil")
	}
	if docs != nil {
		t.Fatalf("expected nil docs on error")
	}
	// silence unused import due to build tags
	// 避免构建标签导致导入项未使用。
	_ = http.MethodGet
}

// TestJSONReader_SupportedExtensions verifies the list of supported extensions.
// 检查 JSON 读取器支持的扩展名。
func TestJSONReader_SupportedExtensions(t *testing.T) {
	rdr := New()
	exts := rdr.SupportedExtensions()

	if len(exts) == 0 {
		t.Fatal("expected non-empty supported extensions")
	}

	// JSON reader should support .json extension
	// 应支持 .json 扩展名。
	found := false
	for _, ext := range exts {
		if ext == ".json" {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected '.json' in supported extensions")
	}
}

// TestJSONReader_ReadFromFileError verifies error handling for non-existent files.
// 测试 JSON 文件不存在时的错误处理。
func TestJSONReader_ReadFromFileError(t *testing.T) {
	rdr := New()
	_, err := rdr.ReadFromFile("/nonexistent/path/file.json")
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

// TestJSONReader_ReadFromURLErrors verifies error handling for invalid URLs.
// 测试 JSON 地址无效时的错误处理。
func TestJSONReader_ReadFromURLErrors(t *testing.T) {
	rdr := New()

	tests := []struct {
		name string `desc:"测试用例名称"`
		url  string `desc:"资源地址"`
	}{
		{"invalid_scheme_ftp", "ftp://example.com/data.json"},
		{"invalid_scheme_file", "file:///local/data.json"},
		{"malformed_url", "://invalid-url"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := rdr.ReadFromURL(tt.url)
			if err == nil {
				t.Errorf("expected error for %s", tt.name)
			}
		})
	}
}

// TestJSONReader_ChunkDocumentDefaultStrategy verifies default chunking strategy initialization.
// 验证 JSON 默认分块策略的初始化。
func TestJSONReader_ChunkDocumentDefaultStrategy(t *testing.T) {
	rdr := New(reader.WithChunk(true))

	jsonData := `{"name":"test","value":123}`
	docs, err := rdr.ReadFromReader("test", strings.NewReader(jsonData))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) == 0 {
		t.Error("expected at least one document")
	}
}

// TestJSONReader_ExtractFileNameFromURL tests URL filename extraction.
// 测试从 JSON 地址提取文件名。
func TestJSONReader_ExtractFileNameFromURL(t *testing.T) {
	rdr := New().(*Reader)

	tests := []struct {
		name     string `desc:"测试用例名称"`
		url      string `desc:"资源地址"`
		expected string `desc:"预期结果"`
	}{
		{"simple_filename", "https://api.example.com/data.json", "data"},
		{"with_query_params", "https://api.example.com/api.json?key=value", "api"},
		{"with_fragment", "https://api.example.com/data.json#item1", "data"},
		{"root_path", "https://example.com/", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := rdr.extractFileNameFromURL(tt.url)
			if result != tt.expected {
				t.Errorf("extractFileNameFromURL(%q) = %q, want %q", tt.url, result, tt.expected)
			}
		})
	}
}

func TestJSONReaderPreservesNumbers(t *testing.T) {
	for _, chunk := range []bool{false, true} {
		for _, literal := range []string{"9007199254740993", "18446744073709551615", "0.1234567890123456789", "1e400"} {
			t.Run(fmt.Sprintf("chunk=%t/%s", chunk, literal), func(t *testing.T) {
				input := `{"value":` + literal + `}`
				docs, err := New(reader.WithChunk(chunk)).ReadFromReader("numbers", strings.NewReader(input))
				if err != nil {
					t.Fatal(err)
				}
				if len(docs) != 1 {
					t.Fatalf("got %d documents, want 1", len(docs))
				}
				var got map[string]json.RawMessage
				if err := json.Unmarshal([]byte(docs[0].Content), &got); err != nil {
					t.Fatal(err)
				}
				if string(got["value"]) != literal {
					t.Fatalf("number = %s, want %s", got["value"], literal)
				}
			})
		}
	}
}
