package csv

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
	"github.com/stretchr/testify/require"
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

func TestCSVReader_TransformerErrors(t *testing.T) {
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
			csvData := "col1,col2\nval1,val2"

			// Test ReadFromReader
			// 测试从输入流读取。
			_, err := rdr.ReadFromReader("test", strings.NewReader(csvData))
			if err == nil {
				t.Error("ReadFromReader expected error, got nil")
			} else if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ReadFromReader expected error containing %q, got %q", tt.wantErr, err.Error())
			}

			// Test ReadFromFile
			// 测试从文件读取。
			tmp, _ := os.CreateTemp(t.TempDir(), "*.csv")
			tmp.WriteString(csvData)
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

func TestCSVReader_WithTransformers(t *testing.T) {
	data := "name,age\nAlice,30\n"

	// Transformer that changes "Alice" to "Bob"
	// 将 Alice 替换为 Bob 的转换器。
	// Dummy transform to verify integration
	// 用简单转换验证集成效果。
	t1 := transform.NewCharDedup(",")

	rdr := New(reader.WithTransformers(t1))
	docs, err := rdr.ReadFromReader("test", strings.NewReader(data))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected docs")
	}
}

func TestCSVReader_Read_NoChunk(t *testing.T) {
	data := "name,age\nAlice,30\nBob,25\n"

	rdr := New(
		reader.WithChunk(false),
	)

	docs, err := rdr.ReadFromReader("people", strings.NewReader(data))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 document, got %d", len(docs))
	}
	// csvToText should replace commas with " | ".
	// 转换后的文本应以两侧带空格的竖线替换逗号。
	if !strings.Contains(docs[0].Content, "Alice | 30") {
		t.Errorf("converted content mismatch: %s", docs[0].Content)
	}
	if rdr.Name() != "CSVReader" {
		t.Errorf("unexpected reader name")
	}
}

func TestCSVReader_ChunkingAndHelpers(t *testing.T) {
	data := "a,b,c\n1,2,3\n4,5,6\n"
	// default chunking enabled
	// 默认开启分块。
	rdr := New().(*Reader)

	docs, err := rdr.ReadFromReader("sheet", strings.NewReader(data))
	if err != nil {
		t.Fatalf("chunking read error: %v", err)
	}
	if len(docs) == 0 {
		t.Fatalf("expected at least one chunked document")
	}

	// Test helper methods.
	// 测试辅助方法。
	txt, err := rdr.csvToText("foo,bar")
	if err != nil {
		t.Fatalf("csvToText unexpected error: %v", err)
	}
	if txt != "foo | bar" {
		t.Errorf("csvToText unexpected output: %s", txt)
	}

	name := rdr.extractFileNameFromURL("https://example.com/path/data.csv?version=1#top")
	if name != "data" {
		t.Errorf("extractFileNameFromURL got %s", name)
	}
}

func TestCSVReader_ParsesQuotedFieldsAndEmbeddedNewlines(t *testing.T) {
	rdr := New(reader.WithChunk(false)).(*Reader)
	csvData := "id,description\n" +
		"1,\"hello, world\"\n" +
		"2,\"line one\nline two\"\n"

	docs, err := rdr.ReadFromReader("quoted", strings.NewReader(csvData))

	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t,
		"id | description\n"+
			"1 | hello, world\n"+
			"2 | line one line two",
		docs[0].Content,
	)
}

func TestCSVReader_PreservesFieldInternalWhitespace(t *testing.T) {
	rdr := New(reader.WithChunk(false)).(*Reader)

	docs, err := rdr.ReadFromReader(
		"whitespace",
		strings.NewReader("company,team\n\" ACME  Corp\tR&D \",agents\n"),
	)

	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t,
		"company | team\nACME  Corp\tR&D | agents",
		docs[0].Content,
	)
}

func TestCSVReader_InvalidCSV(t *testing.T) {
	rdr := New(reader.WithChunk(false))

	_, err := rdr.ReadFromReader(
		"invalid",
		strings.NewReader("id,description\n1,\"unterminated"),
	)

	require.ErrorContains(t, err, "parse csv")
}

// mockErrorChunker implements chunking.Strategy returning error.
// 总是返回错误的模拟分块策略。
type mockErrorChunker struct{}

func (m mockErrorChunker) Chunk(doc *document.Document) ([]*document.Document, error) {
	return nil, errors.New("chunking error")
}

func TestCSVReader_ChunkError(t *testing.T) {
	rdr := New(reader.WithCustomChunkingStrategy(mockErrorChunker{}))
	_, err := rdr.ReadFromReader("test", strings.NewReader("a,b\n1,2"))
	if err == nil {
		t.Error("expected chunking error")
	}
	if !strings.Contains(err.Error(), "chunking error") {
		t.Errorf("unexpected error: %v", err)
	}
}

// mockChunker implements chunking.Strategy returning doc unchanged to test custom strategy path.
// 原样返回文档的模拟分块器，用于测试自定义策略分支。
type mockChunker struct{}

func (m mockChunker) Chunk(doc *document.Document) ([]*document.Document, error) {
	return []*document.Document{doc}, nil
}

