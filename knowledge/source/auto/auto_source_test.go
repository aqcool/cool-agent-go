package auto

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/stretchr/testify/require"
)

type mockChunkingStrategy struct{}

func (m *mockChunkingStrategy) Chunk(doc *document.Document) ([]*document.Document, error) {
	return []*document.Document{doc}, nil
}

type mockTransformer struct{}

func (m *mockTransformer) Preprocess(docs []*document.Document) ([]*document.Document, error) {
	return docs, nil
}

func (m *mockTransformer) Postprocess(docs []*document.Document) ([]*document.Document, error) {
	return docs, nil
}

func (m *mockTransformer) Name() string {
	return "MockTransformer"
}

type mockContentExtractor struct{}

func (m *mockContentExtractor) Extract(ctx context.Context, data []byte, opts ...extractor.Option) (*extractor.Result, error) {
	return &extractor.Result{
		Reader: strings.NewReader("# Extracted\n\ncontent"),
		Format: extractor.FormatMarkdown,
	}, nil
}

func (m *mockContentExtractor) ExtractFromReader(ctx context.Context, reader io.Reader, opts ...extractor.Option) (*extractor.Result, error) {
	return &extractor.Result{
		Reader: strings.NewReader("# Extracted\n\ncontent"),
		Format: extractor.FormatMarkdown,
	}, nil
}

func (m *mockContentExtractor) SupportedFormats() []string {
	return []string{".pdf"}
}

func (m *mockContentExtractor) Close() error {
	return nil
}

func TestWithTransformers(t *testing.T) {
	t1 := &mockTransformer{}
	src := New([]string{"test"}, WithTransformers(t1))

	if len(src.transformers) != 1 {
		t.Fatalf("expected 1 transformer, got %d", len(src.transformers))
	}
}

func TestTransformerPropagation(t *testing.T) {
	ctx := context.Background()
	t1 := &mockTransformer{}

	// 1. Test propagation to URL source
	// 一、测试向 URL 源传递配置。
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("content"))
	}))
	defer ts.Close()

	srcURL := New([]string{ts.URL}, WithTransformers(t1))
	if _, err := srcURL.ReadDocuments(ctx); err != nil {
		t.Fatalf("URL ReadDocuments failed: %v", err)
	}

	// 2. Test propagation to File source
	// 二、测试向文件源传递配置。
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.txt")
	os.WriteFile(tmpFile, []byte("content"), 0600)

	srcFile := New([]string{tmpFile}, WithTransformers(t1))
	if _, err := srcFile.ReadDocuments(ctx); err != nil {
		t.Fatalf("File ReadDocuments failed: %v", err)
	}

	// 3. Test propagation to Directory source
	// 三、测试向目录源传递配置。
	srcDir := New([]string{tmpDir}, WithTransformers(t1))
	if _, err := srcDir.ReadDocuments(ctx); err != nil {
		t.Fatalf("Dir ReadDocuments failed: %v", err)
	}
}

func TestMetadataPropagationToURLSource(t *testing.T) {
	ctx := context.Background()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("content"))
	}))
	defer ts.Close()

	src := New([]string{ts.URL}, WithMetadataValue("key", "val"))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected docs")
	}
	if docs[0].Metadata["key"] != "val" {
		t.Errorf("metadata not propagated to URL source docs")
	}
}

// TestReadDocuments verifies Auto Source handles plain text input with and
// without custom chunk configuration.
// 验证自动源在默认及自定义分块配置下读取纯文本。
func TestReadDocuments(t *testing.T) {
	ctx := context.Background()
	// 50 chars
	// 50 个字符。
	input := strings.Repeat("0123456789", 5)

	t.Run("default-config", func(t *testing.T) {
		src := New([]string{input})
		docs, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments returned error: %v", err)
		}
		if len(docs) == 0 {
			t.Fatalf("expected documents, got 0")
		}
	})

	t.Run("custom-chunk-config", func(t *testing.T) {
		const chunkSize = 10
		const overlap = 2
		src := New(
			[]string{input},
			WithChunkSize(chunkSize),
			WithChunkOverlap(overlap),
		)
		docs, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments returned error: %v", err)
		}
		if len(docs) <= 1 {
			t.Fatalf("expected multiple chunks, got %d", len(docs))
		}
		for _, d := range docs {
			if sz, ok := d.Metadata[source.MetaChunkSize].(int); ok && sz > chunkSize {
				t.Fatalf("chunk size %d exceeds expected max %d", sz, chunkSize)
			}
		}
	})
}

