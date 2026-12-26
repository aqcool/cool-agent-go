package source

import (
	"context"
	"io"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
	"github.com/stretchr/testify/require"
)

type mockChunkingStrategy struct{}

// ... existing code ...
// 此处为已有代码。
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

type mockReader struct {
	exts []string `desc:"文件扩展名列表"`
}

func (m *mockReader) ReadFromReader(string, io.Reader) ([]*document.Document, error) {
	return nil, nil
}

func (m *mockReader) ReadFromFile(string) ([]*document.Document, error) {
	return nil, nil
}

func (m *mockReader) ReadFromURL(string) ([]*document.Document, error) {
	return nil, nil
}

func (m *mockReader) Name() string {
	return "mock"
}

func (m *mockReader) SupportedExtensions() []string {
	return m.exts
}

func currentFileTypeForTest(ext, fileType string) string {
	for _, registeredExt := range reader.GetRegisteredExtensions() {
		if registeredExt == ext {
			return fileType
		}
	}
	return "text"
}

func TestWithTransformers(t *testing.T) {
	t1 := &mockTransformer{}
	t2 := &mockTransformer{}

	config := &ReaderConfig{}
	opt := WithTransformers(t1, t2)
	opt(config)

	require.Len(t, config.transformers, 2)
}

func (m *mockChunkingStrategy) Chunk(doc *document.Document) ([]*document.Document, error) {
	return []*document.Document{doc}, nil
}

type mockOCRExtractor struct{}

func (m *mockOCRExtractor) ExtractText(ctx context.Context, imageData []byte, opts ...ocr.Option) (string, error) {
	return "mock-text", nil
}

func (m *mockOCRExtractor) ExtractTextFromReader(ctx context.Context, reader io.Reader, opts ...ocr.Option) (string, error) {
	return "mock-text", nil
}

func (m *mockOCRExtractor) Close() error {
	return nil
}

func TestGetFileType(t *testing.T) {
	goFileType := currentFileTypeForTest(".go", "go")
	pythonFileType := currentFileTypeForTest(".py", "python")
	cases := []struct {
		path string `desc:"路径"`
		want string `desc:"预期结果"`
	}{
		{"data.txt", "text"},
		{"foo.pdf", "pdf"},
		{"note.md", "markdown"},
		{"info.json", "json"},
		{"sheet.csv", "csv"},
		{"doc.docx", "docx"},
		{"main.go", goFileType},
		{"service.py", pythonFileType},
		{"unknown.bin", "text"},
	}

	for _, c := range cases {
		got := GetFileType(c.path)
		require.Equal(t, c.want, got, "path %s", c.path)
	}
}

func TestGetFileTypeUnknownExtension(t *testing.T) {
	// Test files with unknown extensions that should fallback to text
	// 测试未知扩展名回退到文本类型。
	unknownExtCases := []struct {
		name string `desc:"测试用例名称"`
		path string `desc:"路径"`
		want string `desc:"预期结果"`
	}{
		{"log_with_numeric_suffix", "app.log.123213", "text"},
		{"log_with_date_suffix", "app.log.20250121", "text"},
		{"multiple_dots", "app.service.log.1", "text"},
		{"unknown_extension", "data.xyz", "text"},
		{"no_extension", "Makefile", "text"},
		{"empty_extension", "file.", "text"},
		{"log_file", "app.log", "text"},
	}

	for _, c := range unknownExtCases {
		t.Run(c.name, func(t *testing.T) {
			got := GetFileType(c.path)
			require.Equal(t, c.want, got, "path %s should be treated as text", c.path)
		})
	}
}

func TestGetFileTypeAllExtensions(t *testing.T) {
	goFileType := currentFileTypeForTest(".go", "go")
	pythonFileType := currentFileTypeForTest(".py", "python")
	// Test all supported extensions via GetFileType function
	// 通过文件类型检测函数测试所有支持的扩展名。
	cases := []struct {
		ext  string `desc:"文件扩展名"`
		want string `desc:"预期结果"`
	}{
		{".txt", "text"},
		{".text", "text"},
		{".html", "text"},
		{".htm", "text"},
		{".pdf", "pdf"},
		{".md", "markdown"},
		{".markdown", "markdown"},
		{".json", "json"},
		{".csv", "csv"},
		{".docx", "docx"},
		{".doc", "docx"},
		{".go", goFileType},
		{".py", pythonFileType},
	}

	for _, c := range cases {
		t.Run(c.ext, func(t *testing.T) {
			got := GetFileType("file" + c.ext)
			require.Equal(t, c.want, got, "extension %s should map to %s", c.ext, c.want)
		})
	}
}

