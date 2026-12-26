package huggingface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/embedder"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

// TestEmbedderInterface verifies that our Embedder implements the interface.
// 验证嵌入器实现了所需接口。
func TestEmbedderInterface(t *testing.T) {
	var _ embedder.Embedder = (*Embedder)(nil)
}

// TestNew tests the constructor with various options.
// 测试构造函数的不同配置选项。
func TestNew(t *testing.T) {
	const (
		testURL    = "http://test.com"
		testDims   = 2048
		testEmbed  = EmbedAll
		testPrompt = "testPrompt"
	)
	testClient := &http.Client{
		Timeout: 30 * time.Second,
	}

	type args struct {
		opts []Option `desc:"配置选项"`
	}
	tests := []struct {
		name string    `desc:"测试用例名称"`
		args args      `desc:"调用参数"`
		want *Embedder `desc:"预期结果"`
	}{
		{
			name: "default initialization",
			args: args{opts: nil},
			want: &Embedder{
				baseURL:             DefaultBaseURL,
				dimensions:          DefaultDimensions,
				truncationDirection: TruncateRight,
				embedRoute:          EmbedDefault,
				client:              http.DefaultClient,
				serverAddress:       strPtr("localhost"),
				serverPort:          intPtr(8080),
			},
		},
		{
			name: "single option - base URL",
			args: args{opts: []Option{WithBaseURL(testURL)}},
			want: &Embedder{
				baseURL:             testURL,
				dimensions:          DefaultDimensions,
				truncationDirection: TruncateRight,
				embedRoute:          EmbedDefault,
				client:              http.DefaultClient,
				serverAddress:       strPtr("test.com"),
				serverPort:          intPtr(80),
			},
		},
		{
			name: "multiple options combination",
			args: args{opts: []Option{
				WithBaseURL(testURL),
				WithDimensions(testDims),
				WithNormalize(true),
				WithPromptName(testPrompt),
				WithTruncate(true),
				WithTruncationDirection(TruncateLeft),
				WithEmbedRoute(testEmbed),
				WithClient(testClient),
			}},
			want: &Embedder{
				baseURL:             testURL,
				dimensions:          testDims,
				normalize:           true,
				promptName:          testPrompt,
				truncate:            true,
				truncationDirection: TruncateLeft,
				embedRoute:          testEmbed,
				client:              testClient,
				serverAddress:       strPtr("test.com"),
				serverPort:          intPtr(80),
			},
		},
		{
			name: "override options order",
			args: args{opts: []Option{
				WithTruncationDirection(TruncateRight),
				WithTruncationDirection(TruncateLeft),
			}},
			want: &Embedder{
				baseURL:             DefaultBaseURL,
				dimensions:          DefaultDimensions,
				truncationDirection: TruncateLeft,
				embedRoute:          EmbedDefault,
				client:              http.DefaultClient,
				serverAddress:       strPtr("localhost"),
				serverPort:          intPtr(8080),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.args.opts...)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("New() = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// TestGetDimensions tests the GetDimensions method.
// 测试获取向量维数。
func TestGetDimensions(t *testing.T) {
	tests := []struct {
		name       string `desc:"测试用例名称"`
		dimensions int    `desc:"向量维数"`
	}{
		{"default dimensions", DefaultDimensions},
		{"custom dimensions", 512},
		{"large dimensions", 3072},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := New(WithDimensions(tt.dimensions))
			if got := e.GetDimensions(); got != tt.dimensions {
				t.Errorf("GetDimensions() = %d, want %d", got, tt.dimensions)
			}
		})
	}
}

// TestGetEmbeddingValidation tests input validation.
// 测试嵌入输入校验。
func TestGetEmbeddingValidation(t *testing.T) {
	e := New()
	ctx := context.Background()

	// Test empty text.
	// 测试空文本。
	_, err := e.GetEmbedding(ctx, "")
	if err == nil {
		t.Error("expected error for empty text, got nil")
	}

	// Test empty text with usage.
	// 测试请求用量信息时输入空文本。
	_, _, err = e.GetEmbeddingWithUsage(ctx, "")
	if err == nil {
		t.Error("expected error for empty text with usage, got nil")
	}
}

func TestEmbedder_GetEmbedding(t *testing.T) {
	// Prepare fake server.
	// 准备模拟服务。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Respond only to embeddings endpoint.
		// 只响应嵌入接口请求。
		if strings.HasSuffix(r.URL.Path, string(EmbedDefault)) {
			w.Header().Set("Content-Type", "application/json")
			rsp := [][]float64{{0.1, 0.2, 0.3}}
			_ = json.NewEncoder(w).Encode(rsp)
		} else if strings.HasSuffix(r.URL.Path, string(EmbedAll)) {
			w.Header().Set("Content-Type", "application/json")
			rsp := [][][]float64{{{0.1, 0.2, 0.3}}}
			_ = json.NewEncoder(w).Encode(rsp)
		}
	}))
	defer srv.Close()

	emb := New(
		WithBaseURL(srv.URL),
		WithDimensions(3),
	)

	vec, err := emb.GetEmbedding(context.Background(), "hello")
	if err != nil {
		t.Fatalf("GetEmbedding err: %v", err)
	}
	if len(vec) != 3 || vec[0] != 0.1 {
		t.Fatalf("unexpected embedding vector: %v", vec)
	}

	// Test GetEmbeddingWithUsage.
	// 测试生成向量并获取用量。
	vec2, usage, err := emb.GetEmbeddingWithUsage(context.Background(), "hi")
	if err != nil || len(vec2) != 3 || usage == nil {
		t.Fatalf("GetEmbeddingWithUsage failed")
	}

	// Empty text should return error.
	// 输入空文本时应返回错误。
	if _, err := emb.GetEmbedding(context.Background(), ""); err == nil {
		t.Fatalf("expected error for empty text")
	}

	emb2 := New(
		WithBaseURL(srv.URL),
		WithEmbedRoute(EmbedAll),
	)
	if _, err := emb2.GetEmbedding(context.Background(), "test"); err != nil {
		t.Fatalf("ada embedding failed: %v", err)
	}

	// Test alternate encoding format path.
	// 测试另一种编码格式的处理路径。
	emb3 := New(
		WithBaseURL(srv.URL),
		WithEmbedRoute("/error_path"),
	)
	if _, err := emb3.GetEmbedding(context.Background(), "world"); err == nil {
		t.Fatal("error path not failed")
	}

}

func TestGetEmbeddingResponseValidation(t *testing.T) {
	// Prepare fake server.
	// 准备模拟服务。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Respond only to embeddings endpoint.
		// 只响应嵌入接口请求。
		if strings.HasSuffix(r.URL.Path, string(EmbedDefault)) {
			w.Header().Set("Content-Type", "application/json")
			var rsp [][]float64
			_ = json.NewEncoder(w).Encode(rsp)
		} else if strings.HasSuffix(r.URL.Path, string(EmbedAll)) {
			w.Header().Set("Content-Type", "application/json")
			rsp := [][][]float64{{{}}}
			_ = json.NewEncoder(w).Encode(rsp)
		}
	}))
	defer srv.Close()
	emb := New(
		WithBaseURL(srv.URL),
	)
	if _, err := emb.GetEmbedding(context.Background(), "hello"); err != nil {
		t.Fatalf("expected error for empty response")
	}

	emb2 := New(
		WithBaseURL(srv.URL),
		WithEmbedRoute(EmbedAll),
	)
	if _, err := emb2.GetEmbedding(context.Background(), "hello"); err != nil {
		t.Fatalf("received empty embedding vector from text embedding interface API")
	}
}