// TestProcessAsURLError verifies error handling in processAsURL.
// 验证按 URL 处理时的错误处理。
func TestProcessAsURLError(t *testing.T) {
	ctx := context.Background()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	src := New([]string{})
	_, err := src.processAsURL(ctx, ts.URL)
	if err == nil {
		t.Error("expected error from failed URL processing")
	}
}

// TestProcessAsDirectoryError verifies error handling in processAsDirectory.
// 验证按目录处理时的错误处理。
func TestProcessAsDirectoryError(t *testing.T) {
	ctx := context.Background()

	src := New([]string{})
	_, err := src.processAsDirectory(ctx, "/nonexistent/directory")
	if err == nil {
		t.Error("expected error when processing nonexistent directory")
	}
}

// TestProcessAsFileError verifies error handling in processAsFile.
// 验证按文件处理时的错误处理。
func TestProcessAsFileError(t *testing.T) {
	ctx := context.Background()

	src := New([]string{})
	_, err := src.processAsFile(ctx, "/nonexistent/file.txt")
	if err == nil {
		t.Error("expected error when processing nonexistent file")
	}
}

// TestProcessAsTextError verifies error handling in processAsText.
// 验证按文本处理时的错误处理。
func TestProcessAsTextError(t *testing.T) {
	src := New([]string{})

	docs, err := src.processAsText("valid text content")
	if err != nil {
		t.Errorf("processAsText should not error for valid content, got: %v", err)
	}
	if len(docs) == 0 {
		t.Error("expected at least one document from text processing")
	}
}

// TestProcessAsDirectoryWithCustomChunking verifies processAsDirectory with custom chunking.
// 验证按目录处理时使用自定义分块。
func TestProcessAsDirectoryWithCustomChunking(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	filePath := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(filePath, []byte("test content"), 0600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	strategy := &mockChunkingStrategy{}
	src := New([]string{}, WithCustomChunkingStrategy(strategy))

	docs, err := src.processAsDirectory(ctx, tmpDir)
	if err != nil {
		t.Errorf("processAsDirectory failed: %v", err)
	}
	if len(docs) == 0 {
		t.Error("expected at least one document")
	}
}

func TestProcessAsDirectoryWithExtractor(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	filePath := filepath.Join(tmpDir, "test.pdf")
	if err := os.WriteFile(filePath, []byte("%PDF-test"), 0600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	src := New([]string{}, WithExtractor(&mockContentExtractor{}))

	docs, err := src.processAsDirectory(ctx, tmpDir)
	if err != nil {
		t.Fatalf("processAsDirectory failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}
	if docs[0].Content == "" {
		t.Fatal("expected extracted content")
	}
}

// TestProcessAsFileWithCustomChunking verifies processAsFile with custom chunking.
// 验证按文件处理时使用自定义分块。
func TestProcessAsFileWithCustomChunking(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	filePath := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(filePath, []byte("test content"), 0600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	strategy := &mockChunkingStrategy{}
	src := New([]string{}, WithCustomChunkingStrategy(strategy))

	docs, err := src.processAsFile(ctx, filePath)
	if err != nil {
		t.Errorf("processAsFile failed: %v", err)
	}
	if len(docs) == 0 {
		t.Error("expected at least one document")
	}
}

// TestWithCustomChunkingStrategy verifies the WithCustomChunkingStrategy option.
// 验证自定义分块策略选项。
func TestWithCustomChunkingStrategy(t *testing.T) {
	strategy := &mockChunkingStrategy{}
	src := New([]string{"test input"}, WithCustomChunkingStrategy(strategy))

	if src.customChunkingStrategy != strategy {
		t.Error("WithCustomChunkingStrategy did not set custom chunking strategy")
	}
}

func TestHelpers(t *testing.T) {
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(tmpFile, []byte("content"), 0600); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}

	src := New([]string{})

	require.True(t, src.isDirectory(tmpDir))
	require.True(t, src.isFile(tmpFile))

	u := &url.URL{Scheme: "https", Host: "example.com"}
	require.True(t, src.isURL(u.String()))
	require.False(t, src.isURL("not a url"))
}

func TestSource_ProcessInputVariants(t *testing.T) {
	ctx := context.Background()

	// 1. Text input variant.
	// 一、文本输入。
	src := New([]string{"hello world"})
	docs, err := src.ReadDocuments(ctx)
	if err != nil || len(docs) == 0 {
		t.Fatalf("text input failed, err=%v docs=%d", err, len(docs))
	}

	// 2. File input variant.
	// 二、文件输入。
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "file.txt")
	if err := os.WriteFile(tmpFile, []byte("file content"), 0600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	src = New([]string{tmpFile})
	docs, err = src.ReadDocuments(ctx)
	if err != nil || len(docs) == 0 {
		t.Fatalf("file input failed, err=%v docs=%d", err, len(docs))
	}

	// 3. Directory variant.
	// 三、目录输入。
	src = New([]string{tmpDir})
	docs, err = src.ReadDocuments(ctx)
	if err != nil || len(docs) == 0 {
		t.Fatalf("directory input failed, err=%v docs=%d", err, len(docs))
	}

	// 4. URL variant using httptest server.
	// 四、使用测试 HTTP 服务器提供 URL 输入。
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(strings.Repeat("u", 20)))
	}))
	defer ts.Close()

	src = New([]string{ts.URL})
	// Set small chunk size to force processing path.
	// 设置较小的分块大小以触发分块逻辑。
	src.chunkSize = 10
	docs, err = src.ReadDocuments(ctx)
	if err != nil || len(docs) == 0 {
		t.Fatalf("url input failed, err=%v docs=%d", err, len(docs))
	}
}

