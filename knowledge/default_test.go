package knowledge

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/loader"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
)

func TestConvertToIntIgnoresNilValues(t *testing.T) {
	if value, ok := convertToInt(nil); ok || value != 0 {
		t.Fatalf("convertToInt(nil) = %d, %v; want 0, false", value, ok)
	}
	if value, ok := convertToInt("<nil>"); ok || value != 0 {
		t.Fatalf("convertToInt(\"<nil>\") = %d, %v; want 0, false", value, ok)
	}
	var p *int
	if value, ok := convertToInt(p); ok || value != 0 {
		t.Fatalf("convertToInt((*int)(nil)) = %d, %v; want 0, false", value, ok)
	}
}

// mockSource is a simple mock source for testing.
// 测试用的简易模拟知识源。
type mockSource struct {
	name     string `desc:"名称"`
	docCount int    `desc:"文档数量"`
}

func (m *mockSource) Name() string {
	return m.name
}

func (m *mockSource) Type() string {
	return "mock"
}

func (m *mockSource) ReadDocuments(ctx context.Context) ([]*document.Document, error) {
	docs := make([]*document.Document, m.docCount)
	for i := 0; i < m.docCount; i++ {
		docs[i] = &document.Document{
			ID:      fmt.Sprintf("doc-%d", i),
			Name:    fmt.Sprintf("Document %d", i),
			Content: fmt.Sprintf("Content for document %d", i),
			Metadata: map[string]any{
				// Categories: cat-0, cat-1, cat-2
				// 类别为 cat-0、cat-1 和 cat-2。
				"category": fmt.Sprintf("cat-%d", i%3),
				// Levels: 1, 2
				// 级别为 1 和 2。
				"level":               i%2 + 1,
				source.MetaSourceName: "test",
				source.MetaURI:        "test-uri",
				source.MetaChunkIndex: i,
			},
		}
	}
	return docs, nil
}

func (m *mockSource) SourceID() string {
	return "test"
}

func (m *mockSource) GetMetadata() map[string]any {
	return map[string]any{
		"name":     []string{m.name},
		"docCount": []any{m.docCount},
		"type":     []string{"mock"},
		"category": []string{"test", "demo"},
	}
}

type stableSyncSource struct {
	name     string               `desc:"名称"`
	docs     []*document.Document `desc:"文档列表"`
	metadata map[string]any       `desc:"元数据"`
}

func (s *stableSyncSource) Name() string {
	return s.name
}

func (s *stableSyncSource) Type() string {
	return "mock"
}

func (s *stableSyncSource) ReadDocuments(ctx context.Context) ([]*document.Document, error) {
	return s.docs, nil
}

func (s *stableSyncSource) SourceID() string {
	return s.name
}

func (s *stableSyncSource) GetMetadata() map[string]any {
	if s.metadata == nil {
		return map[string]any{
			"type": []string{"mock"},
		}
	}
	return s.metadata
}

func newStableSyncTestDocument(uri string, chunkIndex int, content string) *document.Document {
	return &document.Document{
		ID:      fmt.Sprintf("seed-%s-%d", uri, chunkIndex),
		Name:    uri,
		Content: content,
		Metadata: map[string]any{
			source.MetaSourceName: "stable-source",
			source.MetaURI:        uri,
			source.MetaChunkIndex: chunkIndex,
		},
	}
}

// TestBuiltinKnowledge_LoadOptions is redundant with TestLoadOptions, removed
// 已删除与 TestLoadOptions 重复的导入选项测试。

func TestBuiltinKnowledge_LoadNoSources(t *testing.T) {
	// Create a knowledge instance with no sources.
	// 创建未配置知识源的实例。
	kb := New()
	kb.vectorStore = &stubVectorStore{}
	// Add embedder to ensure consistency
	// 添加嵌入器以保证配置一致。
	kb.embedder = stubEmbedder{}

	ctx := context.Background()

	// Should not fail when there are no sources.
	// 没有知识源时不应报错。
	err := kb.Load(ctx)
	if err != nil {
		t.Errorf("Load with no sources failed: %v", err)
	}
}

func TestBuiltinKnowledge_SourcesReturnsShallowClone(t *testing.T) {
	srcA := &mockSource{name: "source-a"}
	srcB := &mockSource{name: "source-b"}
	kb := &BuiltinKnowledge{
		sources: []source.Source{srcA, srcB},
	}

	cloned := kb.Sources()
	if len(cloned) != 2 {
		t.Fatalf("len(cloned) = %d, want 2", len(cloned))
	}
	if cloned[0] != srcA || cloned[1] != srcB {
		t.Fatalf("Sources() returned unexpected slice contents: %#v", cloned)
	}

	cloned[0] = &mockSource{name: "mutated"}
	if kb.sources[0] != srcA {
		t.Fatalf("mutating cloned slice should not replace original source")
	}
}

func TestStatsAddAndAvg(t *testing.T) {
	buckets := []int{10, 20, 30}
	ss := loader.NewStats(buckets)

	sizes := []int{5, 15, 25, 35}
	for _, sz := range sizes {
		ss.Add(sz, buckets)
	}

	if ss.TotalDocs != len(sizes) {
		t.Fatalf("expected TotalDocs %d, got %d", len(sizes), ss.TotalDocs)
	}

	if ss.MinSize != 5 {
		t.Fatalf("expected MinSize 5, got %d", ss.MinSize)
	}

	if ss.MaxSize != 35 {
		t.Fatalf("expected MaxSize 35, got %d", ss.MaxSize)
	}

	wantAvg := float64(5+15+25+35) / 4
	if got := ss.Avg(); got != wantAvg {
		t.Fatalf("unexpected avg: want %.2f, got %.2f", wantAvg, got)
	}
}

func TestCalcETA(t *testing.T) {
	start := time.Now().Add(-5 * time.Second)
	eta := calcETA(start, 5, 10)
	// ETA should be roughly 5s because processed 50% in 5s.
	// 5 秒处理了一半，预计还需约 5 秒。
	if eta < 4*time.Second || eta > 6*time.Second {
		t.Fatalf("unexpected ETA: %v", eta)
	}
}

func TestStatsLog(t *testing.T) {
	buckets := []int{10}
	ss := loader.NewStats(buckets)
	ss.Add(5, buckets)

	// Ensure Log does not panic.
	// 确认记录日志不会引发恐慌。
	ss.Log(buckets)
}

// stubEmbedder returns a fixed embedding.
// 返回固定嵌入向量的测试替身。

type stubEmbedder struct{}

func (stubEmbedder) GetEmbedding(ctx context.Context, text string) ([]float64, error) {
	return []float64{1, 2, 3}, nil
}
func (stubEmbedder) GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error) {
	return []float64{1, 2, 3}, nil, nil
}
func (stubEmbedder) GetDimensions() int { return 3 }

// stubVectorStore stores whether Add was invoked.
// 记录是否调用过 Add 的模拟向量存储。

type stubVectorStore struct {
	added atomic.Bool `desc:"已添加的记录"`
}

func (s *stubVectorStore) Add(ctx context.Context, doc *document.Document, emb []float64) error {
	s.added.Store(true)
	return nil
}
func (*stubVectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	return nil, nil, nil
}
func (*stubVectorStore) Update(ctx context.Context, doc *document.Document, emb []float64) error {
	return nil
}
func (*stubVectorStore) Delete(ctx context.Context, id string) error { return nil }
func (*stubVectorStore) DeleteByFilter(
	ctx context.Context,
	opts ...vectorstore.DeleteOption) error {
	return nil
}
func (*stubVectorStore) GetMetadata(ctx context.Context, opts ...vectorstore.GetMetadataOption) (map[string]vectorstore.DocumentMetadata, error) {
	return nil, nil
}
func (*stubVectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	return 0, nil
}
func (*stubVectorStore) Search(ctx context.Context, q *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	return nil, nil
}
func (*stubVectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	return 0, nil
}
func (*stubVectorStore) Close() error { return nil }

// TestConversationMessageTypes verifies that knowledge and retriever use the same type.
// 验证知识库与检索器使用同一会话消息类型。
func TestConversationMessageTypes(t *testing.T) {
	// Create a knowledge ConversationMessage
	// 创建知识库的会话消息。
	kmsg := ConversationMessage{Role: "user", Content: "hi", Timestamp: 1}

	// Should be directly assignable to retriever.ConversationMessage
	// This test ensures they're the same type (via type alias to internal/types)
	// 应可直接赋给检索器的会话消息类型，验证两者是同一类型的别名。
	var rmsg retriever.ConversationMessage = kmsg

	if rmsg.Role != "user" || rmsg.Content != "hi" || rmsg.Timestamp != 1 {
		t.Fatalf("unexpected message after assignment: %+v", rmsg)
	}
}

func TestCalcETA_Boundaries(t *testing.T) {
	if d := calcETA(time.Now(), 0, 0); d != 0 {
		t.Fatalf("expected 0 duration when processed 0, got %v", d)
	}
}

func TestAddDocument_EmbedderStore(t *testing.T) {
	kb := &BuiltinKnowledge{}
	kb.embedder = stubEmbedder{}
	store := &stubVectorStore{}
	kb.vectorStore = store

	doc := &document.Document{ID: "id", Content: "text"}
	if err := kb.addDocument(context.Background(), doc); err != nil {
		t.Fatalf("addDocument returned error: %v", err)
	}
	if !store.added.Load() {
		t.Fatalf("expected vector store Add to be called")
	}
}

// Test configuration options using table-driven tests
// 用表驱动测试验证配置选项。
func TestConfigurationOptions(t *testing.T) {
	tests := []struct {
		name    string                                                   `desc:"测试用例名称"`
		setupFn func() (*BuiltinKnowledge, func(*BuiltinKnowledge) bool) `desc:"测试初始化函数"`
	}{
		{
			name: "WithVectorStore",
			setupFn: func() (*BuiltinKnowledge, func(*BuiltinKnowledge) bool) {
				store := &stubVectorStore{}
				kb := New(WithVectorStore(store))
				validator := func(kb *BuiltinKnowledge) bool {
					return kb.vectorStore == store
				}
				return kb, validator
			},
		},
		{
			name: "WithEmbedder",
			setupFn: func() (*BuiltinKnowledge, func(*BuiltinKnowledge) bool) {
				embedder := stubEmbedder{}
				kb := New(WithEmbedder(embedder))
				validator := func(kb *BuiltinKnowledge) bool {
					return kb.embedder != nil
				}
				return kb, validator
			},
		},
		{
			name: "WithQueryEnhancer",
			setupFn: func() (*BuiltinKnowledge, func(*BuiltinKnowledge) bool) {
				mockEnhancer := &mockQueryEnhancer{}
				kb := New(WithQueryEnhancer(mockEnhancer))
				validator := func(kb *BuiltinKnowledge) bool {
					return kb.queryEnhancer != nil
				}
				return kb, validator
			},
		},
		{
			name: "WithReranker",
			setupFn: func() (*BuiltinKnowledge, func(*BuiltinKnowledge) bool) {
				mockReranker := &mockReranker{}
				kb := New(WithReranker(mockReranker))
				validator := func(kb *BuiltinKnowledge) bool {
					return kb.reranker != nil
				}
				return kb, validator
			},
		},
		{
			name: "WithRetriever",
			setupFn: func() (*BuiltinKnowledge, func(*BuiltinKnowledge) bool) {
				mockRetriever := &mockRetriever{}
				kb := New(WithRetriever(mockRetriever))
				validator := func(kb *BuiltinKnowledge) bool {
					return kb.retriever == mockRetriever
				}
				return kb, validator
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb, validator := tt.setupFn()
			if !validator(kb) {
				t.Errorf("%s did not set the component correctly", tt.name)
			}
		})
	}
}

// Test load options using table-driven tests
// 用表驱动测试验证导入选项。
func TestLoadOptions(t *testing.T) {
	tests := []struct {
		name        string                   `desc:"测试用例名称"`
		setupKB     func() *BuiltinKnowledge `desc:"初始化测试知识库"`
		loadOptions []LoadOption             `desc:"导入选项"`
		expectError bool                     `desc:"是否预期报错"`
	}{
		{
			name: "WithShowStats_enabled",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: 1}}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = stubEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{WithShowStats(true)},
			expectError: false,
		},
		{
			name: "WithShowStats_disabled",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: 1}}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = stubEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{WithShowStats(false)},
			expectError: false,
		},
		{
			name: "WithSourceConcurrency",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{
					&mockSource{name: "test1", docCount: 1},
					&mockSource{name: "test2", docCount: 1},
				}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = stubEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{WithSourceConcurrency(2)},
			expectError: false,
		},
		{
			name: "WithDocConcurrency",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: 2}}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = stubEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{WithDocConcurrency(2)},
			expectError: false,
		},
		{
			name: "WithEmbeddingBatchSize",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: 3}}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = &recordingBatchEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{WithEmbeddingBatchSize(2)},
			expectError: false,
		},
		{
			name: "WithRecreate",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: 1}}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = stubEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{WithRecreate(true)},
			expectError: false,
		},
		{
			name: "MultipleOptions",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: 2}}))
				kb.vectorStore = &stubVectorStore{}
				kb.embedder = stubEmbedder{}
				return kb
			},
			loadOptions: []LoadOption{
				WithShowStats(true),
				WithSourceConcurrency(1),
				WithDocConcurrency(1),
				WithShowProgress(true),
				WithProgressStepSize(1),
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := tt.setupKB()
			err := kb.Load(context.Background(), tt.loadOptions...)

			if tt.expectError && err == nil {
				t.Errorf("Expected error but got none")
			}
			if !tt.expectError && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
		})
	}
}

