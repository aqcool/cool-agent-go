package knowledge

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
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