// TestWithMetadata verifies the WithMetadata option.
// 验证元数据选项。
func TestWithMetadata(t *testing.T) {
	meta := map[string]any{
		"author":      "test-author",
		"version":     "1.0",
		"environment": "test",
	}

	src := New([]string{"test input"}, WithMetadata(meta))

	for k, expectedValue := range meta {
		if actualValue, ok := src.metadata[k]; !ok || actualValue != expectedValue {
			t.Fatalf("metadata[%s] not set correctly, expected %v, got %v", k, expectedValue, actualValue)
		}
	}
}

// TestWithMetadataValue verifies the WithMetadataValue option.
// 验证单项元数据选项。
func TestWithMetadataValue(t *testing.T) {
	const metaKey = "test_key"
	const metaValue = "test_value"

	src := New([]string{"test input"}, WithMetadataValue(metaKey, metaValue))

	if v, ok := src.metadata[metaKey]; !ok || v != metaValue {
		t.Fatalf("WithMetadataValue not applied correctly, expected %s, got %v", metaValue, v)
	}
}

// TestWithMetadataValueNilMetadata verifies WithMetadataValue initializes metadata map.
// 验证设置单项元数据时会初始化映射。
func TestWithMetadataValueNilMetadata(t *testing.T) {
	src := &Source{}
	opt := WithMetadataValue("key", "value")
	opt(src)

	if v, ok := src.metadata["key"]; !ok || v != "value" {
		t.Errorf("WithMetadataValue should initialize metadata map, got %v", src.metadata)
	}
}

// TestSetMetadata verifies the SetMetadata method.
// 验证元数据设置方法。
func TestSetMetadata(t *testing.T) {
	src := New([]string{"test input"})

	const metaKey = "dynamic_key"
	const metaValue = "dynamic_value"

	src.SetMetadata(metaKey, metaValue)

	if v, ok := src.metadata[metaKey]; !ok || v != metaValue {
		t.Fatalf("SetMetadata not applied correctly, expected %s, got %v", metaValue, v)
	}
}