// Test Search functionality using table-driven tests
// 用表驱动测试验证搜索功能。
func TestBuiltinKnowledge_SearchTableDriven(t *testing.T) {
	tests := []struct {
		name           string                   `desc:"测试用例名称"`
		setupKB        func() *BuiltinKnowledge `desc:"初始化测试知识库"`
		request        *SearchRequest           `desc:"请求参数"`
		expectError    bool                     `desc:"是否预期报错"`
		expectedErrMsg string                   `desc:"预期错误消息"`
		validateResult func(*SearchResult) bool `desc:"结果校验函数"`
	}{
		{
			name: "no_retriever_configured",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{}
			},
			request:        &SearchRequest{Query: "test"},
			expectError:    true,
			expectedErrMsg: "retriever not configured",
		},
		{
			name: "successful_search",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					retriever: &mockRetriever{
						result: &retriever.Result{
							Documents: []*retriever.RelevantDocument{
								{
									Document: &document.Document{
										ID:      "doc1",
										Content: "test content",
									},
									Score: 0.9,
								},
							},
						},
					},
				}
			},
			request: &SearchRequest{
				Query:      "test query",
				MaxResults: 5,
				MinScore:   0.5,
			},
			expectError: false,
			validateResult: func(result *SearchResult) bool {
				return result.Text == "test content" && result.Score == 0.9
			},
		},
		{
			name: "no_results_found",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					retriever: &mockRetriever{
						result: &retriever.Result{Documents: []*retriever.RelevantDocument{}},
					},
				}
			},
			request:        &SearchRequest{Query: "test"},
			expectError:    true,
			expectedErrMsg: "no relevant documents found",
		},
		{
			name: "retriever_error",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					retriever: &mockRetriever{
						err: fmt.Errorf("retriever error"),
					},
				}
			},
			request:        &SearchRequest{Query: "test"},
			expectError:    true,
			expectedErrMsg: "retrieval failed",
		},
		{
			name: "search_with_query_enhancer",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					queryEnhancer: &mockQueryEnhancer{
						result: &query.Enhanced{Enhanced: "enhanced query"},
					},
					retriever: &mockRetriever{
						result: &retriever.Result{
							Documents: []*retriever.RelevantDocument{
								{
									Document: &document.Document{
										ID:      "doc1",
										Content: "enhanced content",
									},
									Score: 0.8,
								},
							},
						},
					},
				}
			},
			request: &SearchRequest{
				Query: "original query",
				History: []ConversationMessage{
					{Role: "user", Content: "previous message", Timestamp: 123},
				},
				UserID:    "user123",
				SessionID: "session456",
			},
			expectError: false,
			validateResult: func(result *SearchResult) bool {
				return result.Text == "enhanced content" && result.Score == 0.8
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := tt.setupKB()
			result, err := kb.Search(context.Background(), tt.request)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.expectedErrMsg) {
					t.Errorf("Expected error containing '%s', got: %v", tt.expectedErrMsg, err)
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
					return
				}
				if tt.validateResult != nil && !tt.validateResult(result) {
					t.Errorf("Result validation failed for test case: %s", tt.name)
				}
			}
		})
	}
}

func TestBuiltinKnowledge_Search_FilterOnlyDefaultsToFilterMode(t *testing.T) {
	mockRet := &mockRetriever{
		result: &retriever.Result{
			Documents: []*retriever.RelevantDocument{
				{
					Document: &document.Document{ID: "doc1", Content: "test content"},
					Score:    1,
				},
			},
		},
	}
	kb := &BuiltinKnowledge{retriever: mockRet}

	_, err := kb.Search(context.Background(), &SearchRequest{
		SearchFilter: &SearchFilter{
			Metadata: map[string]any{"category": "test"},
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if mockRet.lastReq == nil {
		t.Fatal("expected retriever request to be recorded")
	}
	if mockRet.lastReq.SearchMode != vectorstore.SearchModeFilter {
		t.Fatalf("expected search mode %d, got %d", vectorstore.SearchModeFilter, mockRet.lastReq.SearchMode)
	}
	if mockRet.lastReq.Filter == nil || mockRet.lastReq.Filter.Metadata["category"] != "test" {
		t.Fatal("expected metadata filter to be forwarded to retriever")
	}
}

func TestBuiltinKnowledge_Search_WithQueryKeepsExplicitSearchMode(t *testing.T) {
	mockRet := &mockRetriever{
		result: &retriever.Result{
			Documents: []*retriever.RelevantDocument{
				{
					Document: &document.Document{ID: "doc1", Content: "test content"},
					Score:    1,
				},
			},
		},
	}
	kb := &BuiltinKnowledge{retriever: mockRet}

	_, err := kb.Search(context.Background(), &SearchRequest{
		Query:      "test query",
		SearchMode: vectorstore.SearchModeHybrid,
		SearchFilter: &SearchFilter{
			Metadata: map[string]any{"category": "test"},
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if mockRet.lastReq == nil {
		t.Fatal("expected retriever request to be recorded")
	}
	if mockRet.lastReq.SearchMode != vectorstore.SearchModeHybrid {
		t.Fatalf("expected search mode %d, got %d", vectorstore.SearchModeHybrid, mockRet.lastReq.SearchMode)
	}
}

func TestHasSearchFilter(t *testing.T) {
	tests := []struct {
		name   string        `desc:"测试用例名称"`
		filter *SearchFilter `desc:"过滤条件"`
		want   bool          `desc:"预期结果"`
	}{
		{
			name:   "nil filter",
			filter: nil,
			want:   false,
		},
		{
			name:   "empty filter",
			filter: &SearchFilter{},
			want:   false,
		},
		{
			name: "document ids",
			filter: &SearchFilter{
				DocumentIDs: []string{"doc1"},
			},
			want: true,
		},
		{
			name: "metadata",
			filter: &SearchFilter{
				Metadata: map[string]any{"category": "test"},
			},
			want: true,
		},
		{
			name: "filter condition",
			filter: &SearchFilter{
				FilterCondition: &searchfilter.UniversalFilterCondition{
					Field:    "category",
					Operator: searchfilter.OperatorEqual,
					Value:    "test",
				},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasSearchFilter(tt.filter); got != tt.want {
				t.Fatalf("hasSearchFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

// Test Close functionality using table-driven tests
// 用表驱动测试验证关闭功能。
func TestBuiltinKnowledge_Close(t *testing.T) {
	tests := []struct {
		name           string                   `desc:"测试用例名称"`
		setupKB        func() *BuiltinKnowledge `desc:"初始化测试知识库"`
		expectError    bool                     `desc:"是否预期报错"`
		expectedErrMsg string                   `desc:"预期错误消息"`
	}{
		{
			name: "no_components",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{}
			},
			expectError: false,
		},
		{
			name: "successful_close",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					retriever:   &mockRetriever{},
					vectorStore: &stubVectorStore{},
				}
			},
			expectError: false,
		},
		{
			name: "vector_store_close_error",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					retriever:   &mockRetriever{},
					vectorStore: &errorVectorStore{},
				}
			},
			expectError:    true,
			expectedErrMsg: "failed to close vector store",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := tt.setupKB()
			err := kb.Close()

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.expectedErrMsg) {
					t.Errorf("Expected error containing '%s', got: %v", tt.expectedErrMsg, err)
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			}
		})
	}
}

// Test sequential loading
// 测试顺序导入。
func TestBuiltinKnowledge_LoadSequential(t *testing.T) {
	kb := New(WithSources([]source.Source{
		&mockSource{name: "test-source", docCount: 2},
	}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	// Force sequential loading by setting concurrency to 1
	// 将并发度设为 1 强制顺序导入。
	err := kb.Load(context.Background(),
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithShowStats(true),
		WithShowProgress(true),
		WithProgressStepSize(1))
	if err != nil {
		t.Errorf("Sequential load failed: %v", err)
	}
}

// Test convertQueryFilter
// 测试查询过滤条件转换。
func TestConvertQueryFilter(t *testing.T) {
	// Test nil filter
	// 测试空指针过滤器。
	result := convertQueryFilter(nil)
	if result != nil {
		t.Errorf("Expected nil result for nil input, got: %v", result)
	}

	// Test filter with data
	// 测试带数据的过滤器。
	filter := &SearchFilter{
		DocumentIDs: []string{"doc1", "doc2"},
		Metadata: map[string]any{
			"category": "test",
			"level":    1,
		},
	}

	result = convertQueryFilter(filter)
	if result == nil {
		t.Fatalf("Expected non-nil result")
	}
	if len(result.DocumentIDs) != 2 {
		t.Errorf("Expected 2 document IDs, got: %d", len(result.DocumentIDs))
	}
	if result.Metadata["category"] != "test" {
		t.Errorf("Expected category 'test', got: %v", result.Metadata["category"])
	}
}

// Test addDocument using table-driven tests
// 用表驱动测试验证添加文档。
func TestAddDocument(t *testing.T) {
	doc := &document.Document{ID: "id", Content: "text"}

	tests := []struct {
		name           string                   `desc:"测试用例名称"`
		setupKB        func() *BuiltinKnowledge `desc:"初始化测试知识库"`
		expectError    bool                     `desc:"是否预期报错"`
		expectedErrMsg string                   `desc:"预期错误消息"`
	}{
		{
			name: "embedder_error",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					embedder:    &errorEmbedder{},
					vectorStore: &stubVectorStore{},
				}
			},
			expectError:    true,
			expectedErrMsg: "failed to generate embedding",
		},
		{
			name: "vector_store_error",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					embedder:    stubEmbedder{},
					vectorStore: &errorVectorStore{},
				}
			},
			expectError:    true,
			expectedErrMsg: "failed to store embedding",
		},
		{
			name: "no_embedder_or_vectorstore",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{}
			},
			expectError:    true,
			expectedErrMsg: "vector store is not configured",
		},
		{
			name: "successful_add",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					embedder:    stubEmbedder{},
					vectorStore: &stubVectorStore{},
				}
			},
			expectError: false,
		},
		{
			name: "nil_embedder_with_vectorstore",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{
					embedder:    nil,
					vectorStore: &stubVectorStore{},
				}
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := tt.setupKB()
			err := kb.addDocument(context.Background(), doc)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.expectedErrMsg) {
					t.Errorf("Expected error containing '%s', got: %v", tt.expectedErrMsg, err)
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			}
		})
	}
}

// TestAddDocument_EmptyEmbedding tests adding document with empty embedding (for remote embedding)
// 测试远端生成向量时添加空嵌入的文档。
func TestAddDocument_EmptyEmbedding(t *testing.T) {
	doc := &document.Document{
		ID:      "test-doc",
		Content: "test content",
	}

	// Create a vector store that tracks the embedding it receives
	// 创建能记录收到的向量的存储。
	vs := &trackingVectorStore{}

	kb := &BuiltinKnowledge{
		// No embedder - should pass empty embedding
		// 未设置嵌入器时应传空向量。
		embedder:    nil,
		vectorStore: vs,
	}

	err := kb.addDocument(context.Background(), doc)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	// Verify that empty embedding was passed
	// 确认传入了空向量。
	if len(vs.lastEmbedding) != 0 {
		t.Errorf("Expected empty embedding, got length %d", len(vs.lastEmbedding))
	}
}

// trackingVectorStore is a mock vector store that tracks the last embedding it received
// 记录最近收到的向量的模拟存储。
type trackingVectorStore struct {
	lastEmbedding []float64 `desc:"最近生成的向量"`
}

func (t *trackingVectorStore) Add(ctx context.Context, doc *document.Document, embedding []float64) error {
	t.lastEmbedding = embedding
	return nil
}

func (t *trackingVectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	return nil, nil, nil
}

func (t *trackingVectorStore) Update(ctx context.Context, doc *document.Document, embedding []float64) error {
	return nil
}

func (t *trackingVectorStore) Delete(ctx context.Context, id string) error {
	return nil
}

func (t *trackingVectorStore) Search(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	return &vectorstore.SearchResult{}, nil
}

func (t *trackingVectorStore) DeleteByFilter(ctx context.Context, opts ...vectorstore.DeleteOption) error {
	return nil
}

func (t *trackingVectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	return 0, nil
}

func (t *trackingVectorStore) GetMetadata(ctx context.Context, opts ...vectorstore.GetMetadataOption) (map[string]vectorstore.DocumentMetadata, error) {
	return nil, nil
}

func (t *trackingVectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	return 0, nil
}

func (t *trackingVectorStore) Close() error {
	return nil
}

// containsString helper removed - use strings.Contains directly
// 已移除辅助函数，直接使用 strings.Contains。

// Mock implementations for testing
// 供测试使用的模拟实现。

type mockQueryEnhancer struct {
	result      *query.Enhanced `desc:"处理结果"`
	err         error           `desc:"错误"`
	lastRequest *query.Request  `desc:"最近一次请求"`
}

func (m *mockQueryEnhancer) EnhanceQuery(ctx context.Context, req *query.Request) (*query.Enhanced, error) {
	m.lastRequest = req
	return m.result, m.err
}

type mockReranker struct{}

func (m *mockReranker) Rerank(ctx context.Context, query *reranker.Query, results []*reranker.Result) ([]*reranker.Result, error) {
	return results, nil
}