func TestCSVReader_ReadFromFileAndURL(t *testing.T) {
	data := "col1,col2\nfoo,bar\n"

	tmp, err := os.CreateTemp(t.TempDir(), "*.csv")
	if err != nil {
		t.Fatalf("temp file: %v", err)
	}
	_, _ = tmp.WriteString(data)
	tmp.Close()

	rdr := New(
		// provided, ensures branch taken
		// 提供此值以确保进入该分支。
		reader.WithCustomChunkingStrategy(mockChunker{}),
	)

	// Test ReadFromFile
	// 测试从文件读取。
	docs, err := rdr.ReadFromFile(tmp.Name())
	if err != nil || len(docs) != 1 {
		t.Fatalf("ReadFromFile error: %v len=%d", err, len(docs))
	}

	// Test ReadFromURL using httptest server.
	// 用 httptest 服务测试从 URL 读取。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write([]byte(data))
	}))
	defer srv.Close()

	docsURL, err := rdr.ReadFromURL(srv.URL + "/sample.csv")
	if err != nil || len(docsURL) != 1 {
		t.Fatalf("ReadFromURL error: %v len=%d", err, len(docsURL))
	}
	if docsURL[0].Name != "sample" {
		t.Errorf("expected extracted name 'sample', got %s", docsURL[0].Name)
	}
}

// TestCSVReader_SupportedExtensions verifies the list of supported extensions.
// 检查 CSV 读取器支持的扩展名。
func TestCSVReader_SupportedExtensions(t *testing.T) {
	rdr := New()
	exts := rdr.SupportedExtensions()

	if len(exts) == 0 {
		t.Fatal("expected non-empty supported extensions")
	}

	// CSV reader should support .csv extension
	// 应支持 .csv 扩展名。
	found := false
	for _, ext := range exts {
		if ext == ".csv" {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected '.csv' in supported extensions")
	}
}

// TestCSVReader_ReadFromFileError verifies error handling for non-existent files.
// 测试 CSV 文件不存在时的错误处理。
func TestCSVReader_ReadFromFileError(t *testing.T) {
	rdr := New()
	_, err := rdr.ReadFromFile("/nonexistent/path/file.csv")
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

// TestCSVReader_ReadFromURLErrors verifies error handling for invalid URLs.
// 测试 CSV 地址无效时的错误处理。
func TestCSVReader_ReadFromURLErrors(t *testing.T) {
	rdr := New()

	tests := []struct {
		name string `desc:"测试用例名称"`
		url  string `desc:"资源地址"`
	}{
		{"invalid_scheme_ftp", "ftp://example.com/data.csv"},
		{"invalid_scheme_file", "file:///local/data.csv"},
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

// TestCSVReader_ChunkDocumentDefaultStrategy verifies default chunking strategy initialization.
// 检查 CSV 默认分块策略的初始化。
func TestCSVReader_ChunkDocumentDefaultStrategy(t *testing.T) {
	rdr := New(reader.WithChunk(true))

	csvData := "name,age\nAlice,30\nBob,25\n"
	docs, err := rdr.ReadFromReader("test", strings.NewReader(csvData))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) == 0 {
		t.Error("expected at least one document")
	}
}

func TestCSVReader_DefaultChunkingPreservesRecords(t *testing.T) {
	const chunkSize = 80
	firstRecord := "1," + strings.Repeat("a", 50)
	secondRecord := "2," + strings.Repeat("b", 50)
	csvData := strings.Join([]string{
		"id,description",
		firstRecord,
		secondRecord,
	}, "\n")
	rdr := New(
		reader.WithChunk(true),
		reader.WithChunkSize(chunkSize),
	)

	docs, err := rdr.ReadFromReader("records", strings.NewReader(csvData))

	require.NoError(t, err)
	require.Equal(t, []string{
		"id | description\n1 | " + strings.Repeat("a", 50),
		"2 | " + strings.Repeat("b", 50),
	}, []string{
		docs[0].Content,
		docs[1].Content,
	})
}

func TestCSVReader_OverlapPreservesRecordSeparator(t *testing.T) {
	const (
		chunkSize = 60
		overlap   = 20
	)
	rdr := New(
		reader.WithChunk(true),
		reader.WithChunkSize(chunkSize),
		reader.WithChunkOverlap(overlap),
	)
	secondRecord := "2" + strings.Repeat("b", 20)
	csvData := "value\n" + strings.Repeat("a", 50) + "\n" +
		secondRecord + "\n"

	docs, err := rdr.ReadFromReader(
		"record-boundary",
		strings.NewReader(csvData),
	)

	require.NoError(t, err)
	require.GreaterOrEqual(t, len(docs), 2)
	require.Contains(t, docs[1].Content,
		strings.Repeat("a", overlap-1)+"\n"+secondRecord)
	require.NotContains(t, docs[1].Content,
		strings.Repeat("a", overlap)+"2")
}

// TestCSVReader_ExtractFileNameFromURL tests URL filename extraction.
// 测试从 CSV 地址提取文件名。
func TestCSVReader_ExtractFileNameFromURL(t *testing.T) {
	rdr := New().(*Reader)

	tests := []struct {
		name     string `desc:"测试用例名称"`
		url      string `desc:"资源地址"`
		expected string `desc:"预期结果"`
	}{
		{"simple_filename", "https://example.com/data.csv", "data"},
		{"with_query_params", "https://example.com/export.csv?format=csv", "export"},
		{"with_fragment", "https://example.com/data.csv#table1", "data"},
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