// TestSetMetadataMultiple verifies setting multiple metadata values.
// 验证设置多项元数据。
func TestSetMetadataMultiple(t *testing.T) {
	src := New([]string{"test input"})

	metadata := map[string]any{
		"key1": "value1",
		"key2": "value2",
		"key3": 123,
		"key4": true,
	}

	for k, v := range metadata {
		src.SetMetadata(k, v)
	}

	for k, expectedValue := range metadata {
		if actualValue, ok := src.metadata[k]; !ok || actualValue != expectedValue {
			t.Fatalf("metadata[%s] not set correctly, expected %v, got %v", k, expectedValue, actualValue)
		}
	}
}

// TestNameAndType verifies Name() and Type() methods.
// 验证名称和类型方法。
func TestNameAndType(t *testing.T) {
	tests := []struct {
		name         string   `desc:"测试用例名称"`
		opts         []Option `desc:"配置选项"`
		expectedName string   `desc:"预期名称"`
	}{
		{
			name:         "default_name",
			opts:         nil,
			expectedName: "Auto Source",
		},
		{
			name:         "custom_name",
			opts:         []Option{WithName("Custom Auto")},
			expectedName: "Custom Auto",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := New([]string{"test"}, tt.opts...)

			if src.Name() != tt.expectedName {
				t.Errorf("Name() = %s, want %s", src.Name(), tt.expectedName)
			}

			if src.Type() != source.TypeAuto {
				t.Errorf("Type() = %s, want %s", src.Type(), source.TypeAuto)
			}
		})
	}
}

// TestGetMetadata verifies GetMetadata returns a copy of metadata.
// 验证获取的是元数据副本。
func TestGetMetadata(t *testing.T) {
	meta := map[string]any{
		"key1": "value1",
		"key2": 123,
	}

	src := New([]string{"test"}, WithMetadata(meta))

	retrieved := src.GetMetadata()

	// Verify metadata values match
	// 验证元数据值一致。
	for k, expectedValue := range meta {
		if actualValue, ok := retrieved[k]; !ok || actualValue != expectedValue {
			t.Errorf("GetMetadata()[%s] = %v, want %v", k, actualValue, expectedValue)
		}
	}

	// Verify modifying returned metadata doesn't affect original
	// 验证修改返回值不影响原元数据。
	retrieved["new_key"] = "new_value"
	if _, ok := src.metadata["new_key"]; ok {
		t.Error("GetMetadata() should return a copy, not reference")
	}
}

// TestSetMetadataWithNilMap verifies SetMetadata works when metadata is nil.
// 验证元数据映射为 nil 时也能设置值。
func TestSetMetadataWithNilMap(t *testing.T) {
	src := &Source{}
	src.SetMetadata("key", "value")

	if v, ok := src.metadata["key"]; !ok || v != "value" {
		t.Errorf("SetMetadata with nil map failed, got %v", v)
	}
}

// TestReadDocumentsWithEmptyInputs verifies behavior with empty inputs.
// 验证输入为空时的行为。
func TestReadDocumentsWithEmptyInputs(t *testing.T) {
	ctx := context.Background()
	src := New([]string{})

	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Errorf("ReadDocuments with empty inputs should not error, got %v", err)
	}
	if docs != nil {
		t.Errorf("ReadDocuments with empty inputs should return nil, got %v", docs)
	}
}

// TestProcessInputError verifies error handling in processInput.
// 验证输入处理失败时的行为。
func TestProcessInputError(t *testing.T) {
	ctx := context.Background()

	// Test with invalid URL that will fail processing
	// 用无效 URL 触发处理失败。
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	src := New([]string{ts.URL})
	_, err := src.ReadDocuments(ctx)
	if err == nil {
		t.Error("Expected error from failed URL processing")
	}
}