type mockRetriever struct {
	result   *retriever.Result `desc:"处理结果"`
	err      error             `desc:"错误"`
	closeErr error             `desc:"关闭时返回的错误"`
	lastReq  *retriever.Query  `desc:"最近一次请求"`
}

func (m *mockRetriever) Retrieve(ctx context.Context, req *retriever.Query) (*retriever.Result, error) {
	m.lastReq = req
	return m.result, m.err
}

func (m *mockRetriever) Close() error {
	return m.closeErr
}

type errorEmbedder struct{}

func (e *errorEmbedder) GetEmbedding(ctx context.Context, text string) ([]float64, error) {
	return nil, fmt.Errorf("embedding error")
}

func (e *errorEmbedder) GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error) {
	return nil, nil, fmt.Errorf("embedding error")
}

func (e *errorEmbedder) GetDimensions() int {
	return 0
}

type errorVectorStore struct{}

func (e *errorVectorStore) Add(ctx context.Context, doc *document.Document, emb []float64) error {
	return fmt.Errorf("vector store error")
}

func (e *errorVectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	return nil, nil, fmt.Errorf("vector store error")
}

func (e *errorVectorStore) Update(ctx context.Context, doc *document.Document, emb []float64) error {
	return fmt.Errorf("vector store error")
}

func (e *errorVectorStore) Delete(ctx context.Context, id string) error {
	return fmt.Errorf("vector store error")
}

func (e *errorVectorStore) DeleteByFilter(
	ctx context.Context,
	opts ...vectorstore.DeleteOption) error {
	return fmt.Errorf("vector store error")
}

func (e *errorVectorStore) Search(ctx context.Context, q *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	return nil, fmt.Errorf("vector store error")
}

func (e *errorVectorStore) GetMetadata(ctx context.Context, opts ...vectorstore.GetMetadataOption) (map[string]vectorstore.DocumentMetadata, error) {
	return nil, fmt.Errorf("vector store error")
}

func (e *errorVectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	return 0, fmt.Errorf("vector store error")
}

func (e *errorVectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	return 0, fmt.Errorf("vector store error")
}

func (e *errorVectorStore) Close() error {
	return fmt.Errorf("vector store close error")
}

// syncMockVectorStore is a mock vector store with support for incremental sync testing
// 用于增量同步测试的模拟向量存储。
type syncMockVectorStore struct {
	documents    map[string]vectorstore.DocumentMetadata `desc:"文档列表"`
	deleteCalls  int                                     `desc:"删除调用记录"`
	addCalls     int                                     `desc:"添加调用记录"`
	getMetaCalls int                                     `desc:"读取元数据的调用记录"`
	// protect concurrent access to documents and counters
	// 保护对文档和计数器的并发访问。
	mu sync.RWMutex `desc:"保护共享状态的锁"`
}

func newSyncMockVectorStore() *syncMockVectorStore {
	return &syncMockVectorStore{
		documents: make(map[string]vectorstore.DocumentMetadata),
	}
}

func (s *syncMockVectorStore) Add(ctx context.Context, doc *document.Document, emb []float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addCalls++
	meta := vectorstore.DocumentMetadata{
		Metadata: doc.Metadata,
	}
	s.documents[doc.ID] = meta
	return nil
}

func (s *syncMockVectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	s.mu.RLock()
	meta, exists := s.documents[id]
	s.mu.RUnlock()
	if !exists {
		return nil, nil, nil
	}
	doc := &document.Document{
		ID:       id,
		Metadata: meta.Metadata,
	}
	return doc, []float64{1, 2, 3}, nil
}

func (s *syncMockVectorStore) Update(ctx context.Context, doc *document.Document, emb []float64) error {
	return nil
}

func (s *syncMockVectorStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	delete(s.documents, id)
	s.deleteCalls++
	s.mu.Unlock()
	return nil
}

func (s *syncMockVectorStore) DeleteByFilter(
	ctx context.Context,
	opts ...vectorstore.DeleteOption) error {
	s.mu.Lock()
	s.deleteCalls++
	config := &vectorstore.DeleteConfig{}
	for _, opt := range opts {
		opt(config)
	}

	if config.DeleteAll {
		s.documents = make(map[string]vectorstore.DocumentMetadata)
		s.mu.Unlock()
		return nil
	}

	for _, id := range config.DocumentIDs {
		delete(s.documents, id)
	}

	if config.Filter != nil {
		for id, meta := range s.documents {
			if sourceName, ok := meta.Metadata[source.MetaSourceName]; ok {
				if config.Filter[source.MetaSourceName] == sourceName {
					delete(s.documents, id)
				}
			}
		}
	}
	s.mu.Unlock()
	return nil
}

func (s *syncMockVectorStore) GetMetadata(ctx context.Context, opts ...vectorstore.GetMetadataOption) (map[string]vectorstore.DocumentMetadata, error) {
	s.mu.Lock()
	s.getMetaCalls++
	config := &vectorstore.GetMetadataConfig{}
	for _, opt := range opts {
		opt(config)
	}

	result := make(map[string]vectorstore.DocumentMetadata)
	for id, meta := range s.documents {
		if config.Filter != nil {
			if sourceName, ok := meta.Metadata[source.MetaSourceName]; ok {
				if config.Filter[source.MetaSourceName] == sourceName {
					result[id] = meta
				}
			}
		} else {
			result[id] = meta
		}
	}
	s.mu.Unlock()
	return result, nil
}

func (s *syncMockVectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	s.mu.RLock()
	n := len(s.documents)
	s.mu.RUnlock()
	return n, nil
}

func (s *syncMockVectorStore) Search(ctx context.Context, q *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	return nil, nil
}

func (s *syncMockVectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	return 0, nil
}

func (s *syncMockVectorStore) Close() error {
	return nil
}

// TestAddSource tests the AddSource functionality
// 测试添加知识源。
func TestBuiltinKnowledge_AddSource(t *testing.T) {
	tests := []struct {
		name        string `desc:"测试用例名称"`
		enableSync  bool   `desc:"是否启用同步"`
		expectError bool   `desc:"是否预期报错"`
	}{
		{
			name:        "with_sync_enabled",
			enableSync:  true,
			expectError: false,
		},
		{
			name:        "with_sync_disabled",
			enableSync:  false,
			expectError: false,
		},
		{
			name:        "duplicate_source",
			enableSync:  false,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := New(
				WithEnableSourceSync(tt.enableSync),
			)
			kb.vectorStore = newSyncMockVectorStore()
			kb.embedder = stubEmbedder{}

			// Add first source
			// 添加第一个源。
			src1 := &mockSource{name: "test-source", docCount: 2}
			err := kb.AddSource(context.Background(), src1)
			if err != nil {
				t.Fatalf("Failed to add first source: %v", err)
			}

			if tt.name == "duplicate_source" {
				// Try to add duplicate source
				// 尝试重复添加同一源。
				src2 := &mockSource{name: "test-source", docCount: 3}
				err = kb.AddSource(context.Background(), src2)
				if tt.expectError && err == nil {
					t.Error("Expected error when adding duplicate source, but got none")
				}
				if !tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			}

			// Verify source was added to internal list
			// 确认知识源已加入内部列表。
			if len(kb.sources) != 1 {
				t.Errorf("Expected 1 source, got %d", len(kb.sources))
			}
			if kb.sources[0].Name() != "test-source" {
				t.Errorf("Expected source name 'test-source', got '%s'", kb.sources[0].Name())
			}
		})
	}
}

// TestRemoveSource tests the RemoveSource functionality
// 测试移除知识源。
func TestBuiltinKnowledge_RemoveSource(t *testing.T) {
	tests := []struct {
		name        string `desc:"测试用例名称"`
		enableSync  bool   `desc:"是否启用同步"`
		expectError bool   `desc:"是否预期报错"`
	}{
		{
			name:        "with_sync_enabled",
			enableSync:  true,
			expectError: false,
		},
		{
			name:        "with_sync_disabled",
			enableSync:  false,
			expectError: false,
		},
		{
			name:        "nonexistent_source_sync_disabled",
			enableSync:  false,
			expectError: true,
		},
		{
			name:        "nonexistent_source_sync_enabled",
			enableSync:  true,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := New(
				WithEnableSourceSync(tt.enableSync),
			)
			store := newSyncMockVectorStore()
			kb.vectorStore = store
			kb.embedder = stubEmbedder{}

			// Add a source first
			// 先添加一个知识源。
			src := &mockSource{name: "test-source", docCount: 2}
			err := kb.AddSource(context.Background(), src)
			if err != nil {
				t.Fatalf("Failed to add source: %v", err)
			}

			if strings.Contains(tt.name, "nonexistent_source") {
				// Try to remove non-existent source
				// 尝试移除不存在的源。
				err = kb.RemoveSource(context.Background(), "nonexistent")
				if tt.expectError && err == nil {
					t.Error("Expected error when removing non-existent source, but got none")
				}
				if !tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			} else {
				// Remove the source
				// 移除该知识源。
				err = kb.RemoveSource(context.Background(), "test-source")
				if tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if !tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}

				// Verify source was removed from internal list
				// 确认已从内部列表移除该源。
				if len(kb.sources) != 0 {
					t.Errorf("Expected 0 sources, got %d", len(kb.sources))
				}

				// Verify vector store deletion was called
				// 确认调用过向量存储的删除方法。
				if store.deleteCalls == 0 {
					t.Error("Expected vector store deletion to be called")
				}
			}
		})
	}
}

// TestReloadSource tests the ReloadSource functionality
// 测试重新导入知识源。
func TestBuiltinKnowledge_ReloadSource(t *testing.T) {
	tests := []struct {
		name        string `desc:"测试用例名称"`
		enableSync  bool   `desc:"是否启用同步"`
		expectError bool   `desc:"是否预期报错"`
	}{
		{
			name:        "with_sync_enabled",
			enableSync:  true,
			expectError: false,
		},
		{
			name:        "with_sync_disabled",
			enableSync:  false,
			expectError: false,
		},
		{
			name:        "nonexistent_source_sync_disabled",
			enableSync:  false,
			expectError: true,
		},
		{
			name:        "nonexistent_source_sync_enabled",
			enableSync:  true,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := New(
				WithEnableSourceSync(tt.enableSync),
			)
			store := newSyncMockVectorStore()
			kb.vectorStore = store
			kb.embedder = stubEmbedder{}

			// Add a source first
			// 先添加一个知识源。
			src := &mockSource{name: "test-source", docCount: 2}
			err := kb.AddSource(context.Background(), src)
			if err != nil {
				t.Fatalf("Failed to add source: %v", err)
			}

			if strings.Contains(tt.name, "nonexistent_source") {
				// Try to reload non-existent source
				// 尝试重新导入不存在的源。
				err = kb.ReloadSource(context.Background(), &mockSource{name: "nonexistent", docCount: 1})
				if tt.expectError && err == nil {
					t.Error("Expected error when reloading non-existent source, but got none")
				}
				if !tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			} else {
				// Reload the source with different document count
				// 改变文档数量后重新导入该源。
				newSrc := &mockSource{name: "test-source", docCount: 3}
				err = kb.ReloadSource(context.Background(), newSrc)
				if tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if !tt.expectError && err != nil {
					t.Errorf("Unexpected error: %v", err)
				}

				// Verify source is still in the list
				// 确认源仍在列表中。
				if len(kb.sources) != 1 {
					t.Errorf("Expected 1 source, got %d", len(kb.sources))
				}
			}
		})
	}
}

// TestIncrementalSyncFunctions tests the incremental sync helper functions
// 测试增量同步辅助函数。
func TestIncrementalSyncFunctions(t *testing.T) {
	kb := New(WithEnableSourceSync(true))
	store := newSyncMockVectorStore()
	kb.vectorStore = store
	kb.embedder = stubEmbedder{}

	ctx := context.Background()

	// Test refreshSourceDocInfo
	// 测试刷新单个源的文档信息。
	err := kb.refreshSourceDocInfo(ctx, "test-source")
	if err != nil {
		t.Fatalf("refreshSourceDocInfo failed: %v", err)
	}

	// Test refreshAllDocInfo
	// 测试刷新全部文档信息。
	err = kb.refreshAllDocInfo(ctx)
	if err != nil {
		t.Fatalf("refreshAllDocInfo failed: %v", err)
	}

	// Test convertMetaToDocumentInfo
	// 测试元数据到文档信息的转换。
	meta := &vectorstore.DocumentMetadata{
		Metadata: map[string]any{
			source.MetaURI:        "test://uri",
			source.MetaSourceName: "test-source",
			source.MetaChunkIndex: 0,
		},
	}
	docInfo := convertMetaToDocumentInfo("doc-1", meta)
	if docInfo.URI != "test://uri" {
		t.Errorf("Expected URI 'test://uri', got '%s'", docInfo.URI)
	}
	if docInfo.SourceName != "test-source" {
		t.Errorf("Expected SourceName 'test-source', got '%s'", docInfo.SourceName)
	}
	if docInfo.ChunkIndex != 0 {
		t.Errorf("Expected ChunkIndex 0, got %d", docInfo.ChunkIndex)
	}

	// Test rebuildDocumentInfo
	// 测试重建文档信息。
	kb.cacheMetaInfo = map[string]BuiltinDocumentInfo{
		"doc-1": docInfo,
	}
	kb.rebuildDocumentInfo()

	if len(kb.cacheURIInfo["test://uri"]) != 1 {
		t.Errorf("Expected 1 document in cacheURIInfo, got %d", len(kb.cacheURIInfo["test://uri"]))
	}
	if len(kb.cacheSourceInfo["test-source"]) != 1 {
		t.Errorf("Expected 1 document in cacheSourceInfo, got %d", len(kb.cacheSourceInfo["test-source"]))
	}

	// Test generateDocumentID
	// 测试生成文档标识。
	docID := generateDocumentID("test-source", "test://uri", "content", 0, map[string]any{"key": "value"})
	if docID == "" {
		t.Error("generateDocumentID returned empty string")
	}

	// Test shouldProcessDocument
	// 测试判断是否应处理文档。
	doc := &document.Document{
		ID:      docID,
		Content: "content",
		Metadata: map[string]any{
			source.MetaURI:        "test://uri",
			source.MetaSourceName: "test-source",
			source.MetaChunkIndex: 0,
		},
	}
	shouldProcess, err := kb.shouldProcessDocument(doc)
	if err != nil {
		t.Fatalf("shouldProcessDocument failed: %v", err)
	}
	if !shouldProcess {
		t.Error("Expected document to be processed")
	}

	// Test cleanupOrphanDocuments
	// 测试清理失去来源的文档。
	err = kb.cleanupOrphanDocuments(ctx)
	if err != nil {
		t.Fatalf("cleanupOrphanDocuments failed: %v", err)
	}

	// Test clearVectorStoreMetadata
	// 测试清空向量存储元数据缓存。
	kb.clearVectorStoreMetadata()
	if len(kb.cacheMetaInfo) != 0 {
		t.Error("Expected cacheMetaInfo to be cleared")
	}
}