func TestGetFileTypeFromContentType(t *testing.T) {
	goFileType := currentFileTypeForTest(".go", "go")
	pythonFileType := currentFileTypeForTest(".py", "python")
	cases := []struct {
		contentType string `desc:"内容类型"`
		fileName    string `desc:"文件名"`
		want        string `desc:"预期结果"`
	}{
		// Content type based detection
		// 按内容类型检测。
		{"text/html; charset=utf-8", "", "text"},
		{"text/plain", "", "text"},
		{"text/plain; charset=utf-8", "", "text"},
		{"application/json", "", "json"},
		{"application/json; charset=utf-8", "", "json"},
		{"text/csv", "", "csv"},
		{"application/pdf", "", "pdf"},
		{"text/x-go", "", goFileType},
		{"application/x-go", "", goFileType},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "", "docx"},

		// File extension based detection
		// 按文件扩展名检测。
		{"", "file.md", "markdown"},
		{"", "file.markdown", "markdown"},
		{"", "file.txt", "text"},
		{"", "file.text", "text"},
		{"", "file.html", "text"},
		{"", "file.htm", "text"},
		{"", "file.json", "json"},
		{"", "file.csv", "csv"},
		{"", "file.pdf", "pdf"},
		{"", "file.docx", "docx"},
		{"", "file.doc", "docx"},
		{"", "file.go", goFileType},
		{"", "file.py", pythonFileType},
		{"", "fallback.unknown", "text"},

		// Content type takes precedence over file extension
		// 内容类型优先于扩展名。
		{"application/json", "file.txt", "json"},
		{"text/csv", "file.json", "csv"},
	}

	for _, c := range cases {
		got := GetFileTypeFromContentType(c.contentType, c.fileName)
		require.Equal(t, c.want, got, "ctype %s fname %s", c.contentType, c.fileName)
	}
}

func TestGetFileTypeGoWhenReaderRegistered(t *testing.T) {
	reader.RegisterReader([]string{".go"}, func(opts ...reader.Option) reader.Reader {
		return &mockReader{exts: []string{".go"}}
	})

	require.Equal(t, "go", GetFileType("main.go"))
	require.Equal(t, "go", GetFileTypeFromContentType("text/x-go", ""))
	require.Equal(t, "go", GetFileTypeFromContentType("", "main.go"))
}

func TestGetFileTypePythonWhenReaderRegistered(t *testing.T) {
	reader.RegisterReader([]string{".py"}, func(opts ...reader.Option) reader.Reader {
		return &mockReader{exts: []string{".py"}}
	})

	require.Equal(t, "python", GetFileType("service.py"))
	require.Equal(t, "python", GetFileTypeFromContentType("", "service.py"))
}

func TestGetFileTypeFromContentTypeUnknownExtension(t *testing.T) {
	// Test files with unknown extensions when content type is not available
	// 测试缺少内容类型且扩展名未知的文件。
	unknownExtCases := []struct {
		name        string `desc:"测试用例名称"`
		contentType string `desc:"内容类型"`
		fileName    string `desc:"文件名"`
		want        string `desc:"预期结果"`
	}{
		{"log_with_numeric_suffix", "", "app.log.123213", "text"},
		{"log_with_date_suffix", "", "app.log.20250121", "text"},
		{"unknown_extension", "", "data.xyz", "text"},
		{"no_extension", "", "Makefile", "text"},
		{"unknown_content_type_fallback", "application/octet-stream", "file.bin", "text"},
	}

	for _, c := range unknownExtCases {
		t.Run(c.name, func(t *testing.T) {
			got := GetFileTypeFromContentType(c.contentType, c.fileName)
			require.Equal(t, c.want, got)
		})
	}
}

func TestGetReadersWithChunkConfig(t *testing.T) {
	readersDefault := GetReaders()
	readers := GetReadersWithChunkConfig(128, 16)

	// Ensure reader keys match.
	// 确保读取器键一致。
	require.Equal(t, len(readersDefault), len(readers))

	// Verify that requesting zero config returns default map object count.
	// 验证零值配置返回的映射条目数与默认值一致。
	readersZero := GetReadersWithChunkConfig(0, 0)
	require.Equal(t, len(readersDefault), len(readersZero))
}

func TestGetReadersDefaultRegistration(t *testing.T) {
	readers := GetReaders()

	require.Contains(t, readers, "proto")
}

func TestWithChunkSize(t *testing.T) {
	config := &ReaderConfig{}
	opt := WithChunkSize(100)
	opt(config)

	require.Equal(t, 100, config.chunkSize)
}