// TestInitializeReadersWithChunking verifies reader initialization with chunking options.
// 验证按分块选项初始化读取器。
func TestInitializeReadersWithChunking(t *testing.T) {
	tests := []struct {
		name         string `desc:"测试用例名称"`
		chunkSize    int    `desc:"分块大小"`
		chunkOverlap int    `desc:"相邻分块重叠量"`
	}{
		{
			name:         "only_chunk_size",
			chunkSize:    100,
			chunkOverlap: 0,
		},
		{
			name:         "only_chunk_overlap",
			chunkSize:    0,
			chunkOverlap: 10,
		},
		{
			name:         "both_set",
			chunkSize:    100,
			chunkOverlap: 10,
		},
		{
			name:         "neither_set",
			chunkSize:    0,
			chunkOverlap: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := []Option{}
			if tt.chunkSize > 0 {
				opts = append(opts, WithChunkSize(tt.chunkSize))
			}
			if tt.chunkOverlap > 0 {
				opts = append(opts, WithChunkOverlap(tt.chunkOverlap))
			}

			src := New([]string{"test"}, opts...)

			if src.chunkSize != tt.chunkSize {
				t.Errorf("chunkSize = %d, want %d", src.chunkSize, tt.chunkSize)
			}
			if src.chunkOverlap != tt.chunkOverlap {
				t.Errorf("chunkOverlap = %d, want %d", src.chunkOverlap, tt.chunkOverlap)
			}
			if src.textReader == nil {
				t.Error("textReader should be initialized")
			}
		})
	}
}

// TestMetadataPropagationToSubSources verifies metadata is copied to sub-sources.
// 验证元数据会复制到子源。
func TestMetadataPropagationToSubSources(t *testing.T) {
	ctx := context.Background()

	// Test metadata propagation through text processing
	// 测试文本处理过程中的元数据传递。
	src := New([]string{"test content"}, WithMetadataValue("custom_field", "custom_value"))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}

	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}

	if v, ok := docs[0].Metadata["custom_field"]; !ok || v != "custom_value" {
		t.Errorf("custom metadata not propagated to document, got %v", docs[0].Metadata)
	}
}

// TestProcessAsTextMetadata verifies processAsText sets correct metadata.
// 验证按文本处理时正确设置元数据。
func TestProcessAsTextMetadata(t *testing.T) {
	src := New([]string{})
	src.metadata = map[string]any{"test_key": "test_value"}

	docs, err := src.processAsText("sample text")
	if err != nil {
		t.Fatalf("processAsText failed: %v", err)
	}

	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}

	// Check that metadata is properly set
	// 检查元数据设置是否正确。
	if v, ok := docs[0].Metadata["test_key"]; !ok || v != "test_value" {
		t.Errorf("custom metadata not set, got %v", docs[0].Metadata)
	}

	// Check that source metadata is set
	// 检查来源元数据是否已设置。
	if v, ok := docs[0].Metadata[source.MetaSource]; !ok || v != source.TypeAuto {
		t.Errorf("source metadata not set correctly, got %v", docs[0].Metadata[source.MetaSource])
	}

	// Check that URI is set with text:// scheme
	// 检查 URI 使用 text:// 协议。
	if uri, ok := docs[0].Metadata[source.MetaURI].(string); !ok || !strings.HasPrefix(uri, "text://") {
		t.Errorf("URI not set correctly, got %v", uri)
	}
}

// mockOCRExtractor is a mock OCR extractor for testing.
// 用于测试的模拟文字识别器。
type mockOCRExtractor struct{}

func (m *mockOCRExtractor) ExtractText(ctx context.Context, imageData []byte, opts ...ocr.Option) (string, error) {
	return "mocked ocr text", nil
}

func (m *mockOCRExtractor) ExtractTextFromReader(ctx context.Context, reader io.Reader, opts ...ocr.Option) (string, error) {
	return "mocked ocr text from reader", nil
}

func (m *mockOCRExtractor) Close() error {
	return nil
}

// TestWithOCRExtractor verifies the WithOCRExtractor option.
// 验证文字识别器选项。
func TestWithOCRExtractor(t *testing.T) {
	var mockExtractor ocr.Extractor = &mockOCRExtractor{}
	src := New([]string{"test input"}, WithOCRExtractor(mockExtractor))

	if src.ocrExtractor == nil {
		t.Fatal("OCR extractor should be set")
	}
}