// TestConvertMetaToDocumentInfo_EdgeCases tests convertMetaToDocumentInfo with various edge cases
// 测试元数据转换为文档信息时的多种边界情况。
func TestConvertMetaToDocumentInfo_EdgeCases(t *testing.T) {
	tests := []struct {
		name     string                                `desc:"测试用例名称"`
		docID    string                                `desc:"文档标识"`
		meta     *vectorstore.DocumentMetadata         `desc:"元数据"`
		validate func(*testing.T, BuiltinDocumentInfo) `desc:"校验函数"`
	}{
		{
			name:  "missing_uri",
			docID: "doc-1",
			meta: &vectorstore.DocumentMetadata{
				Metadata: map[string]any{
					source.MetaSourceName: "test-source",
					source.MetaChunkIndex: 0,
				},
			},
			validate: func(t *testing.T, info BuiltinDocumentInfo) {
				if info.URI != "" {
					t.Errorf("Expected empty URI, got '%s'", info.URI)
				}
			},
		},
		{
			name:  "missing_source_name",
			docID: "doc-2",
			meta: &vectorstore.DocumentMetadata{
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaChunkIndex: 1,
				},
			},
			validate: func(t *testing.T, info BuiltinDocumentInfo) {
				if info.SourceName != "" {
					t.Errorf("Expected empty SourceName, got '%s'", info.SourceName)
				}
			},
		},
		{
			name:  "missing_chunk_index",
			docID: "doc-3",
			meta: &vectorstore.DocumentMetadata{
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
				},
			},
			validate: func(t *testing.T, info BuiltinDocumentInfo) {
				if info.ChunkIndex != 0 {
					t.Errorf("Expected ChunkIndex 0, got %d", info.ChunkIndex)
				}
			},
		},
		{
			name:  "float64_chunk_index",
			docID: "doc-4",
			meta: &vectorstore.DocumentMetadata{
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
					source.MetaChunkIndex: float64(5),
				},
			},
			validate: func(t *testing.T, info BuiltinDocumentInfo) {
				if info.ChunkIndex != 5 {
					t.Errorf("Expected ChunkIndex 5, got %d", info.ChunkIndex)
				}
			},
		},
		{
			name:  "string_chunk_index",
			docID: "doc-5",
			meta: &vectorstore.DocumentMetadata{
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
					source.MetaChunkIndex: "10",
				},
			},
			validate: func(t *testing.T, info BuiltinDocumentInfo) {
				if info.ChunkIndex != 10 {
					t.Errorf("Expected ChunkIndex 10, got %d", info.ChunkIndex)
				}
			},
		},
		{
			name:  "invalid_chunk_index",
			docID: "doc-6",
			meta: &vectorstore.DocumentMetadata{
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
					source.MetaChunkIndex: "invalid",
				},
			},
			validate: func(t *testing.T, info BuiltinDocumentInfo) {
				if info.ChunkIndex != 0 {
					t.Errorf("Expected ChunkIndex 0, got %d", info.ChunkIndex)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := convertMetaToDocumentInfo(tt.docID, tt.meta)
			if info.DocumentID != tt.docID {
				t.Errorf("Expected DocumentID '%s', got '%s'", tt.docID, info.DocumentID)
			}
			if tt.validate != nil {
				tt.validate(t, info)
			}
		})
	}
}

// TestLoad_WithRecreate tests Load with recreate option
// 测试启用重建选项的导入操作。
func TestLoad_WithRecreate(t *testing.T) {
	kb := New(
		WithSources([]source.Source{
			&mockSource{name: "test-source", docCount: 3},
		}),
		WithEnableSourceSync(true),
	)
	store := newSyncMockVectorStore()
	kb.vectorStore = store
	kb.embedder = stubEmbedder{}

	ctx := context.Background()

	// Load first time with recreate
	// 首次导入时启用重建。
	err := kb.Load(ctx, WithRecreate(true))
	if err != nil {
		t.Fatalf("Load with recreate failed: %v", err)
	}

	// Verify documents were added
	// 确认文档已添加。
	count, err := store.Count(ctx)
	if err != nil {
		t.Fatalf("Count failed: %v", err)
	}
	if count != 3 {
		t.Errorf("Expected 3 documents, got %d", count)
	}

	// Load again with recreate
	// 再次启用重建并导入。
	err = kb.Load(ctx, WithRecreate(true))
	if err != nil {
		t.Fatalf("Second load with recreate failed: %v", err)
	}
}

// TestLoad_WithSync tests Load with sync enabled
// 测试启用同步时的导入行为。
func TestLoad_WithSync(t *testing.T) {
	kb := New(
		WithSources([]source.Source{
			&mockSource{name: "test-source", docCount: 2},
		}),
		WithEnableSourceSync(true),
	)
	store := newSyncMockVectorStore()
	kb.vectorStore = store
	kb.embedder = stubEmbedder{}

	ctx := context.Background()

	// Load first time
	// 首次导入。
	err := kb.Load(ctx)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	// Verify documents were added
	// 确认文档已添加。
	count, err := store.Count(ctx)
	if err != nil {
		t.Fatalf("Count failed: %v", err)
	}
	if count != 2 {
		t.Errorf("Expected 2 documents, got %d", count)
	}

	// Load again (should handle incremental sync)
	// 再次导入，应执行增量同步。
	err = kb.Load(ctx)
	if err != nil {
		t.Fatalf("Second load failed: %v", err)
	}
}

func TestLoad_WithSync_CleansDeletedDocumentsAcrossLoads(t *testing.T) {
	src := &stableSyncSource{
		name: "stable-source",
		docs: []*document.Document{
			newStableSyncTestDocument("a.md", 0, "content-a"),
			newStableSyncTestDocument("b.md", 0, "content-b"),
		},
		metadata: map[string]any{
			"type": []string{"mock"},
		},
	}

	kb := New(
		WithSources([]source.Source{src}),
		WithEnableSourceSync(true),
	)
	store := newSyncMockVectorStore()
	kb.vectorStore = store
	kb.embedder = stubEmbedder{}

	ctx := context.Background()

	if err := kb.Load(ctx); err != nil {
		t.Fatalf("first load failed: %v", err)
	}

	metas, err := store.GetMetadata(ctx)
	if err != nil {
		t.Fatalf("GetMetadata after first load failed: %v", err)
	}
	if len(metas) != 2 {
		t.Fatalf("after first load, got %d documents, want 2", len(metas))
	}

	src.docs = []*document.Document{
		newStableSyncTestDocument("a.md", 0, "content-a"),
	}

	if err := kb.Load(ctx); err != nil {
		t.Fatalf("second load failed: %v", err)
	}

	metas, err = store.GetMetadata(ctx)
	if err != nil {
		t.Fatalf("GetMetadata after second load failed: %v", err)
	}
	if len(metas) != 1 {
		t.Fatalf("after second load, got %d documents, want 1", len(metas))
	}

	for _, meta := range metas {
		uri, _ := meta.Metadata[source.MetaURI].(string)
		if uri != "a.md" {
			t.Fatalf("after second load, found unexpected remaining uri %q", uri)
		}
	}
}

// TestResetDocumentID tests resetDocumentID edge cases
// 测试重设文档标识的边界情况。
func TestResetDocumentID(t *testing.T) {
	src := &mockSource{name: "test-source", docCount: 1}

	tests := []struct {
		name        string             `desc:"测试用例名称"`
		doc         *document.Document `desc:"文档"`
		expectError bool               `desc:"是否预期报错"`
		errContains string             `desc:"错误消息应包含的文本"`
	}{
		{
			name: "nil_metadata",
			doc: &document.Document{
				ID:       "doc-1",
				Content:  "test",
				Metadata: nil,
			},
			expectError: true,
			errContains: "metadata is nil",
		},
		{
			name: "missing_uri",
			doc: &document.Document{
				ID:      "doc-2",
				Content: "test",
				Metadata: map[string]any{
					source.MetaChunkIndex: 0,
				},
			},
			expectError: true,
			errContains: "missing URI metadata",
		},
		{
			name: "missing_chunk_index",
			doc: &document.Document{
				ID:      "doc-3",
				Content: "test",
				Metadata: map[string]any{
					source.MetaURI: "test://uri",
				},
			},
			expectError: true,
			errContains: "missing chunk index metadata",
		},
		{
			name: "invalid_chunk_index_type",
			doc: &document.Document{
				ID:      "doc-4",
				Content: "test",
				Metadata: map[string]any{
					source.MetaURI: "test://uri",
					// invalid type
					// 无效类型。
					source.MetaChunkIndex: []int{1, 2, 3},
				},
			},
			expectError: true,
			errContains: "chunk index is not an integer",
		},
		{
			name: "success",
			doc: &document.Document{
				ID:      "doc-5",
				Content: "test",
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaChunkIndex: 0,
				},
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := New()
			err := kb.resetDocumentID(tt.doc, src)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("Expected error containing '%s', got: %v", tt.errContains, err)
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				// Verify document ID was set
				// 确认已设置文档标识。
				if tt.doc.ID == "" {
					t.Error("Expected document ID to be set")
				}
				// Verify source name was set
				// 确认已设置源名称。
				if tt.doc.Metadata[source.MetaSourceName] != src.Name() {
					t.Errorf("Expected source name '%s', got '%v'", src.Name(), tt.doc.Metadata[source.MetaSourceName])
				}
			}
		})
	}
}

// TestShouldProcessDocument tests shouldProcessDocument edge cases
// 测试判断文档是否需要处理时的边界情况。
func TestShouldProcessDocument(t *testing.T) {
	tests := []struct {
		name          string                   `desc:"测试用例名称"`
		setupKB       func() *BuiltinKnowledge `desc:"初始化测试知识库"`
		doc           *document.Document       `desc:"文档"`
		expectError   bool                     `desc:"是否预期报错"`
		expectProcess bool                     `desc:"是否应处理此项"`
		errContains   string                   `desc:"错误消息应包含的文本"`
	}{
		{
			name: "missing_uri",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
				return kb
			},
			doc: &document.Document{
				ID: "doc-1",
				Metadata: map[string]any{
					source.MetaSourceName: "test-source",
				},
			},
			expectError: true,
			errContains: "missing or invalid URI metadata",
		},
		{
			name: "missing_source_name",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
				return kb
			},
			doc: &document.Document{
				ID: "doc-2",
				Metadata: map[string]any{
					source.MetaURI: "test://uri",
				},
			},
			expectError: true,
			errContains: "missing or invalid source name metadata",
		},
		{
			name: "already_processed",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
				kb.processedDocIDs.Store("doc-3", struct{}{})
				return kb
			},
			doc: &document.Document{
				ID: "doc-3",
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
				},
			},
			expectError:   false,
			expectProcess: false,
		},
		{
			name: "already_processing",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
				kb.processingDocIDs.Store("doc-4", struct{}{})
				return kb
			},
			doc: &document.Document{
				ID: "doc-4",
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
				},
			},
			expectError:   false,
			expectProcess: false,
		},
		{
			name: "new_document",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
				return kb
			},
			doc: &document.Document{
				ID: "doc-5",
				Metadata: map[string]any{
					source.MetaURI:        "test://new-uri",
					source.MetaSourceName: "test-source",
				},
			},
			expectError:   false,
			expectProcess: true,
		},
		{
			name: "document_unchanged",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = map[string][]BuiltinDocumentInfo{
					"test://uri": {
						{
							DocumentID: "doc-6",
							URI:        "test://uri",
							SourceName: "test-source",
						},
					},
				}
				return kb
			},
			doc: &document.Document{
				ID: "doc-6",
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
				},
			},
			expectError:   false,
			expectProcess: false,
		},
		{
			name: "document_changed",
			setupKB: func() *BuiltinKnowledge {
				kb := New(WithEnableSourceSync(true))
				kb.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
				kb.cacheURIInfo = map[string][]BuiltinDocumentInfo{
					"test://uri": {
						{
							DocumentID: "doc-7-old",
							URI:        "test://uri",
							SourceName: "test-source",
						},
					},
				}
				return kb
			},
			doc: &document.Document{
				ID: "doc-7-new",
				Metadata: map[string]any{
					source.MetaURI:        "test://uri",
					source.MetaSourceName: "test-source",
				},
			},
			expectError:   false,
			expectProcess: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := tt.setupKB()
			shouldProcess, err := kb.shouldProcessDocument(tt.doc)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("Expected error containing '%s', got: %v", tt.errContains, err)
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
					return
				}
				if shouldProcess != tt.expectProcess {
					t.Errorf("Expected shouldProcess=%v, got %v", tt.expectProcess, shouldProcess)
				}
			}
		})
	}
}

