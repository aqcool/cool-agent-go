package gemini

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"google.golang.org/genai"
)

// TestEmbedderInterface verifies that our Embedder implements the interface.
// 验证嵌入器实现了所需接口。
func TestEmbedderInterface(t *testing.T) {
	var _ embedder.Embedder = (*Embedder)(nil)
}

// TestNewEmbedder tests the constructor with various options.
// 用不同选项测试嵌入器构造函数。
func TestNewEmbedder(t *testing.T) {
	tests := []struct {
		name     string    `desc:"测试用例名称"`
		opts     []Option  `desc:"配置选项"`
		expected *Embedder `desc:"预期结果"`
	}{
		{
			name: "default options",
			opts: []Option{WithAPIKey("test-key")},
			expected: &Embedder{
				model:      DefaultModel,
				dimensions: DefaultDimensions,
				taskType:   DefaultTaskType,
				role:       DefaultRole,
				apiKey:     "test-key",
			},
		},
		{
			name: "custom options",
			opts: []Option{
				WithModel(ModelGeminiEmbeddingExp0307),
				WithDimensions(3072),
				WithTaskType(TaskTypeSemanticSimilarity),
				WithRole(genai.RoleUser),
				WithAPIKey("test-key"),
			},
			expected: &Embedder{
				model:      ModelGeminiEmbeddingExp0307,
				dimensions: 3072,
				taskType:   TaskTypeSemanticSimilarity,
				role:       genai.RoleUser,
				apiKey:     "test-key",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e, err := New(ctx, tt.opts...)
			if err != nil {
				t.Fatalf("New failed: %v", err)
			}
			if e.model != tt.expected.model {
				t.Errorf("expected model %s, got %s", tt.expected.model, e.model)
			}
			if e.dimensions != tt.expected.dimensions {
				t.Errorf("expected dimensions %d, got %d", tt.expected.dimensions, e.dimensions)
			}
			if e.taskType != tt.expected.taskType {
				t.Errorf("expected taskType %s, got %s", tt.expected.taskType, e.taskType)
			}
			if e.role != tt.expected.role {
				t.Errorf("expected role %s, got %s", tt.expected.role, e.role)
			}
			if e.apiKey != tt.expected.apiKey {
				t.Errorf("expected apiKey %s, got %s", tt.expected.apiKey, e.apiKey)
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
			e, err := New(
				context.Background(),
				WithAPIKey("test-key"),
				WithDimensions(tt.dimensions),
			)
			if err != nil {
				t.Fatalf("New failed: %v", err)
			}
			if got := e.GetDimensions(); got != tt.dimensions {
				t.Errorf("GetDimensions() = %d, want %d", got, tt.dimensions)
			}
		})
	}
}

// TestGetEmbeddingValidation tests input validation.
// 测试嵌入输入校验。
func TestGetEmbeddingValidation(t *testing.T) {
	ctx := context.Background()
	e, err := New(ctx, WithAPIKey("test-key"))
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	// Test empty text.
	// 测试空文本。
	_, err = e.GetEmbedding(ctx, "")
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
	// Prepare fake Gemini server.
	// 准备模拟 Gemini 服务。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Respond only to embeddings endpoint.
		// 只响应嵌入接口请求。
		if !strings.HasPrefix(r.URL.Path, "/embeddings") {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		rsp := map[string]any{
			"embeddings": []map[string]any{
				{
					"values": []float64{0.1, 0.2, 0.3},
				},
			},
			"metadata": map[string]any{"billable_character_count": 10},
		}
		_ = json.NewEncoder(w).Encode(rsp)
	}))
	defer srv.Close()

	emb, err := New(
		context.Background(),
		WithAPIKey("dummy"),
		WithModel(ModelGeminiEmbeddingExp0307),
		WithDimensions(3),
		WithClientOptions(&genai.ClientConfig{
			HTTPOptions: genai.HTTPOptions{
				BaseURL: srv.URL + "/embeddings",
			},
		}),
	)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	vec, err := emb.GetEmbedding(context.Background(), "hello")
	if err != nil {
		t.Fatalf("GetEmbedding err: %v", err)
	}
	if len(vec) != 3 || math.Abs(vec[0]-0.1) > 1e-3 {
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
}

func TestAPIKeyPriority(t *testing.T) {
	ctx := context.Background()
	t.Run("WithClientOptions", func(t *testing.T) {
		os.Setenv(GoogleAPIKeyEnv, "key1")
		defer os.Unsetenv(GoogleAPIKeyEnv)

		e, err := New(
			ctx,
			WithAPIKey("key2"),
			WithClientOptions(&genai.ClientConfig{APIKey: "key3"}),
		)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		if e.clientOptions.APIKey != "key3" {
			t.Errorf("expected apiKey %s, got %s", "key3", e.clientOptions.APIKey)
		}
	})
	t.Run("WithAPIKey", func(t *testing.T) {
		os.Setenv(GoogleAPIKeyEnv, "key1")
		defer os.Unsetenv(GoogleAPIKeyEnv)

		e, err := New(
			ctx,
			WithAPIKey("key2"),
		)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		if e.apiKey != "key2" {
			t.Errorf("expected apiKey %s, got %s", "key2", e.apiKey)
		}
	})
	t.Run("Env", func(t *testing.T) {
		os.Setenv(GoogleAPIKeyEnv, "key1")
		defer os.Unsetenv(GoogleAPIKeyEnv)

		e, err := New(ctx)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		if e.apiKey != "key1" {
			t.Errorf("expected apiKey %s, got %s", "key1", e.apiKey)
		}
	})
}