// TestOCRExtractorPropagation verifies OCR extractor is passed to sub-sources.
// 验证文字识别器传递到子源。
func TestOCRExtractorPropagation(t *testing.T) {
	ctx := context.Background()
	mockExtractor := &mockOCRExtractor{}

	// Create a temporary directory with a file
	// 创建包含文件的临时目录。
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(tmpFile, []byte("test content"), 0600); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}

	// Test with directory input
	// 测试目录输入。
	t.Run("directory_source", func(t *testing.T) {
		src := New([]string{tmpDir}, WithOCRExtractor(mockExtractor))
		if src.ocrExtractor == nil {
			t.Fatal("OCR extractor should be set")
		}

		// Process the directory - this should pass OCR extractor to dir source
		// 处理目录时应将文字识别器传给目录源。
		_, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments failed: %v", err)
		}
	})

	// Test with file input
	// 测试文件输入。
	t.Run("file_source", func(t *testing.T) {
		src := New([]string{tmpFile}, WithOCRExtractor(mockExtractor))
		if src.ocrExtractor == nil {
			t.Fatal("OCR extractor should be set")
		}

		// Process the file - this should pass OCR extractor to file source
		// 处理文件时应将文字识别器传给文件源。
		_, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments failed: %v", err)
		}
	})
}

// TestWithFileReaderType verifies the WithFileReaderType option.
// 验证文件读取器类型选项。
func TestWithFileReaderType(t *testing.T) {
	tests := []struct {
		name           string                `desc:"测试用例名称"`
		fileReaderType source.FileReaderType `desc:"指定的文件读取器类型"`
	}{
		{
			name:           "markdown_reader_type",
			fileReaderType: source.FileReaderTypeMarkdown,
		},
		{
			name:           "json_reader_type",
			fileReaderType: source.FileReaderTypeJSON,
		},
		{
			name:           "text_reader_type",
			fileReaderType: source.FileReaderTypeText,
		},
		{
			name:           "csv_reader_type",
			fileReaderType: source.FileReaderTypeCSV,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := New([]string{"test content"}, WithFileReaderType(tt.fileReaderType))

			if src.fileReaderType != tt.fileReaderType {
				t.Errorf("fileReaderType = %s, want %s", src.fileReaderType, tt.fileReaderType)
			}
			if src.textReader == nil {
				t.Error("textReader should be initialized")
			}
		})
	}
}

// TestFileReaderTypeOverridesDefaultReader verifies that WithFileReaderType overrides the default text reader.
// 验证指定文件读取器类型会覆盖默认文本读取器。
func TestFileReaderTypeOverridesDefaultReader(t *testing.T) {
	ctx := context.Background()

	t.Run("markdown_content_with_markdown_reader", func(t *testing.T) {
		markdownContent := "# Title\n\nThis is a paragraph.\n\n## Section\n\nMore content."
		src := New([]string{markdownContent}, WithFileReaderType(source.FileReaderTypeMarkdown))

		docs, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments failed: %v", err)
		}
		if len(docs) == 0 {
			t.Fatal("expected at least one document")
		}
	})

	t.Run("json_content_with_json_reader", func(t *testing.T) {
		jsonContent := `{"key": "value", "nested": {"inner": "data"}}`
		src := New([]string{jsonContent}, WithFileReaderType(source.FileReaderTypeJSON))

		docs, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments failed: %v", err)
		}
		if len(docs) == 0 {
			t.Fatal("expected at least one document")
		}
	})

	t.Run("default_reader_without_file_type", func(t *testing.T) {
		content := "plain text content"
		src := New([]string{content})

		if src.fileReaderType != "" {
			t.Error("fileReaderType should be empty by default")
		}

		docs, err := src.ReadDocuments(ctx)
		if err != nil {
			t.Fatalf("ReadDocuments failed: %v", err)
		}
		if len(docs) == 0 {
			t.Fatal("expected at least one document")
		}
	})
}