// TestSerializeMetadata tests serializeMetadata with various types
// 测试多种类型的元数据序列化。
func TestSerializeMetadata(t *testing.T) {
	tests := []struct {
		name  string `desc:"测试用例名称"`
		input any    `desc:"输入数据"`
	}{
		{name: "simple_map", input: map[string]any{"key": "value"}},
		{name: "nested_map", input: map[string]any{"outer": map[string]any{"inner": "value"}}},
		{name: "slice", input: []any{"a", "b", "c"}},
		{name: "map_with_any_key", input: map[any]any{1: "one", "two": 2}},
		{name: "nil_value", input: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Just verify it doesn't panic
			// 只检查是否发生 panic。
			result := serializeMetadata(tt.input)
			if tt.input != nil && result == "" {
				t.Error("Expected non-empty result for non-nil input")
			}
		})
	}
}

// TestRebuildDocumentInfo_NilCache tests rebuildDocumentInfo with nil cache
// 测试缓存为 nil 时重建文档信息。
func TestRebuildDocumentInfo_NilCache(t *testing.T) {
	kb := New()
	kb.cacheMetaInfo = nil

	// Should not panic
	// 不应触发 panic。
	kb.rebuildDocumentInfo()

	if kb.cacheURIInfo != nil || kb.cacheSourceInfo != nil {
		t.Error("Expected caches to remain nil")
	}
}

// mockVectorStoreWithMetadata is an enhanced mock that supports GetMetadata
// 支持读取元数据的增强版模拟向量存储。
type mockVectorStoreWithMetadata struct {
	stubVectorStore `desc:"模拟向量存储"`
	metadata        map[string]vectorstore.DocumentMetadata `desc:"元数据"`
}

func (m *mockVectorStoreWithMetadata) GetMetadata(ctx context.Context, opts ...vectorstore.GetMetadataOption) (map[string]vectorstore.DocumentMetadata, error) {
	if m.metadata == nil {
		return make(map[string]vectorstore.DocumentMetadata), nil
	}

	// Apply filters if any
	// 有过滤条件时应用这些条件。
	config := &vectorstore.GetMetadataConfig{}
	for _, opt := range opts {
		opt(config)
	}

	result := make(map[string]vectorstore.DocumentMetadata)
	for id, meta := range m.metadata {
		// Apply document ID filter
		// 按文档标识过滤。
		if len(config.IDs) > 0 {
			found := false
			for _, docID := range config.IDs {
				if id == docID {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		// Apply metadata filters
		// 按元数据过滤。
		if len(config.Filter) > 0 {
			match := true
			for key, value := range config.Filter {
				if metaValue, exists := meta.Metadata[key]; !exists || metaValue != value {
					match = false
					break
				}
			}
			if !match {
				continue
			}
		}

		result[id] = meta
	}

	return result, nil
}

// Test ShowDocumentInfo functionality using table-driven tests
// 用表驱动测试验证文档信息查询。
func TestBuiltinKnowledge_ShowDocumentInfo(t *testing.T) {
	tests := []struct {
		name           string                           `desc:"测试用例名称"`
		setupKB        func() *BuiltinKnowledge         `desc:"初始化测试知识库"`
		options        []ShowDocumentInfoOption         `desc:"配置选项"`
		expectError    bool                             `desc:"是否预期报错"`
		expectedErrMsg string                           `desc:"预期错误消息"`
		validateResult func([]BuiltinDocumentInfo) bool `desc:"结果校验函数"`
	}{
		{
			name: "successful_show_all_documents",
			setupKB: func() *BuiltinKnowledge {
				mockStore := &mockVectorStoreWithMetadata{
					metadata: map[string]vectorstore.DocumentMetadata{
						"doc-1": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source-1",
								source.MetaURI:        "file:///test1.txt",
								source.MetaChunkIndex: 0,
								source.MetaChunkSize:  100,
								"category":            "test",
							},
						},
						"doc-2": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source-2",
								source.MetaURI:        "file:///test2.txt",
								source.MetaChunkIndex: 1,
								source.MetaChunkSize:  200,
								"category":            "demo",
							},
						},
					},
				}
				kb := &BuiltinKnowledge{vectorStore: mockStore}
				return kb
			},
			options:     []ShowDocumentInfoOption{},
			expectError: false,
			validateResult: func(docs []BuiltinDocumentInfo) bool {
				return len(docs) == 2 &&
					docs[0].SourceName != "" &&
					docs[1].SourceName != ""
			},
		},
		{
			name: "filter_by_source_name",
			setupKB: func() *BuiltinKnowledge {
				mockStore := &mockVectorStoreWithMetadata{
					metadata: map[string]vectorstore.DocumentMetadata{
						"doc-1": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source-1",
								source.MetaURI:        "file:///test1.txt",
								source.MetaChunkIndex: 0,
							},
						},
						"doc-2": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source-2",
								source.MetaURI:        "file:///test2.txt",
								source.MetaChunkIndex: 1,
							},
						},
					},
				}
				kb := &BuiltinKnowledge{vectorStore: mockStore}
				return kb
			},
			options: []ShowDocumentInfoOption{
				WithShowDocumentInfoSourceName("test-source-1"),
			},
			expectError: false,
			validateResult: func(docs []BuiltinDocumentInfo) bool {
				return len(docs) == 1 && docs[0].SourceName == "test-source-1"
			},
		},
		{
			name: "filter_by_document_ids",
			setupKB: func() *BuiltinKnowledge {
				mockStore := &mockVectorStoreWithMetadata{
					metadata: map[string]vectorstore.DocumentMetadata{
						"doc-1": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source",
								source.MetaURI:        "file:///test1.txt",
								source.MetaChunkIndex: 0,
							},
						},
						"doc-2": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source",
								source.MetaURI:        "file:///test2.txt",
								source.MetaChunkIndex: 1,
							},
						},
					},
				}
				kb := &BuiltinKnowledge{vectorStore: mockStore}
				return kb
			},
			options: []ShowDocumentInfoOption{
				WithShowDocumentInfoIDs([]string{"doc-1"}),
			},
			expectError: false,
			validateResult: func(docs []BuiltinDocumentInfo) bool {
				return len(docs) == 1 && docs[0].URI == "file:///test1.txt"
			},
		},
		{
			name: "filter_by_metadata",
			setupKB: func() *BuiltinKnowledge {
				mockStore := &mockVectorStoreWithMetadata{
					metadata: map[string]vectorstore.DocumentMetadata{
						"doc-1": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source",
								source.MetaURI:        "file:///test1.txt",
								source.MetaChunkIndex: 0,
								"category":            "important",
							},
						},
						"doc-2": {
							Metadata: map[string]any{
								source.MetaSourceName: "test-source",
								source.MetaURI:        "file:///test2.txt",
								source.MetaChunkIndex: 1,
								"category":            "normal",
							},
						},
					},
				}
				kb := &BuiltinKnowledge{vectorStore: mockStore}
				return kb
			},
			options: []ShowDocumentInfoOption{
				WithShowDocumentInfoFilter(map[string]any{"category": "important"}),
			},
			expectError: false,
			validateResult: func(docs []BuiltinDocumentInfo) bool {
				return len(docs) == 1 && docs[0].URI == "file:///test1.txt"
			},
		},
		{
			name: "no_vector_store_configured",
			setupKB: func() *BuiltinKnowledge {
				return &BuiltinKnowledge{}
			},
			options:        []ShowDocumentInfoOption{},
			expectError:    true,
			expectedErrMsg: "vector store not configured",
		},
		{
			name: "empty_result",
			setupKB: func() *BuiltinKnowledge {
				mockStore := &mockVectorStoreWithMetadata{
					metadata: make(map[string]vectorstore.DocumentMetadata),
				}
				kb := &BuiltinKnowledge{vectorStore: mockStore}
				return kb
			},
			options:     []ShowDocumentInfoOption{},
			expectError: false,
			validateResult: func(docs []BuiltinDocumentInfo) bool {
				return len(docs) == 0
			},
		},
		{
			name: "multiple_filters_combined",
			setupKB: func() *BuiltinKnowledge {
				mockStore := &mockVectorStoreWithMetadata{
					metadata: map[string]vectorstore.DocumentMetadata{
						"doc-1": {
							Metadata: map[string]any{
								source.MetaSourceName: "source-1",
								source.MetaURI:        "file:///test1.txt",
								source.MetaChunkIndex: 0,
								"category":            "test",
							},
						},
						"doc-2": {
							Metadata: map[string]any{
								source.MetaSourceName: "source-2",
								source.MetaURI:        "file:///test2.txt",
								source.MetaChunkIndex: 1,
								"category":            "test",
							},
						},
						"doc-3": {
							Metadata: map[string]any{
								source.MetaSourceName: "source-1",
								source.MetaURI:        "file:///test3.txt",
								source.MetaChunkIndex: 2,
								"category":            "demo",
							},
						},
					},
				}
				kb := &BuiltinKnowledge{vectorStore: mockStore}
				return kb
			},
			options: []ShowDocumentInfoOption{
				WithShowDocumentInfoSourceName("source-1"),
				WithShowDocumentInfoFilter(map[string]any{"category": "test"}),
			},
			expectError: false,
			validateResult: func(docs []BuiltinDocumentInfo) bool {
				return len(docs) == 1 &&
					docs[0].SourceName == "source-1" &&
					docs[0].URI == "file:///test1.txt"
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kb := tt.setupKB()
			result, err := kb.ShowDocumentInfo(context.Background(), tt.options...)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
					return
				}
				if tt.expectedErrMsg != "" && !strings.Contains(err.Error(), tt.expectedErrMsg) {
					t.Errorf("Expected error message to contain '%s', got '%s'", tt.expectedErrMsg, err.Error())
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			if tt.validateResult != nil && !tt.validateResult(result) {
				t.Errorf("Result validation failed for test case '%s'", tt.name)
			}
		})
	}
}

