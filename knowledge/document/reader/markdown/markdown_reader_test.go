package markdown

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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

func TestMarkdownReader_TransformerErrors(t *testing.T) {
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

			// Test ReadFromReader
			// 测试从输入流读取。
			_, err := rdr.ReadFromReader("test", strings.NewReader("# Title"))
			if err == nil {
				t.Error("ReadFromReader expected error, got nil")
			} else if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ReadFromReader expected error containing %q, got %q", tt.wantErr, err.Error())
			}

			// Test ReadFromFile
			// 测试从文件读取。
			tmp, _ := os.CreateTemp(t.TempDir(), "*.md")
			tmp.WriteString("# Title")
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

func TestMarkdownReader_WithTransformers(t *testing.T) {
	data := "# Title\n\nContent"

	// Create a simple char filter
	// 创建简单的字符过滤器。
	filter := transform.NewCharFilter("\n")

	rdr := New(
		reader.WithChunk(false),
		reader.WithTransformers(filter),
	)

	docs, err := rdr.ReadFromReader("test", strings.NewReader(data))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(docs) != 1 {
		t.Fatalf("expected 1 document")
	}

	// Expect "# TitleContent" because newline is removed
	// 移除换行后，标题和正文应连成一行。
	if docs[0].Content != "# TitleContent" {
		t.Errorf("expected '# TitleContent', got '%s'", docs[0].Content)
	}
}

type mockSpecificErrorTransformer struct {
	failPre  bool `desc:"是否模拟预处理失败"`
	failPost bool `desc:"是否模拟后处理失败"`
}

func (m *mockSpecificErrorTransformer) Preprocess(docs []*document.Document) ([]*document.Document, error) {
	if m.failPre {
		return nil, errors.New("preprocess error")
	}
	return docs, nil
}

func (m *mockSpecificErrorTransformer) Postprocess(docs []*document.Document) ([]*document.Document, error) {
	if m.failPost {
		return nil, errors.New("postprocess error")
	}
	return docs, nil
}

func (m *mockSpecificErrorTransformer) Name() string {
	return "MockSpecificErrorTransformer"
}

func TestMarkdownReader_WithTransformers_Error(t *testing.T) {
	t.Run("Preprocess Error", func(t *testing.T) {
		rdr := New(reader.WithTransformers(&mockSpecificErrorTransformer{failPre: true}))
		_, err := rdr.ReadFromReader("test", strings.NewReader("test"))
		if err == nil {
			t.Error("expected error from preprocess")
		}
		if !strings.Contains(err.Error(), "preprocess error") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("Postprocess Error", func(t *testing.T) {
		rdr := New(reader.WithTransformers(&mockSpecificErrorTransformer{failPost: true}))
		_, err := rdr.ReadFromReader("test", strings.NewReader("test"))
		if err == nil {
			t.Error("expected error from postprocess")
		}
		if !strings.Contains(err.Error(), "postprocess error") {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func TestMarkdownReader_Read_NoChunk(t *testing.T) {
	data := "# Title\n\nThis is **markdown**."

	rdr := New(
		reader.WithChunk(false),
	)

	docs, err := rdr.ReadFromReader("doc", strings.NewReader(data))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 document, got %d", len(docs))
	}
	if !strings.Contains(docs[0].Content, "# Title") {
		t.Errorf("content mismatch")
	}
	if rdr.Name() != "MarkdownReader" {
		t.Errorf("unexpected reader name")
	}
}

func TestMarkdownReader_FileAndURL(t *testing.T) {
	data := "## H2 Heading"

	tmp, _ := os.CreateTemp(t.TempDir(), "*.md")
	tmp.WriteString(data)
	tmp.Close()

	rdr := New()

	d1, _ := rdr.ReadFromFile(tmp.Name())
	if len(d1) != 1 {
		t.Fatalf("file read len %d", len(d1))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(data)) }))
	defer srv.Close()

	d2, _ := rdr.ReadFromURL(srv.URL + "/m.md")
	if d2[0].Name != "m" {
		t.Fatalf("expected name m got %s", d2[0].Name)
	}
}

type failChunk struct{}

func (failChunk) Chunk(doc *document.Document) ([]*document.Document, error) {
	return nil, errors.New("chunking fail")
}

func TestMarkdownReader_ChunkError(t *testing.T) {
	rdr := New(reader.WithCustomChunkingStrategy(failChunk{}))
	_, err := rdr.ReadFromReader("n", strings.NewReader("content"))
	if err == nil {
		t.Fatalf("expected error")
	}
}

// TestMarkdownReader_SupportedExtensions verifies the list of supported extensions.
// 检查 Markdown 读取器支持的扩展名。
func TestMarkdownReader_SupportedExtensions(t *testing.T) {
	rdr := New()
	exts := rdr.SupportedExtensions()

	if len(exts) == 0 {
		t.Fatal("expected non-empty supported extensions")
	}

	// Markdown reader should support .md and .markdown extensions
	// 应支持 .md 和 .markdown 扩展名。
	expectedExts := map[string]bool{
		".md":       false,
		".markdown": false,
	}

	for _, ext := range exts {
		if _, ok := expectedExts[ext]; ok {
			expectedExts[ext] = true
		}
	}

	for ext, found := range expectedExts {
		if !found {
			t.Errorf("expected extension %q in supported extensions", ext)
		}
	}
}

// TestMarkdownReader_ReadFromFileError verifies error handling for non-existent files.
// 检查 Markdown 文件不存在时的错误处理。
func TestMarkdownReader_ReadFromFileError(t *testing.T) {
	rdr := New()
	_, err := rdr.ReadFromFile("/nonexistent/path/file.md")
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

// TestMarkdownReader_ReadFromURLErrors verifies error handling for invalid URLs.
// 检查 Markdown 地址无效时的错误处理。
func TestMarkdownReader_ReadFromURLErrors(t *testing.T) {
	rdr := New()

	tests := []struct {
		name string `desc:"测试用例名称"`
		url  string `desc:"资源地址"`
	}{
		{"invalid_scheme_ftp", "ftp://example.com/file.md"},
		{"invalid_scheme_file", "file:///local/file.md"},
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

// TestMarkdownReader_ChunkDocumentDefaultStrategy verifies default chunking strategy initialization.
// 检查 Markdown 默认分块策略的初始化。
func TestMarkdownReader_ChunkDocumentDefaultStrategy(t *testing.T) {
	rdr := New(reader.WithChunk(true))

	docs, err := rdr.ReadFromReader("test", strings.NewReader("# Test\n\nContent"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) == 0 {
		t.Error("expected at least one document")
	}
}

// TestMarkdownReader_ExtractFileNameFromURL tests URL filename extraction.
// 测试从 Markdown 地址提取文件名。
func TestMarkdownReader_ExtractFileNameFromURL(t *testing.T) {
	rdr := New().(*Reader)

	tests := []struct {
		name     string `desc:"测试用例名称"`
		url      string `desc:"资源地址"`
		expected string `desc:"预期结果"`
	}{
		{"simple_filename", "https://example.com/README.md", "README"},
		{"with_query_params", "https://example.com/doc.md?v=1", "doc"},
		{"with_fragment", "https://example.com/doc.md#section", "doc"},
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