func TestWithChunkOverlap(t *testing.T) {
	config := &ReaderConfig{}
	opt := WithChunkOverlap(20)
	opt(config)

	require.Equal(t, 20, config.chunkOverlap)
}

func TestWithCustomChunkingStrategy(t *testing.T) {
	var _ chunking.Strategy = (*mockChunkingStrategy)(nil)

	strategy := &mockChunkingStrategy{}
	config := &ReaderConfig{}
	opt := WithCustomChunkingStrategy(strategy)
	opt(config)

	require.Equal(t, strategy, config.customChunkingStrategy)
}

func TestWithOCRExtractor(t *testing.T) {
	extractor := &mockOCRExtractor{}
	config := &ReaderConfig{}
	opt := WithOCRExtractor(extractor)
	opt(config)

	require.Equal(t, extractor, config.ocrExtractor)
}

func TestGetReaders_WithOptions(t *testing.T) {
	t.Run("with chunk size", func(t *testing.T) {
		readers := GetReaders(WithChunkSize(200))
		require.NotNil(t, readers)
	})

	t.Run("with chunk overlap", func(t *testing.T) {
		readers := GetReaders(WithChunkOverlap(50))
		require.NotNil(t, readers)
	})

	t.Run("with custom strategy", func(t *testing.T) {
		strategy := &mockChunkingStrategy{}
		readers := GetReaders(WithCustomChunkingStrategy(strategy))
		require.NotNil(t, readers)
	})

	t.Run("with OCR extractor", func(t *testing.T) {
		extractor := &mockOCRExtractor{}
		readers := GetReaders(WithOCRExtractor(extractor))
		require.NotNil(t, readers)
	})

	t.Run("with transformers", func(t *testing.T) {
		t1 := &mockTransformer{}
		readers := GetReaders(WithTransformers(t1))
		require.NotNil(t, readers)
	})

	t.Run("with multiple options", func(t *testing.T) {
		readers := GetReaders(
			WithChunkSize(300),
			WithChunkOverlap(30),
			WithCustomChunkingStrategy(&mockChunkingStrategy{}),
			WithOCRExtractor(&mockOCRExtractor{}),
			WithTransformers(&mockTransformer{}),
		)
		require.NotNil(t, readers)
	})
}

func TestBuildReaderOptions(t *testing.T) {
	t.Run("empty config", func(t *testing.T) {
		config := &ReaderConfig{}
		opts := buildReaderOptions(config)
		require.Empty(t, opts)
	})

	t.Run("with chunk size", func(t *testing.T) {
		config := &ReaderConfig{chunkSize: 100}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("with chunk overlap", func(t *testing.T) {
		config := &ReaderConfig{chunkOverlap: 20}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("with custom strategy", func(t *testing.T) {
		config := &ReaderConfig{customChunkingStrategy: &mockChunkingStrategy{}}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("with OCR extractor", func(t *testing.T) {
		config := &ReaderConfig{ocrExtractor: &mockOCRExtractor{}}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("with transformers", func(t *testing.T) {
		config := &ReaderConfig{transformers: []transform.Transformer{&mockTransformer{}}}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("with all options", func(t *testing.T) {
		config := &ReaderConfig{
			chunkSize:              100,
			chunkOverlap:           20,
			customChunkingStrategy: &mockChunkingStrategy{},
			ocrExtractor:           &mockOCRExtractor{},
			transformers:           []transform.Transformer{&mockTransformer{}},
		}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 5)
	})

	t.Run("zero chunk size not included", func(t *testing.T) {
		config := &ReaderConfig{chunkSize: 0, chunkOverlap: 20}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("zero chunk overlap not included", func(t *testing.T) {
		config := &ReaderConfig{chunkSize: 100, chunkOverlap: 0}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 1)
	})

	t.Run("negative chunk config forwarded", func(t *testing.T) {
		config := &ReaderConfig{chunkSize: -1, chunkOverlap: -1}
		opts := buildReaderOptions(config)
		require.Len(t, opts, 2)
	})
}

func TestResolveFileType(t *testing.T) {
	tests := []struct {
		name         string `desc:"测试用例名称"`
		overrideType string `desc:"手动指定的类型"`
		detectedType string `desc:"自动检测的类型"`
		expected     string `desc:"预期结果"`
	}{
		{"override takes precedence", "json", "text", "json"},
		{"empty override uses detected", "", "markdown", "markdown"},
		{"both empty returns empty", "", "", ""},
		{"override with empty detected", "csv", "", "csv"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ResolveFileType(tt.overrideType, tt.detectedType)
			require.Equal(t, tt.expected, result)
		})
	}
}