// TestWithLoadProgressCallback_Sequential verifies that the progress callback
// is invoked during sequential loading and receives correct event fields.
// 验证顺序导入期间调用进度回调，并检查传入的事件字段。
func TestWithLoadProgressCallback_Sequential(t *testing.T) {
	const docCount = 5
	const step = 2

	var mu sync.Mutex
	var events []LoadProgressEvent

	kb := New(WithSources([]source.Source{&mockSource{name: "src1", docCount: docCount}}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithProgressStepSize(step),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(events) == 0 {
		t.Fatal("expected at least one progress event, got none")
	}

	// The final event should be a Done event.
	// 最后一个事件应为完成事件。
	if !events[len(events)-1].Done {
		t.Error("expected last event to have Done=true")
	}

	// Filter out Done events for source-level assertions.
	// 排除完成事件，再检查各源的进度。
	var progressEvents []LoadProgressEvent
	for _, ev := range events {
		if !ev.Done && ev.Err == nil {
			progressEvents = append(progressEvents, ev)
		}
	}
	if len(progressEvents) == 0 {
		t.Fatal("expected at least one non-Done progress event, got none")
	}

	// Last progress event must report Processed == Total (final boundary).
	// 最后一次进度通知应报告该源已处理全部文档。
	last := progressEvents[len(progressEvents)-1]
	if last.SourceProcessed != docCount || last.SourceTotal != docCount {
		t.Errorf("last event: want Processed=Total=%d, got Processed=%d Total=%d",
			docCount, last.SourceProcessed, last.SourceTotal)
	}
	if last.SourceName != "src1" {
		t.Errorf("expected SourceName=src1, got %s", last.SourceName)
	}

	// Every progress event must have Processed in range [1, Total].
	// 每个进度事件的已处理数应介于 1 和文档总数之间。
	for _, ev := range progressEvents {
		if ev.SourceProcessed < 1 || ev.SourceProcessed > ev.SourceTotal {
			t.Errorf("event out of range: Processed=%d Total=%d", ev.SourceProcessed, ev.SourceTotal)
		}
		// Sequential path always populates Elapsed (>= 0; usually > 0 except for
		// nearly-instant test stubs, so just check it's non-negative).
		// 顺序导入始终填写耗时；测试替身可能瞬间返回，因此只检查耗时非负。
		if ev.SourceElapsed < 0 {
			t.Errorf("Elapsed should be non-negative, got %s", ev.SourceElapsed)
		}
	}
}

// TestWithLoadProgressCallback_Concurrent verifies that the callback is invoked
// during concurrent loading across multiple sources.
// 验证并发导入多个源时会触发回调。
func TestWithLoadProgressCallback_Concurrent(t *testing.T) {
	const docCount = 4

	var mu sync.Mutex
	// sourceName -> max Processed seen
	// 按源名称记录已观察到的最大处理数。
	seenSources := make(map[string]int)

	kb := New(WithSources([]source.Source{
		&mockSource{name: "src-a", docCount: docCount},
		&mockSource{name: "src-b", docCount: docCount},
	}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(2),
		WithDocConcurrency(2),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			if ev.SourceProcessed > seenSources[ev.SourceName] {
				seenSources[ev.SourceName] = ev.SourceProcessed
			}
			mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	for _, name := range []string{"src-a", "src-b"} {
		if seenSources[name] == 0 {
			t.Errorf("no progress events received for source %s", name)
		}
	}
}

// TestWithLoadProgressCallback_NilCallback verifies that nil callback does not panic.
// 验证空回调不会触发 panic。
func TestWithLoadProgressCallback_NilCallback(t *testing.T) {
	kb := New(WithSources([]source.Source{&mockSource{name: "src1", docCount: 3}}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithLoadProgressCallback(nil),
	)
	if err != nil {
		t.Fatalf("Load with nil callback failed: %v", err)
	}
}

// TestWithLoadProgressCallback_CoexistsWithShowProgress verifies that callback
// and log-based progress can be used together without conflict.
// 验证回调与进度日志可以同时使用。
func TestWithLoadProgressCallback_CoexistsWithShowProgress(t *testing.T) {
	var callbackInvoked bool

	kb := New(WithSources([]source.Source{&mockSource{name: "src1", docCount: 2}}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithShowProgress(true),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, _ LoadProgressEvent) {
			callbackInvoked = true
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !callbackInvoked {
		t.Error("expected callback to be invoked alongside ShowProgress, but it was not")
	}
}

// TestWithLoadProgressCallback_NilCallback_Concurrent verifies that nil callback
// does not panic when loading concurrently.
// 验证并发导入时空回调不会触发 panic。
func TestWithLoadProgressCallback_NilCallback_Concurrent(t *testing.T) {
	kb := New(WithSources([]source.Source{
		&mockSource{name: "src-a", docCount: 3},
		&mockSource{name: "src-b", docCount: 3},
	}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(2),
		WithDocConcurrency(2),
		WithLoadProgressCallback(nil),
	)
	if err != nil {
		t.Fatalf("Load with nil callback (concurrent) failed: %v", err)
	}
}

// TestWithLoadProgressCallback_ConcurrentElapsedAndETA verifies that concurrent
// progress events carry non-zero SourceElapsed and reasonable SourceETA values.
// 验证并发进度事件包含非零的源耗时和合理的剩余时间估计。
func TestWithLoadProgressCallback_ConcurrentElapsedAndETA(t *testing.T) {
	const docCount = 5

	var mu sync.Mutex
	var progressEvents []LoadProgressEvent

	kb := New(WithSources([]source.Source{&mockSource{name: "src1", docCount: docCount}}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(2),
		WithDocConcurrency(2),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			if !ev.Done && ev.Err == nil {
				progressEvents = append(progressEvents, ev)
			}
			mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(progressEvents) == 0 {
		t.Fatal("expected at least one progress event, got none")
	}

	for _, ev := range progressEvents {
		if ev.SourceElapsed < 0 {
			t.Errorf("SourceElapsed should be non-negative, got %s", ev.SourceElapsed)
		}
		if ev.SourceETA < 0 {
			t.Errorf("SourceETA should be non-negative, got %s", ev.SourceETA)
		}
	}

	// Concurrent events may arrive in any order; find the maximum.
	// 并发事件顺序不定，因此取最大值。
	var maxProcessed int
	for _, ev := range progressEvents {
		if ev.SourceProcessed > maxProcessed {
			maxProcessed = ev.SourceProcessed
		}
	}
	if maxProcessed != docCount {
		t.Errorf("max SourceProcessed: want %d, got %d", docCount, maxProcessed)
	}
}

// failAfterNVectorStore fails the Add call after n successful invocations.
// 前 n 次添加成功，此后模拟添加失败。
type failAfterNVectorStore struct {
	stubVectorStore `desc:"模拟向量存储"`
	n               int          `desc:"数量参数"`
	count           atomic.Int64 `desc:"计数"`
}

func (f *failAfterNVectorStore) Add(ctx context.Context, doc *document.Document, emb []float64) error {
	if int(f.count.Add(1)) > f.n {
		return fmt.Errorf("simulated add failure")
	}
	return nil
}

// TestWithLoadProgressCallback_ConcurrentErrorHasSourceProcessed verifies that
// the error event in concurrent loading populates SourceProcessed.
// 验证并发导入失败的事件包含该源已处理的数量。
func TestWithLoadProgressCallback_ConcurrentErrorHasSourceProcessed(t *testing.T) {
	const docCount = 5
	const failAfter = 2

	var mu sync.Mutex
	var errorEvents []LoadProgressEvent

	kb := New(WithSources([]source.Source{&mockSource{name: "src1", docCount: docCount}}))
	kb.vectorStore = &failAfterNVectorStore{n: failAfter}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	_ = kb.Load(ctx,
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			if ev.Err != nil {
				errorEvents = append(errorEvents, ev)
			}
			mu.Unlock()
		}),
	)

	mu.Lock()
	defer mu.Unlock()

	if len(errorEvents) == 0 {
		t.Fatal("expected at least one error event, got none")
	}

	for _, ev := range errorEvents {
		if ev.SourceTotal != docCount {
			t.Errorf("error event: want SourceTotal=%d, got %d", docCount, ev.SourceTotal)
		}
		if ev.SourceName != "src1" {
			t.Errorf("error event: want SourceName=src1, got %s", ev.SourceName)
		}
	}
}

// TestWithLoadProgressCallback_SequentialErrorHasElapsed verifies that the error
// event in sequential loading populates SourceElapsed.
// 验证顺序导入失败的事件包含该源已经耗费的时间。
func TestWithLoadProgressCallback_SequentialErrorHasElapsed(t *testing.T) {
	const docCount = 4
	const failAfter = 2

	var mu sync.Mutex
	var errorEvents []LoadProgressEvent

	kb := New(WithSources([]source.Source{&mockSource{name: "src1", docCount: docCount}}))
	kb.vectorStore = &failAfterNVectorStore{n: failAfter}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	_ = kb.Load(ctx,
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			if ev.Err != nil {
				errorEvents = append(errorEvents, ev)
			}
			mu.Unlock()
		}),
	)

	mu.Lock()
	defer mu.Unlock()

	if len(errorEvents) == 0 {
		t.Fatal("expected at least one error event, got none")
	}

	ev := errorEvents[0]
	if ev.SourceProcessed != failAfter {
		t.Errorf("error event: want SourceProcessed=%d, got %d", failAfter, ev.SourceProcessed)
	}
	if ev.SourceElapsed <= 0 {
		t.Errorf("error event: want positive SourceElapsed, got %s", ev.SourceElapsed)
	}
}

// TestWithLoadProgressCallback_DoneEventState verifies the Done event is the
// final event with Done=true and Err=nil.
// 确认最后一个事件是 Done 为真且 Err 为 nil 的完成事件。
func TestWithLoadProgressCallback_DoneEventState(t *testing.T) {
	const docCount = 3

	var mu sync.Mutex
	var events []LoadProgressEvent

	kb := New(WithSources([]source.Source{
		&mockSource{name: "src1", docCount: docCount},
		&mockSource{name: "src2", docCount: docCount},
	}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(2),
		WithDocConcurrency(2),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(events) == 0 {
		t.Fatal("expected at least one event, got none")
	}

	lastEv := events[len(events)-1]
	if !lastEv.Done {
		t.Error("last event should have Done=true")
	}
	if lastEv.Err != nil {
		t.Errorf("Done event should have nil Err, got %v", lastEv.Err)
	}

	// Verify no event has Done=true AND Err!=nil.
	// 确认不存在同时标记完成且带错误的事件。
	for i, ev := range events {
		if ev.Done && ev.Err != nil {
			t.Errorf("event[%d]: Done=true with Err=%v, this combination should never occur", i, ev.Err)
		}
	}

	// Verify Done appears exactly once.
	// 确认仅有一次完成通知。
	doneCount := 0
	for _, ev := range events {
		if ev.Done {
			doneCount++
		}
	}
	if doneCount != 1 {
		t.Errorf("expected exactly 1 Done event, got %d", doneCount)
	}
}

// TestWithLoadProgressCallback_SequentialTotalField verifies that the Total
// field (global processed count) is populated in sequential progress events.
// 验证顺序导入进度事件包含全局累计处理数。
func TestWithLoadProgressCallback_SequentialTotalField(t *testing.T) {
	const docCount = 4

	var mu sync.Mutex
	var events []LoadProgressEvent

	kb := New(WithSources([]source.Source{
		&mockSource{name: "src1", docCount: docCount},
		&mockSource{name: "src2", docCount: docCount},
	}))
	kb.vectorStore = &stubVectorStore{}
	kb.embedder = stubEmbedder{}

	ctx := context.Background()
	err := kb.Load(ctx,
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithProgressStepSize(1),
		WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
			mu.Lock()
			if !ev.Done && ev.Err == nil {
				events = append(events, ev)
			}
			mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(events) == 0 {
		t.Fatal("expected at least one progress event, got none")
	}

	// Total should be monotonically non-decreasing.
	// 累计数量不应递减。
	var prevTotal int
	for _, ev := range events {
		if ev.Total < prevTotal {
			t.Errorf("Total decreased from %d to %d", prevTotal, ev.Total)
		}
		prevTotal = ev.Total
	}

	// The last progress event should have Total == 2*docCount.
	// 最后的进度事件应累计处理两个源的全部文档。
	last := events[len(events)-1]
	if last.Total != 2*docCount {
		t.Errorf("last event: want Total=%d, got %d", 2*docCount, last.Total)
	}
}

// recordingBatchEmbedder implements embedder.BatchEmbedder and records how
// ingestion groups documents into requests. batchFunc, when set, replaces the
// well-formed response so tests can inject malformed batches.
// 实现批量嵌入并记录导入时请求的分组方式。可设置 batchFunc 代替正常响应，以注入格式错误的批次。
type recordingBatchEmbedder struct {
	mu          sync.Mutex `desc:"保护共享状态的锁"`
	batchSizes  []int      `desc:"各批次大小"`
	batchTexts  [][]string `desc:"各批次输入的文本"`
	singleCalls int        `desc:"单条请求调用记录"`

	dimensions int                                       `desc:"向量维数"`
	batchFunc  func(texts []string) ([][]float64, error) `desc:"批量处理函数"`
}

func (e *recordingBatchEmbedder) GetEmbedding(_ context.Context, text string) ([]float64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.singleCalls++
	return embeddingForText(text), nil
}

func (e *recordingBatchEmbedder) GetEmbeddingWithUsage(
	ctx context.Context,
	text string,
) ([]float64, map[string]any, error) {
	embedding, err := e.GetEmbedding(ctx, text)
	return embedding, nil, err
}

func (e *recordingBatchEmbedder) GetDimensions() int {
	if e.dimensions == 0 {
		return 3
	}
	return e.dimensions
}

func (e *recordingBatchEmbedder) GetEmbeddings(
	ctx context.Context,
	texts []string,
) ([][]float64, error) {
	e.mu.Lock()
	e.batchSizes = append(e.batchSizes, len(texts))
	e.batchTexts = append(e.batchTexts, slices.Clone(texts))
	batchFunc := e.batchFunc
	e.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if batchFunc != nil {
		return batchFunc(texts)
	}
	embeddings := make([][]float64, len(texts))
	for i, text := range texts {
		embeddings[i] = embeddingForText(text)
	}
	return embeddings, nil
}

// requestSizes returns the recorded batch sizes in ascending order so that
// concurrent loads can be asserted without depending on completion order.
// 按升序返回已记录的批大小，使并发导入断言不依赖完成顺序。
func (e *recordingBatchEmbedder) requestSizes() []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	sizes := slices.Clone(e.batchSizes)
	sort.Ints(sizes)
	return sizes
}

func (e *recordingBatchEmbedder) requestCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.batchSizes)
}

func (e *recordingBatchEmbedder) singleCallCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.singleCalls
}

// embeddingForText derives a deterministic vector from the embedded text so
// that tests can prove each stored vector belongs to its own document.
// 从文本生成确定的向量，以验证存储的向量与文档一一对应。
func embeddingForText(text string) []float64 {
	return []float64{float64(len(text)), float64(strings.Count(text, "e")), 1}
}

// batchRecordingVectorStore records the embedding stored for every document
// and can fail Add after a given number of successful writes.
// 记录每篇文档的向量，并支持在指定数量的成功写入后模拟失败。
type batchRecordingVectorStore struct {
	stubVectorStore `desc:"模拟向量存储"`
	mu              sync.Mutex           `desc:"保护共享状态的锁"`
	embeddings      map[string][]float64 `desc:"嵌入向量列表"`

	// failAfter fails every Add beyond the first failAfter calls when > 0.
	// 该值为正时，超过指定次数的所有 Add 调用都会失败。
	failAfter int          `desc:"触发失败前的成功次数"`
	calls     atomic.Int64 `desc:"调用记录"`
}

func (s *batchRecordingVectorStore) Add(_ context.Context, doc *document.Document, emb []float64) error {
	if s.failAfter > 0 && int(s.calls.Add(1)) > s.failAfter {
		return fmt.Errorf("simulated add failure")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.embeddings == nil {
		s.embeddings = make(map[string][]float64)
	}
	s.embeddings[doc.ID] = emb
	return nil
}

func (s *batchRecordingVectorStore) storedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.embeddings)
}

func (s *batchRecordingVectorStore) storedEmbedding(id string) ([]float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	emb, ok := s.embeddings[id]
	return emb, ok
}

// TestLoad_EmbeddingBatch_RequestCount verifies that N documents with an
// effective batch size of B produce ceil(N/B) embedding requests, including
// the short trailing batch, on both the sequential and the concurrent path.
// 验证顺序和并发导入 N 篇文档时，批大小为 B 会产生向上取整的 N/B 次请求，包括不足一批的尾部。
func TestLoad_EmbeddingBatch_RequestCount(t *testing.T) {
	const docCount = 5
	const batchSize = 2

	tests := []struct {
		name        string       `desc:"测试用例名称"`
		concurrency []LoadOption `desc:"并发数"`
	}{
		{
			name:        "sequential",
			concurrency: []LoadOption{WithSourceConcurrency(1), WithDocConcurrency(1)},
		},
		{
			name:        "concurrent",
			concurrency: []LoadOption{WithSourceConcurrency(1), WithDocConcurrency(2)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			emb := &recordingBatchEmbedder{}
			vs := &batchRecordingVectorStore{}
			kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
			kb.vectorStore = vs
			kb.embedder = emb

			opts := append(tt.concurrency,
				WithEmbeddingBatchSize(batchSize),
				WithShowProgress(false),
				WithShowStats(false),
			)
			if err := kb.Load(context.Background(), opts...); err != nil {
				t.Fatalf("Load() error = %v", err)
			}

			want := []int{1, 2, 2}
			if got := emb.requestSizes(); !slices.Equal(got, want) {
				t.Errorf("batch sizes = %v, want %v", got, want)
			}
			if got := emb.singleCallCount(); got != 0 {
				t.Errorf("per-document embedding calls = %d, want 0", got)
			}
			if got := vs.storedCount(); got != docCount {
				t.Errorf("stored documents = %d, want %d", got, docCount)
			}
		})
	}
}

// TestLoad_EmbeddingBatch_BindsVectorsToDocuments verifies that every document
// is stored with the vector generated from its own embedding text.
// 验证每篇文档存储的向量都由它自己的嵌入文本生成。
func TestLoad_EmbeddingBatch_BindsVectorsToDocuments(t *testing.T) {
	const docCount = 7

	src := &mockSource{name: "test", docCount: docCount}
	docs, err := src.ReadDocuments(context.Background())
	if err != nil {
		t.Fatalf("ReadDocuments() error = %v", err)
	}

	vs := &batchRecordingVectorStore{}
	kb := New(WithSources([]source.Source{src}))
	kb.vectorStore = vs
	kb.embedder = &recordingBatchEmbedder{}

	if err := kb.Load(context.Background(),
		WithSourceConcurrency(1),
		WithDocConcurrency(3),
		WithEmbeddingBatchSize(3),
		WithShowProgress(false),
		WithShowStats(false),
	); err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	for _, doc := range docs {
		stored, ok := vs.storedEmbedding(doc.ID)
		if !ok {
			t.Fatalf("document %s was not stored", doc.ID)
		}
		want := embeddingForText(buildEmbeddingText(doc))
		if !slices.Equal(stored, want) {
			t.Errorf("document %s stored %v, want %v", doc.ID, stored, want)
		}
	}
}

// recordingEmbedder implements only embedder.Embedder, so ingestion cannot use
// the batch path with it.
// 仅实现逐条嵌入接口，因此无法走批处理路径。
type recordingEmbedder struct {
	calls atomic.Int64 `desc:"调用记录"`
}

func (e *recordingEmbedder) GetEmbedding(_ context.Context, text string) ([]float64, error) {
	e.calls.Add(1)
	return embeddingForText(text), nil
}

func (e *recordingEmbedder) GetEmbeddingWithUsage(
	ctx context.Context,
	text string,
) ([]float64, map[string]any, error) {
	embedding, err := e.GetEmbedding(ctx, text)
	return embedding, nil, err
}

func (*recordingEmbedder) GetDimensions() int { return 3 }

// TestLoad_EmbeddingBatch_FallsBackToSingleRequests verifies that the
// per-document path stays in effect whenever batching cannot be applied, still
// issuing one embedding request per document.
// 验证无法批处理时依然为每篇文档单独请求一次嵌入。
func TestLoad_EmbeddingBatch_FallsBackToSingleRequests(t *testing.T) {
	const docCount = 4

	tests := []struct {
		name       string `desc:"测试用例名称"`
		sourceSync bool   `desc:"是否启用源同步"`
		batchSize  int    `desc:"每批处理数量"`
		// plainEmbedder selects an embedder without batch support.
		// 选用不支持批处理的嵌入器。
		plainEmbedder bool `desc:"仅支持逐条处理的嵌入器"`
		// noEmbedder leaves the knowledge base without an embedder, as
		// configured for a vector store that embeds remotely.
		// 不配置本地嵌入器，模拟由向量存储在远端生成嵌入的情况。
		noEmbedder bool `desc:"是否省略嵌入器"`
	}{
		{name: "option not set", batchSize: 0},
		{name: "batch size one", batchSize: 1},
		{name: "embedder without batch support", batchSize: 4, plainEmbedder: true},
		{name: "no embedder configured", batchSize: 4, noEmbedder: true},
		{name: "source sync enabled", batchSize: 4, sourceSync: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			batchCapable := &recordingBatchEmbedder{}
			plain := &recordingEmbedder{}
			store := &batchRecordingVectorStore{}
			kb := New(
				WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}),
				WithEnableSourceSync(tt.sourceSync),
			)
			kb.vectorStore = store
			switch {
			case tt.noEmbedder:
			case tt.plainEmbedder:
				kb.embedder = plain
			default:
				kb.embedder = batchCapable
			}

			if err := kb.Load(context.Background(),
				WithSourceConcurrency(1),
				WithDocConcurrency(2),
				WithEmbeddingBatchSize(tt.batchSize),
				WithShowProgress(false),
				WithShowStats(false),
			); err != nil {
				t.Fatalf("Load() error = %v", err)
			}

			if got := batchCapable.requestCount(); got != 0 {
				t.Errorf("batch requests = %d, want 0", got)
			}
			if tt.noEmbedder {
				// The store receives the documents without an embedding, so
				// there is no embedding request of either shape to count.
				// 文档不带向量直接传给存储，因此没有本地单篇或批量请求可供计数。
				if got := store.storedCount(); got != docCount {
					t.Errorf("stored documents = %d, want %d", got, docCount)
				}
				return
			}
			singleCalls := batchCapable.singleCallCount()
			if tt.plainEmbedder {
				singleCalls = int(plain.calls.Load())
			}
			if singleCalls != docCount {
				t.Errorf("per-document embedding calls = %d, want %d", singleCalls, docCount)
			}
		})
	}
}

// TestLoad_EmbeddingBatch_RejectsInvalidResponse verifies that a batch is
// validated as a whole, so an invalid response stores none of its documents.
// 确认响应按整批校验，无效时该批文档全部不写入。
func TestLoad_EmbeddingBatch_RejectsInvalidResponse(t *testing.T) {
	const docCount = 3

	tests := []struct {
		name      string                                    `desc:"测试用例名称"`
		batchFunc func(texts []string) ([][]float64, error) `desc:"批量处理函数"`
	}{
		{
			name: "count mismatch",
			batchFunc: func(texts []string) ([][]float64, error) {
				return make([][]float64, len(texts)-1), nil
			},
		},
		{
			name: "empty vector",
			batchFunc: func(texts []string) ([][]float64, error) {
				embeddings := validEmbeddings(len(texts))
				embeddings[len(texts)-1] = nil
				return embeddings, nil
			},
		},
		{
			name: "dimension mismatch within batch",
			batchFunc: func(texts []string) ([][]float64, error) {
				embeddings := validEmbeddings(len(texts))
				embeddings[len(texts)-1] = []float64{1, 2}
				return embeddings, nil
			},
		},
		{
			name: "not a number",
			batchFunc: func(texts []string) ([][]float64, error) {
				embeddings := validEmbeddings(len(texts))
				embeddings[0][1] = math.NaN()
				return embeddings, nil
			},
		},
		{
			name: "infinite value",
			batchFunc: func(texts []string) ([][]float64, error) {
				embeddings := validEmbeddings(len(texts))
				embeddings[0][2] = math.Inf(-1)
				return embeddings, nil
			},
		},
		{
			name: "request failure",
			batchFunc: func(texts []string) ([][]float64, error) {
				return nil, fmt.Errorf("simulated provider failure")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vs := &batchRecordingVectorStore{}
			kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
			kb.vectorStore = vs
			kb.embedder = &recordingBatchEmbedder{batchFunc: tt.batchFunc}

			err := kb.Load(context.Background(),
				WithSourceConcurrency(1),
				WithDocConcurrency(1),
				WithEmbeddingBatchSize(docCount),
				WithShowProgress(false),
				WithShowStats(false),
			)
			if err == nil {
				t.Fatal("Load() error = nil, want an error")
			}
			if got := vs.storedCount(); got != 0 {
				t.Errorf("stored documents = %d, want 0", got)
			}
		})
	}
}

func validEmbeddings(n int) [][]float64 {
	embeddings := make([][]float64, n)
	for i := range embeddings {
		embeddings[i] = []float64{1, 2, 3}
	}
	return embeddings
}

// TestLoad_EmbeddingBatch_KeepsDocumentsStoredBeforeFailure verifies the
// non-transactional store semantics: a failure part-way through a batch keeps
// the documents already written and still reports the error.
// 验证非事务写入行为：批次中途失败时保留已写入文档，同时返回错误。
func TestLoad_EmbeddingBatch_KeepsDocumentsStoredBeforeFailure(t *testing.T) {
	const docCount = 3
	const storedBeforeFailure = 1

	vs := &batchRecordingVectorStore{failAfter: storedBeforeFailure}
	kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
	kb.vectorStore = vs
	kb.embedder = &recordingBatchEmbedder{}

	err := kb.Load(context.Background(),
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithEmbeddingBatchSize(docCount),
		WithShowProgress(false),
		WithShowStats(false),
	)
	if err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
	if got := vs.storedCount(); got != storedBeforeFailure {
		t.Errorf("stored documents = %d, want %d", got, storedBeforeFailure)
	}
}

// TestLoad_EmbeddingBatch_StopsAfterContextCancel verifies that no further
// batch is submitted and no further document is stored once the caller cancels.
// 确认调用方取消后不会继续提交批次或写入文档。
func TestLoad_EmbeddingBatch_StopsAfterContextCancel(t *testing.T) {
	const docCount = 8
	const batchSize = 2
	const totalBatches = docCount / batchSize

	tests := []struct {
		name           string `desc:"测试用例名称"`
		docConcurrency int    `desc:"源内文档并发数"`
		// maxRequests bounds the batches that may already be in flight when
		// the cancellation is observed.
		// 观察到取消时可能已经提交的最大批次数。
		maxRequests int `desc:"最大请求数"`
	}{
		{name: "sequential", docConcurrency: 1, maxRequests: 1},
		{name: "concurrent", docConcurrency: 2, maxRequests: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			emb := &recordingBatchEmbedder{}
			emb.batchFunc = func(texts []string) ([][]float64, error) {
				// Cancel while the first batch is in flight.
				// 在首批请求尚未完成时取消。
				cancel()
				return validEmbeddings(len(texts)), nil
			}
			vs := &batchRecordingVectorStore{}
			kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
			kb.vectorStore = vs
			kb.embedder = emb

			err := kb.Load(ctx,
				WithSourceConcurrency(1),
				WithDocConcurrency(tt.docConcurrency),
				WithEmbeddingBatchSize(batchSize),
				WithShowProgress(false),
				WithShowStats(false),
			)
			if err == nil {
				t.Fatal("Load() error = nil, want a cancellation error")
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Load() error = %v, want it to wrap context.Canceled", err)
			}
			if got := emb.requestCount(); got > tt.maxRequests {
				t.Errorf("batch requests = %d, want at most %d of %d", got, tt.maxRequests, totalBatches)
			}
			if got := vs.storedCount(); got != 0 {
				t.Errorf("stored documents = %d, want 0", got)
			}
		})
	}
}