// TestGetEmbedding_DimensionsOverflow tests dimensions overflow handling
// 测试维数溢出的处理。
func TestGetEmbedding_DimensionsOverflow(t *testing.T) {
	t.Run("dimensions exceeds MaxInt32", func(t *testing.T) {
		ctx := context.Background()
		e, err := New(ctx, WithAPIKey("test-key"), WithDimensions(math.MaxInt32+1))
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		_, err = e.GetEmbedding(ctx, "test")
		if err == nil {
			t.Error("Expected error for dimensions exceeding MaxInt32")
		}
		if !strings.Contains(err.Error(), "out of range") {
			t.Errorf("Expected 'out of range' error, got: %v", err)
		}
	})

	t.Run("dimensions below MinInt32", func(t *testing.T) {
		ctx := context.Background()
		e, err := New(ctx, WithAPIKey("test-key"), WithDimensions(math.MinInt32-1))
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		_, err = e.GetEmbedding(ctx, "test")
		if err == nil {
			t.Error("Expected error for dimensions below MinInt32")
		}
		if !strings.Contains(err.Error(), "out of range") {
			t.Errorf("Expected 'out of range' error, got: %v", err)
		}
	})
}

// TestGetEmbedding_EmptyResponse tests handling of empty embedding responses
// 测试嵌入响应为空的情况。
func TestGetEmbedding_EmptyResponse(t *testing.T) {
	t.Run("empty embeddings array", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			rsp := map[string]any{
				"embeddings": []map[string]any{},
			}
			_ = json.NewEncoder(w).Encode(rsp)
		}))
		defer srv.Close()

		emb, err := New(
			context.Background(),
			WithAPIKey("dummy"),
			WithClientOptions(&genai.ClientConfig{
				HTTPOptions: genai.HTTPOptions{
					BaseURL: srv.URL + "/embeddings",
				},
			}),
		)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		vec, err := emb.GetEmbedding(context.Background(), "test")
		if err != nil {
			t.Fatalf("GetEmbedding should not return error for empty embeddings: %v", err)
		}
		if len(vec) != 0 {
			t.Errorf("Expected empty embedding, got length %d", len(vec))
		}
	})

	t.Run("empty values array", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			rsp := map[string]any{
				"embeddings": []map[string]any{
					{"values": []float64{}},
				},
			}
			_ = json.NewEncoder(w).Encode(rsp)
		}))
		defer srv.Close()

		emb, err := New(
			context.Background(),
			WithAPIKey("dummy"),
			WithClientOptions(&genai.ClientConfig{
				HTTPOptions: genai.HTTPOptions{
					BaseURL: srv.URL + "/embeddings",
				},
			}),
		)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		vec, err := emb.GetEmbedding(context.Background(), "test")
		if err != nil {
			t.Fatalf("GetEmbedding should not return error for empty values: %v", err)
		}
		if len(vec) != 0 {
			t.Errorf("Expected empty embedding, got length %d", len(vec))
		}
	})
}

// TestGetEmbeddingWithUsage_EmptyResponse tests handling of empty responses with usage.
// 测试获取用量时收到空响应的情况。
func TestGetEmbeddingWithUsage_EmptyResponse(t *testing.T) {
	t.Run("empty embeddings array with usage", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			rsp := map[string]any{
				"embeddings": []map[string]any{},
				"metadata": map[string]any{
					"billableCharacterCount": 10,
				},
			}
			_ = json.NewEncoder(w).Encode(rsp)
		}))
		defer srv.Close()

		emb, err := New(
			context.Background(),
			WithAPIKey("dummy"),
			WithClientOptions(&genai.ClientConfig{
				HTTPOptions: genai.HTTPOptions{
					BaseURL: srv.URL + "/embeddings",
				},
			}),
		)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		vec, _, err := emb.GetEmbeddingWithUsage(context.Background(), "test")
		if err != nil {
			t.Fatalf("GetEmbeddingWithUsage should not return error: %v", err)
		}
		if len(vec) != 0 {
			t.Errorf("Expected empty embedding, got length %d", len(vec))
		}
	})

	t.Run("empty values array with usage", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			rsp := map[string]any{
				"embeddings": []map[string]any{
					{"values": []float64{}},
				},
				"metadata": map[string]any{
					"billableCharacterCount": 10,
				},
			}
			_ = json.NewEncoder(w).Encode(rsp)
		}))
		defer srv.Close()

		emb, err := New(
			context.Background(),
			WithAPIKey("dummy"),
			WithClientOptions(&genai.ClientConfig{
				HTTPOptions: genai.HTTPOptions{
					BaseURL: srv.URL + "/embeddings",
				},
			}),
		)
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		vec, _, err := emb.GetEmbeddingWithUsage(context.Background(), "test")
		if err != nil {
			t.Fatalf("GetEmbeddingWithUsage should not return error: %v", err)
		}
		if len(vec) != 0 {
			t.Errorf("Expected empty embedding, got length %d", len(vec))
		}
	})
}