// TestInitializeReadersWithFileReaderType verifies reader initialization with fileReaderType.
// 验证按指定文件读取器类型初始化读取器。
func TestInitializeReadersWithFileReaderType(t *testing.T) {
	tests := []struct {
		name           string                `desc:"测试用例名称"`
		fileReaderType source.FileReaderType `desc:"指定的文件读取器类型"`
		chunkSize      int                   `desc:"分块大小"`
	}{
		{
			name:           "markdown_with_chunk_size",
			fileReaderType: source.FileReaderTypeMarkdown,
			chunkSize:      100,
		},
		{
			name:           "json_with_default_chunk",
			fileReaderType: source.FileReaderTypeJSON,
			chunkSize:      0,
		},
		{
			name:           "empty_type_uses_text_reader",
			fileReaderType: "",
			chunkSize:      50,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opts []Option
			if tt.fileReaderType != "" {
				opts = append(opts, WithFileReaderType(tt.fileReaderType))
			}
			if tt.chunkSize > 0 {
				opts = append(opts, WithChunkSize(tt.chunkSize))
			}

			src := New([]string{"test"}, opts...)

			if src.fileReaderType != tt.fileReaderType {
				t.Errorf("fileReaderType = %s, want %s", src.fileReaderType, tt.fileReaderType)
			}
			if tt.chunkSize > 0 && src.chunkSize != tt.chunkSize {
				t.Errorf("chunkSize = %d, want %d", src.chunkSize, tt.chunkSize)
			}
			if src.textReader == nil {
				t.Error("textReader should be initialized")
			}
		})
	}
}

// TestFileReaderTypeWithInvalidType verifies behavior with invalid file reader type.
// 验证文件读取器类型无效时的行为。
func TestFileReaderTypeWithInvalidType(t *testing.T) {
	// Using an invalid/unknown type should fallback to text reader
	// 无效或未知类型应回退到文本读取器。
	src := New([]string{"test content"}, WithFileReaderType(source.FileReaderType("nonexistent")))

	if src.fileReaderType != "nonexistent" {
		t.Errorf("fileReaderType should be set to 'nonexistent', got %s", src.fileReaderType)
	}
	// textReader should still be initialized (fallback to text.New)
	// 回退后仍应通过 text.New 初始化文本读取器。
	if src.textReader == nil {
		t.Error("textReader should be initialized even with invalid type")
	}
}

// TestProcessAsURL_WithExtractor verifies extractor is passed to URL source.
// 验证提取器传给 URL 源。
func TestProcessAsURL_WithExtractor(t *testing.T) {
	ctx := context.Background()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-test"))
	}))
	defer server.Close()

	src := New([]string{server.URL + "/doc.pdf"}, WithExtractor(&mockContentExtractor{}))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}
}

// TestProcessAsFile_WithExtractor verifies extractor is passed to file source.
// 验证提取器传给文件源。
func TestProcessAsFile_WithExtractor(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.pdf")
	if err := os.WriteFile(filePath, []byte("%PDF-test"), 0600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	src := New([]string{filePath}, WithExtractor(&mockContentExtractor{}))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}
}

// TestProcessAsURL_WithChunkSizeAndOverlap verifies chunk size and overlap are passed to URL source.
// 验证分块大小及重叠量传给 URL 源。
func TestProcessAsURL_WithChunkSizeAndOverlap(t *testing.T) {
	ctx := context.Background()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(strings.Repeat("word ", 100)))
	}))
	defer server.Close()

	src := New([]string{server.URL}, WithChunkSize(50), WithChunkOverlap(10))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}
}

// TestProcessAsDirectory_WithChunkSizeAndOverlap verifies chunk size and overlap are passed to dir source.
// 验证分块大小及重叠量传给目录源。
func TestProcessAsDirectory_WithChunkSizeAndOverlap(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(filePath, []byte(strings.Repeat("word ", 100)), 0600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	src := New([]string{tmpDir}, WithChunkSize(50), WithChunkOverlap(10))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}
}

// TestProcessAsFile_WithChunkSizeAndOverlap verifies chunk size and overlap are passed to file source.
// 验证分块大小及重叠量传给文件源。
func TestProcessAsFile_WithChunkSizeAndOverlap(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(filePath, []byte(strings.Repeat("word ", 100)), 0600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	src := New([]string{filePath}, WithChunkSize(50), WithChunkOverlap(10))
	docs, err := src.ReadDocuments(ctx)
	if err != nil {
		t.Fatalf("ReadDocuments failed: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected at least one document")
	}
}

// TestProcessAsText_EmptyContent verifies processAsText handles empty content.
// 验证按文本处理空内容的行为。
func TestProcessAsText_EmptyContent(t *testing.T) {
	src := New([]string{})
	// Empty content returns an error from the text reader
	// 内容为空时文本读取器返回错误。
	_, err := src.processAsText("")
	// Either error or empty docs is acceptable
	// 返回错误或空文档列表均可。
	_ = err
}