// TestLoad_EmbeddingBatch_ProgressCountsEveryDocument verifies that progress
// accounting stays per document when the unit of work is a batch.
// 确认按批处理时仍按文档数统计进度。
func TestLoad_EmbeddingBatch_ProgressCountsEveryDocument(t *testing.T) {
	const docCount = 6
	const batchSize = 4

	tests := []struct {
		name           string `desc:"测试用例名称"`
		docConcurrency int    `desc:"源内文档并发数"`
	}{
		{name: "sequential", docConcurrency: 1},
		{name: "concurrent", docConcurrency: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var events []LoadProgressEvent

			kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
			kb.vectorStore = &batchRecordingVectorStore{}
			kb.embedder = &recordingBatchEmbedder{}

			if err := kb.Load(context.Background(),
				WithSourceConcurrency(1),
				WithDocConcurrency(tt.docConcurrency),
				WithEmbeddingBatchSize(batchSize),
				WithProgressStepSize(1),
				WithShowProgress(false),
				WithShowStats(false),
				WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
					mu.Lock()
					events = append(events, ev)
					mu.Unlock()
				}),
			); err != nil {
				t.Fatalf("Load() error = %v", err)
			}

			mu.Lock()
			defer mu.Unlock()

			var maxProcessed int
			for _, ev := range events {
				if ev.Done || ev.Err != nil {
					continue
				}
				if ev.SourceTotal != docCount {
					t.Errorf("SourceTotal = %d, want %d", ev.SourceTotal, docCount)
				}
				maxProcessed = max(maxProcessed, ev.SourceProcessed)
			}
			if maxProcessed != docCount {
				t.Errorf("max SourceProcessed = %d, want %d", maxProcessed, docCount)
			}
		})
	}
}

// TestLoad_EmbeddingBatch_ProgressReportsAtMostOneUpdatePerBatch verifies that
// a batch whose count does not land on a progress step boundary is still
// reported, and that a batch crossing several boundaries is reported once with
// the number of documents actually processed. Reporting only counts that are an
// exact multiple of the step size would drop those updates, because a batch
// advances the count by its own size rather than by one document.
// 验证跨过进度边界但未恰好停在边界的批次也会报告；一次跨过多个边界只报告一次实际处理数。仅判断是否为步长的整倍数会漏报。
func TestLoad_EmbeddingBatch_ProgressReportsAtMostOneUpdatePerBatch(t *testing.T) {
	const docCount = 24

	tests := []struct {
		name           string `desc:"测试用例名称"`
		docConcurrency int    `desc:"源内文档并发数"`
		batchSize      int    `desc:"每批处理数量"`
		stepSize       int    `desc:"更新步长"`
		want           []int  `desc:"预期结果"`
	}{
		// Batches end at 4, 8, 12, 16, 20 and 24 while the boundaries are at
		// 10 and 20, so only the update at 20 is an exact multiple.
		// 批次在 4、8、12、16、20、24 结束，报告边界为 10 和 20，只有 20 恰好重合。
		{name: "unaligned batch sequential", docConcurrency: 1, batchSize: 4, stepSize: 10, want: []int{12, 20, docCount}},
		{name: "unaligned batch concurrent", docConcurrency: 2, batchSize: 4, stepSize: 10, want: []int{12, 20, docCount}},
		// A batch of twelve crosses the boundaries at 5 and 10 at once and is
		// reported by a single update carrying the twelve documents it really
		// processed, not one update per boundary.
		// 一次处理 12 篇跨过 5 和 10 两个边界，只报告一次，实际处理数为 12。
		{name: "batch larger than step sequential", docConcurrency: 1, batchSize: 12, stepSize: 5, want: []int{12, docCount}},
		{name: "batch larger than step concurrent", docConcurrency: 2, batchSize: 12, stepSize: 5, want: []int{12, docCount}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var processed []int

			kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
			kb.vectorStore = &batchRecordingVectorStore{}
			kb.embedder = &recordingBatchEmbedder{}

			if err := kb.Load(context.Background(),
				WithSourceConcurrency(1),
				WithDocConcurrency(tt.docConcurrency),
				WithEmbeddingBatchSize(tt.batchSize),
				WithProgressStepSize(tt.stepSize),
				WithShowProgress(false),
				WithShowStats(false),
				WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
					if ev.Done || ev.Err != nil {
						return
					}
					mu.Lock()
					processed = append(processed, ev.SourceProcessed)
					mu.Unlock()
				}),
			); err != nil {
				t.Fatalf("Load() error = %v", err)
			}

			mu.Lock()
			defer mu.Unlock()
			sort.Ints(processed)

			if !slices.Equal(processed, tt.want) {
				t.Errorf("reported document counts = %v, want %v", processed, tt.want)
			}
		})
	}
}

// TestLoad_EmbeddingBatch_ErrorProgressCountsPartialWrites pins that a store
// failure inside a batch reports the documents that batch already wrote. A
// batch writes one document at a time and keeps the completed writes, so an
// event reporting the batch start would disagree with what is persisted.
// 验证批内写入失败时仍报告已写入数量。逐篇写入的成功部分会保留，因此不能用批次起点代替实际进度。
func TestLoad_EmbeddingBatch_ErrorProgressCountsPartialWrites(t *testing.T) {
	tests := []struct {
		name           string `desc:"测试用例名称"`
		docCount       int    `desc:"文档数量"`
		batchSize      int    `desc:"每批处理数量"`
		docConcurrency int    `desc:"源内文档并发数"`
		failAfter      int    `desc:"触发失败前的成功次数"`
		want           int    `desc:"预期结果"`
		// wantStats is the document count of the statistics summary. The
		// sequential path records the size of every document it read before
		// storing any of them, so its summary counts the whole source. The
		// concurrent path records each unit of work as it completes, so it
		// must still describe the documents a failed batch left persisted.
		// 顺序导入在存储前统计源内全部文档大小；并发导入按工作单元完成情况统计，也须计入失败批次中已经写入的文档。
		wantStats int `desc:"预期统计结果"`
	}{
		// The first batch stores three documents, then the second document of
		// the second batch fails, leaving four documents persisted.
		// 首批写入三篇，第二批第二篇失败，最终共写入四篇。
		{name: "sequential", docCount: 6, batchSize: 3, docConcurrency: 1, failAfter: 4, want: 4, wantStats: 6},
		// One batch keeps the failing write deterministic under concurrency:
		// the second write of the only batch fails after one document.
		// 并发时只用一个批次以固定失败位置：第一篇成功，第二篇失败。
		{name: "concurrent", docCount: 3, batchSize: 3, docConcurrency: 2, failAfter: 1, want: 1, wantStats: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := &statsCapturingLogger{Logger: log.Default}
			originalLogger := log.Default
			log.Default = logger
			defer func() { log.Default = originalLogger }()

			store := &batchRecordingVectorStore{failAfter: tt.failAfter}
			kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: tt.docCount}}))
			kb.vectorStore = store
			kb.embedder = &recordingBatchEmbedder{}

			var mu sync.Mutex
			var reported []int
			var reportedTotals []int

			err := kb.Load(context.Background(),
				WithSourceConcurrency(1),
				WithDocConcurrency(tt.docConcurrency),
				WithEmbeddingBatchSize(tt.batchSize),
				WithShowProgress(false),
				WithShowStats(true),
				WithLoadProgressCallback(func(_ context.Context, ev LoadProgressEvent) {
					if ev.Err == nil {
						return
					}
					mu.Lock()
					reported = append(reported, ev.SourceProcessed)
					reportedTotals = append(reportedTotals, ev.Total)
					mu.Unlock()
				}),
			)
			if err == nil {
				t.Fatal("Load() error = nil, want the simulated store failure")
			}

			mu.Lock()
			defer mu.Unlock()
			// The concurrent path reports the failing unit of work and then
			// the failing source, so every error event must agree.
			// 并发路径先报告工作单元失败，再报告知识源失败，两次错误事件的计数必须一致。
			if len(reported) == 0 {
				t.Fatal("no error event was reported")
			}
			for _, got := range reported {
				if got != tt.want {
					t.Errorf("SourceProcessed on failure = %v, want every error event to report %d",
						reported, tt.want)
					break
				}
			}
			// The single source of this load holds every document, so the
			// load total must not lag behind the source count.
			// 所有文档都在同一源中，因此全局计数不能落后于该源。
			for _, got := range reportedTotals {
				if got != tt.want {
					t.Errorf("Total on failure = %v, want every error event to report %d",
						reportedTotals, tt.want)
					break
				}
			}
			if got := store.storedCount(); got != tt.want {
				t.Errorf("documents persisted = %d, want %d, so the event disagrees with the store",
					got, tt.want)
			}
			// The statistics are reported once the load closes, and only when
			// at least one document was recorded, so dropping the partial
			// writes of a failed first batch would remove the summary.
			// 导入结束且至少记录了一篇文档时才输出统计。首批部分失败时若漏掉已写入的文档，将不会生成汇总。
			total, ok := logger.lastStatsTotal()
			if !ok {
				t.Fatalf("no statistics summary was logged, want one reporting %d document(s)",
					tt.wantStats)
			}
			if total != tt.wantStats {
				t.Errorf("statistics document count = %d, want %d", total, tt.wantStats)
			}
		})
	}
}

// statsCapturingLogger records the document count of every statistics summary
// the loader logs, so a test can assert what the summary describes.
// 记录每次统计汇总中的文档数量，供测试核对。
type statsCapturingLogger struct {
	log.Logger `desc:"嵌入的日志记录器"`

	mu     sync.Mutex `desc:"保护共享状态的锁"`
	totals []int      `desc:"累计处理数量"`
}

func (l *statsCapturingLogger) Infof(format string, args ...any) {
	if strings.HasPrefix(format, "Document statistics - total:") && len(args) > 0 {
		if total, ok := args[0].(int); ok {
			l.mu.Lock()
			l.totals = append(l.totals, total)
			l.mu.Unlock()
		}
	}
	l.Logger.Infof(format, args...)
}

// lastStatsTotal returns the document count of the most recent summary, which
// is the one reported for the whole load.
// 返回最近一次汇总的文档数，即整次导入的汇总。
func (l *statsCapturingLogger) lastStatsTotal() (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.totals) == 0 {
		return 0, false
	}
	return l.totals[len(l.totals)-1], true
}

// TestLoad_EmbeddingBatch_DoesNotBatchAcrossSources pins the documented
// per-source request count: a batch never spans sources, so k sources issue
// the sum of ceil(Ni/B) requests rather than ceil(N/B).
// 验证批次不跨源，每个源单独对文档数除以批大小向上取整，再累加请求数。
func TestLoad_EmbeddingBatch_DoesNotBatchAcrossSources(t *testing.T) {
	const docsPerSource = 2
	const batchSize = 4

	tests := []struct {
		name        string       `desc:"测试用例名称"`
		concurrency []LoadOption `desc:"并发数"`
	}{
		{
			name:        "sequential",
			concurrency: []LoadOption{WithSourceConcurrency(1), WithDocConcurrency(1)},
		},
		{
			name:        "concurrent",
			concurrency: []LoadOption{WithSourceConcurrency(2), WithDocConcurrency(2)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			emb := &recordingBatchEmbedder{}
			kb := New(WithSources([]source.Source{
				&mockSource{name: "src-a", docCount: docsPerSource},
				&mockSource{name: "src-b", docCount: docsPerSource},
				&mockSource{name: "src-c", docCount: docsPerSource},
			}))
			kb.vectorStore = &batchRecordingVectorStore{}
			kb.embedder = emb

			opts := append(tt.concurrency,
				WithEmbeddingBatchSize(batchSize),
				WithShowProgress(false),
				WithShowStats(false),
			)
			if err := kb.Load(context.Background(), opts...); err != nil {
				t.Fatalf("Load() error = %v", err)
			}

			// Six documents would fit two requests of four if batches spanned
			// sources; each source instead contributes its own request.
			// 六篇文档若跨源组批，只需两次容量为四的请求；实际每个源分别发出自己的请求。
			want := []int{docsPerSource, docsPerSource, docsPerSource}
			if got := emb.requestSizes(); !slices.Equal(got, want) {
				t.Errorf("batch sizes = %v, want %v", got, want)
			}
			if got := emb.singleCallCount(); got != 0 {
				t.Errorf("per-document embedding calls = %d, want 0", got)
			}
		})
	}
}

// TestLoad_EmbeddingBatch_AllowsDeclaredDimensionMismatch documents that
// batches whose dimension differs from the embedder's declared dimension are
// stored rather than rejected. An embedder may report a configured default that
// the selected model does not honour, and the per-document path stores those
// vectors today. Every batch of the load meets the same mismatch, which is why
// the warning is emitted once per load rather than once per batch.
// 验证实际维数与声明维数不符时仍存储向量，以兼容不采用默认维数的模型和原有逐篇处理逻辑。各批次的差异相同，因此每次导入只警告一次。
func TestLoad_EmbeddingBatch_AllowsDeclaredDimensionMismatch(t *testing.T) {
	const docCount = 4
	const batchSize = 2

	var warnings atomic.Int64
	originalWarnf := log.WarnfContext
	log.WarnfContext = func(_ context.Context, format string, _ ...any) {
		if strings.Contains(format, "declared by the embedder") {
			warnings.Add(1)
		}
	}
	defer func() { log.WarnfContext = originalWarnf }()

	store := &batchRecordingVectorStore{}
	kb := New(WithSources([]source.Source{&mockSource{name: "test", docCount: docCount}}))
	kb.vectorStore = store
	// embeddingForText returns three components, so the declared dimension
	// below is the one the model does not honour.
	// 生成的向量有三个分量，与下面声明的维数不同。
	kb.embedder = &recordingBatchEmbedder{dimensions: 1536}

	if err := kb.Load(context.Background(),
		WithSourceConcurrency(1),
		WithDocConcurrency(1),
		WithEmbeddingBatchSize(batchSize),
		WithShowProgress(false),
		WithShowStats(false),
	); err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got := store.storedCount(); got != docCount {
		t.Errorf("documents persisted = %d, want %d", got, docCount)
	}
	// The load embeds docCount/batchSize batches, each meeting the mismatch.
	// 本次导入中每个批次的维数都与声明不符。
	if got := warnings.Load(); got != 1 {
		t.Errorf("dimension warnings = %d, want 1 for the whole load", got)
	}
}
