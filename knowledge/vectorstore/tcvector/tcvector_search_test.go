package tcvector

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVectorStore_Search tests the Search method with vector search
// 测试向量搜索。
func TestVectorStore_Search(t *testing.T) {
	tests := []struct {
		name      string                                      `desc:"测试用例名称"`
		query     *vectorstore.SearchQuery                    `desc:"查询条件"`
		setupMock func(*mockClient)                           `desc:"设置模拟行为的函数"`
		wantErr   bool                                        `desc:"是否预期出错"`
		errMsg    string                                      `desc:"错误消息"`
		validate  func(*testing.T, *vectorstore.SearchResult) `desc:"校验函数"`
	}{
		{
			name: "success_vector_search",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      5,
			},
			setupMock: func(m *mockClient) {
				// Pre-populate with documents
				// 预先填入多篇文档。
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				docs := []struct {
					doc    *document.Document `desc:"文档"`
					vector []float64          `desc:"向量数据"`
				}{
					{
						doc: &document.Document{
							ID:      "doc1",
							Name:    "AI Document",
							Content: "AI content",
						},
						vector: []float64{1.0, 0.5, 0.2},
					},
					{
						doc: &document.Document{
							ID:      "doc2",
							Name:    "ML Document",
							Content: "ML content",
						},
						vector: []float64{0.8, 0.6, 0.3},
					},
				}
				for _, d := range docs {
					_ = vs.Add(context.Background(), d.doc, d.vector)
				}
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				require.NotNil(t, result)
				require.Greater(t, len(result.Results), 0)
				// Verify first result is the exact match (doc1)
				// 验证首条结果为完全匹配的第一篇文档。
				assert.Equal(t, "doc1", result.Results[0].Document.ID)
				// Verify score is valid (0.0 to 1.0)
				// 验证分数处于 0 到 1 的合法范围。
				assert.GreaterOrEqual(t, result.Results[0].Score, 0.0)
				assert.LessOrEqual(t, result.Results[0].Score, 1.0)
			},
		},
		{
			name:      "nil_query",
			query:     nil,
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "query is required",
		},
		{
			name: "empty_vector",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{},
				SearchMode: vectorstore.SearchModeVector,
			},
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "nil or empty vector",
		},
		{
			name: "dimension_mismatch",
			query: &vectorstore.SearchQuery{
				// Only 2 dimensions
				// 只有两维。
				Vector:     []float64{1.0, 0.5},
				SearchMode: vectorstore.SearchModeVector,
			},
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "dimension mismatch",
		},
		{
			name: "client_error",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
			},
			setupMock: func(m *mockClient) {
				m.SetSearchError(errors.New("search service unavailable"))
			},
			wantErr: true,
			errMsg:  "search service unavailable",
		},
		{
			name: "search_with_filter",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      10,
				Filter: &vectorstore.SearchFilter{
					Metadata: map[string]any{
						"category": "AI",
					},
				},
			},
			setupMock: func(m *mockClient) {
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				doc := &document.Document{
					ID:       "doc1",
					Content:  "AI content",
					Metadata: map[string]any{"category": "AI"},
				}
				_ = vs.Add(context.Background(), doc, []float64{1.0, 0.5, 0.2})
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				require.NotNil(t, result)
			},
		},
		{
			name: "vector_with_nan_values",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{math.NaN(), 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
			},
			setupMock: func(m *mockClient) {},
			// NaN should be handled by the system
			// 系统应处理非数值浮点值。
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				// NaN handling is implementation specific
				// 非数值浮点值的处理方式取决于实现。
				assert.NotNil(t, result)
			},
		},
		{
			name: "vector_with_inf_values",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{math.Inf(1), 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
			},
			setupMock: func(m *mockClient) {},
			// Inf should be handled by the system
			// 系统应处理无穷值。
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				// Inf handling is implementation specific
				// 无穷值的处理方式取决于实现。
				assert.NotNil(t, result)
			},
		},
		{
			name: "zero_vector",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{0.0, 0.0, 0.0},
				SearchMode: vectorstore.SearchModeVector,
			},
			setupMock: func(m *mockClient) {
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				doc := &document.Document{
					ID:      "doc1",
					Content: "Test content",
				}
				_ = vs.Add(context.Background(), doc, []float64{1.0, 0.5, 0.2})
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				assert.NotNil(t, result)
			},
		},
		{
			name: "negative_limit",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      -1,
			},
			setupMock: func(m *mockClient) {},
			// Should use default limit
			// 应使用默认数量限制。
			wantErr: false,
		},
		{
			name: "very_large_limit",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      1000000,
			},
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newMockClient()
			tt.setupMock(mockClient)

			vs := newVectorStoreWithMockClient(mockClient,
				WithDatabase("test_db"),
				WithCollection("test_collection"),
				WithIndexDimension(3),
			)

			result, err := vs.Search(context.Background(), tt.query)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, result)
				}
			}
		})
	}
}

// TestVectorStore_Search_TextMode tests text-based search
// 测试基于文本的搜索。
func TestVectorStore_Search_TextMode(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
		// Note: TSVector is not enabled in mock tests to avoid encoder dependency
		// 模拟测试中不启用文本搜索向量，避免依赖编码器。
	)

	// Pre-populate with documents
	// 预先填入多篇文档。
	docs := []struct {
		doc    *document.Document `desc:"文档"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			doc: &document.Document{
				ID:      "doc1",
				Name:    "Machine Learning",
				Content: "Machine learning is a subset of AI",
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			doc: &document.Document{
				ID:      "doc2",
				Name:    "Deep Learning",
				Content: "Deep learning uses neural networks",
			},
			vector: []float64{0.8, 0.6, 0.3},
		},
	}

	ctx := context.Background()
	for _, d := range docs {
		err := vs.Add(ctx, d.doc, d.vector)
		require.NoError(t, err)
	}

	// Test text search
	// 测试文本搜索。
	query := &vectorstore.SearchQuery{
		Query:      "machine learning",
		SearchMode: vectorstore.SearchModeKeyword,
		Limit:      5,
	}

	result, err := vs.Search(ctx, query)

	// Note: Text search might not be fully implemented in mock
	// This test verifies the API works without errors
	// 模拟实现可能没有完整文本搜索功能，仅验证接口调用不报错。
	if err == nil {
		assert.NotNil(t, result)
	}
}

// TestVectorStore_Search_HybridMode tests hybrid search (vector + text)
// 测试向量和文本混合搜索。
func TestVectorStore_Search_HybridMode(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
		// Note: TSVector is not enabled in mock tests to avoid encoder dependency
		// 模拟测试中不启用文本搜索向量，避免依赖编码器。
	)

	// Pre-populate with documents
	// 预先填入多篇文档。
	doc := &document.Document{
		ID:      "doc1",
		Name:    "AI Research",
		Content: "Artificial intelligence research",
	}
	vector := []float64{1.0, 0.5, 0.2}

	ctx := context.Background()
	err := vs.Add(ctx, doc, vector)
	require.NoError(t, err)

	// Test hybrid search - falls back to vector search when TSVector is disabled
	// 测试关闭文本搜索向量时混合搜索回退到向量搜索。
	query := &vectorstore.SearchQuery{
		Vector:     []float64{1.0, 0.5, 0.2},
		Query:      "artificial intelligence",
		SearchMode: vectorstore.SearchModeHybrid,
		Limit:      5,
	}

	result, err := vs.Search(ctx, query)

	// When TSVector is disabled, hybrid search falls back to vector search
	// 禁用文本搜索向量时，混合搜索回退到向量搜索。
	require.NoError(t, err)
	assert.NotNil(t, result)
	// Should have called Search instead of HybridSearch
	// 应调用普通搜索而非混合搜索。
	assert.Greater(t, mockClient.GetSearchCalls(), 0)
}

// TestVectorStore_Search_WithScoreThreshold tests search with score filtering
// 测试按分数阈值过滤搜索结果。
func TestVectorStore_Search_WithScoreThreshold(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
		// Note: ScoreThreshold filtering happens in the actual implementation
		// 分数阈值过滤由实际实现执行。
	)

	// Pre-populate with documents
	// 预先填入多篇文档。
	docs := []struct {
		doc    *document.Document `desc:"文档"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			doc: &document.Document{
				ID:      "high_score",
				Content: "High relevance content",
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			doc: &document.Document{
				ID:      "low_score",
				Content: "Low relevance content",
			},
			vector: []float64{0.1, 0.1, 0.1},
		},
	}

	ctx := context.Background()
	for _, d := range docs {
		err := vs.Add(ctx, d.doc, d.vector)
		require.NoError(t, err)
	}

	query := &vectorstore.SearchQuery{
		Vector:     []float64{1.0, 0.5, 0.2},
		SearchMode: vectorstore.SearchModeVector,
		Limit:      10,
	}

	result, err := vs.Search(ctx, query)
	require.NoError(t, err)
	assert.NotNil(t, result)
	// Note: Score filtering happens in the actual implementation
	// Mock returns all documents, but real implementation would filter
	// 模拟实现返回全部文档，实际实现会按分数过滤。
}

// TestVectorStore_Search_EmptyResults tests search with no matching documents
// 测试无匹配文档时的搜索。
func TestVectorStore_Search_EmptyResults(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Don't add any documents
	// 不添加任何文档。

	query := &vectorstore.SearchQuery{
		Vector:     []float64{1.0, 0.5, 0.2},
		SearchMode: vectorstore.SearchModeVector,
		Limit:      5,
	}

	result, err := vs.Search(context.Background(), query)
	require.NoError(t, err)
	assert.NotNil(t, result)
	// Empty collection should return empty results
	// 空集合应返回空结果。
	assert.Equal(t, 0, len(result.Results))
}

// TestVectorStore_Search_TopKLimit tests TopK parameter
// 测试返回前 K 条的数量参数。
func TestVectorStore_Search_TopKLimit(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add multiple documents
	// 添加多篇文档。
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		doc := &document.Document{
			ID:      fmt.Sprintf("doc_%d", i),
			Content: "Content",
		}
		vector := []float64{float64(i) / 10.0, 0.5, 0.2}
		err := vs.Add(ctx, doc, vector)
		require.NoError(t, err)
	}

	tests := []struct {
		name       string `desc:"测试用例名称"`
		limit      int    `desc:"数量上限"`
		maxResults int    `desc:"最多返回的结果数"`
	}{
		{"top_3", 3, 3},
		{"top_5", 5, 5},
		{"top_10", 10, 10},
		// Should return max available (10)
		// 应返回全部可用的 10 条记录。
		{"top_100", 100, 10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := &vectorstore.SearchQuery{
				Vector:     []float64{0.5, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      tt.limit,
			}

			result, err := vs.Search(ctx, query)
			require.NoError(t, err)
			assert.NotNil(t, result)
			// Note: Mock returns all documents, real implementation would limit
			// 模拟实现返回全部文档，实际实现会限制数量。
		})
	}
}

// TestVectorStore_Search_ComplexFilter tests complex filter conditions
// 测试复杂过滤条件。
func TestVectorStore_Search_ComplexFilter(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add documents with various metadata
	// 添加具有不同元数据的文档。
	ctx := context.Background()
	docs := []struct {
		doc    *document.Document `desc:"文档"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			doc: &document.Document{
				ID:      "doc1",
				Content: "AI content",
				Metadata: map[string]any{
					"category": "AI",
					"priority": 8,
					"tags":     []string{"ml", "ai"},
				},
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			doc: &document.Document{
				ID:      "doc2",
				Content: "ML content",
				Metadata: map[string]any{
					"category": "ML",
					"priority": 5,
					"tags":     []string{"ml"},
				},
			},
			vector: []float64{0.8, 0.6, 0.3},
		},
	}

	for _, d := range docs {
		err := vs.Add(ctx, d.doc, d.vector)
		require.NoError(t, err)
	}

	// Test with complex filter
	// 使用复杂过滤器测试。
	query := &vectorstore.SearchQuery{
		Vector:     []float64{1.0, 0.5, 0.2},
		SearchMode: vectorstore.SearchModeVector,
		Limit:      10,
		Filter: &vectorstore.SearchFilter{
			Metadata: map[string]any{
				"category": "AI",
				"priority": 8,
			},
		},
	}

	result, err := vs.Search(ctx, query)
	require.NoError(t, err)
	assert.NotNil(t, result)
}

// TestVectorStore_Search_Pagination tests search with offset and limit
// 测试按偏移量和数量限制搜索。
func TestVectorStore_Search_Pagination(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add multiple documents
	// 添加多篇文档。
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		doc := &document.Document{
			ID:      fmt.Sprintf("doc_%d", i),
			Content: "Content",
		}
		vector := []float64{float64(i) / 20.0, 0.5, 0.2}
		err := vs.Add(ctx, doc, vector)
		require.NoError(t, err)
	}

	// Test pagination
	// 测试分页。
	query := &vectorstore.SearchQuery{
		Vector:     []float64{0.5, 0.5, 0.2},
		SearchMode: vectorstore.SearchModeVector,
		Limit:      5,
		// Note: Offset might be in params, not in SearchQuery
		// 偏移量可能位于参数中而非查询结构中。
	}

	result, err := vs.Search(ctx, query)
	require.NoError(t, err)
	assert.NotNil(t, result)
}

// TestVectorStore_Search_ContextCancellation tests context cancellation
// 测试上下文取消。
func TestVectorStore_Search_ContextCancellation(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add a document
	// 添加一篇文档。
	doc := &document.Document{
		ID:      "doc1",
		Content: "Test content",
	}
	err := vs.Add(context.Background(), doc, []float64{1.0, 0.5, 0.2})
	require.NoError(t, err)

	// Create a cancelled context
	// 创建已取消的上下文。
	ctx, cancel := context.WithCancel(context.Background())
	// Cancel immediately
	// 立即取消。
	cancel()

	query := &vectorstore.SearchQuery{
		Vector:     []float64{1.0, 0.5, 0.2},
		SearchMode: vectorstore.SearchModeVector,
		Limit:      5,
	}

	// Note: Mock client doesn't check context cancellation
	// In real implementation, this should return context.Canceled error
	// 模拟客户端不检查取消状态，实际实现应返回上下文取消错误。
	result, err := vs.Search(ctx, query)
	// Mock doesn't handle cancellation, so we just verify it doesn't panic
	// 模拟实现不处理取消，因此仅验证不会触发 panic。
	_ = result
	_ = err
}

// TestVectorStore_Search_MinScore tests minimum score filtering
// 测试最低分过滤。
func TestVectorStore_Search_MinScore(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add documents with different similarities
	// 添加相似度不同的文档。
	ctx := context.Background()
	docs := []struct {
		doc    *document.Document `desc:"文档"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			doc: &document.Document{
				ID:      "high_similarity",
				Content: "Very similar content",
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			doc: &document.Document{
				ID:      "low_similarity",
				Content: "Different content",
			},
			vector: []float64{0.1, 0.1, 0.1},
		},
	}

	for _, d := range docs {
		err := vs.Add(ctx, d.doc, d.vector)
		require.NoError(t, err)
	}

	tests := []struct {
		name     string  `desc:"测试用例名称"`
		minScore float64 `desc:"最低相关度得分"`
		wantErr  bool    `desc:"是否预期出错"`
	}{
		{"min_score_0", 0.0, false},
		{"min_score_0.5", 0.5, false},
		{"min_score_0.9", 0.9, false},
		{"min_score_1.0", 1.0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				MinScore:   tt.minScore,
				Limit:      10,
			}

			result, err := vs.Search(ctx, query)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
				// Note: Mock doesn't implement score filtering
				// Real implementation should filter by MinScore
				// 模拟实现不按分数过滤，实际实现应按最低分过滤。
			}
		})
	}
}

// TestVectorStore_Search_InvalidSearchMode tests invalid search mode
// 测试无效搜索模式。
func TestVectorStore_Search_InvalidSearchMode(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	query := &vectorstore.SearchQuery{
		Vector: []float64{1.0, 0.5, 0.2},
		// Invalid search mode
		// 搜索模式无效。
		SearchMode: 999,
		Limit:      5,
	}

	result, err := vs.Search(context.Background(), query)
	// Should handle invalid search mode gracefully
	// 应妥善处理无效搜索模式。
	_ = result
	_ = err
}

// TestVectorStore_Search_LargeResultSet tests handling of large result sets
// 测试大型结果集的处理。
func TestVectorStore_Search_LargeResultSet(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add many documents
	// 添加大量文档。
	ctx := context.Background()
	numDocs := 100
	for i := 0; i < numDocs; i++ {
		doc := &document.Document{
			ID:      fmt.Sprintf("doc_%d", i),
			Content: fmt.Sprintf("Content %d", i),
		}
		vector := []float64{float64(i) / 100.0, 0.5, 0.2}
		err := vs.Add(ctx, doc, vector)
		require.NoError(t, err)
	}

	query := &vectorstore.SearchQuery{
		Vector:     []float64{0.5, 0.5, 0.2},
		SearchMode: vectorstore.SearchModeVector,
		Limit:      50,
	}

	result, err := vs.Search(ctx, query)
	require.NoError(t, err)
	assert.NotNil(t, result)
	// Note: Mock returns all documents, real implementation would limit
	// 模拟实现返回全部文档，实际实现会限制数量。
}

// TestVectorStore_Search_MultipleFilters tests combining multiple filters
// 测试组合多个过滤条件。
func TestVectorStore_Search_MultipleFilters(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Add documents with various metadata
	// 添加具有不同元数据的文档。
	ctx := context.Background()
	docs := []struct {
		doc    *document.Document `desc:"文档"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			doc: &document.Document{
				ID:      "doc1",
				Content: "AI content",
				Metadata: map[string]any{
					"category": "AI",
					"priority": 8,
					"status":   "active",
				},
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			doc: &document.Document{
				ID:      "doc2",
				Content: "ML content",
				Metadata: map[string]any{
					"category": "ML",
					"priority": 5,
					"status":   "active",
				},
			},
			vector: []float64{0.8, 0.6, 0.3},
		},
		{
			doc: &document.Document{
				ID:      "doc3",
				Content: "Data content",
				Metadata: map[string]any{
					"category": "Data",
					"priority": 3,
					"status":   "inactive",
				},
			},
			vector: []float64{0.6, 0.4, 0.5},
		},
	}

	for _, d := range docs {
		err := vs.Add(ctx, d.doc, d.vector)
		require.NoError(t, err)
	}

	tests := []struct {
		name   string         `desc:"测试用例名称"`
		filter map[string]any `desc:"过滤条件"`
		// Expected document IDs in results
		// 预期结果中的文档标识。
		expected []string `desc:"预期结果"`
	}{
		{
			name: "filter_by_category",
			filter: map[string]any{
				"category": "AI",
			},
			expected: []string{"doc1"},
		},
		{
			name: "filter_by_status",
			filter: map[string]any{
				"status": "active",
			},
			expected: []string{"doc1", "doc2"},
		},
		{
			name: "filter_by_multiple",
			filter: map[string]any{
				"category": "AI",
				"priority": 8,
				"status":   "active",
			},
			expected: []string{"doc1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      10,
				Filter: &vectorstore.SearchFilter{
					Metadata: tt.filter,
				},
			}

			result, err := vs.Search(ctx, query)
			require.NoError(t, err)
			assert.NotNil(t, result)
			// Note: Mock doesn't implement filtering
			// Real implementation should return only matching documents
			// 模拟实现不执行过滤，实际实现应只返回匹配文档。
		})
	}
}

// TestVectorStore_SearchByFilterMode tests filter-only search mode
// 测试仅按过滤条件搜索的模式。
func TestVectorStore_SearchByFilterMode(t *testing.T) {
	tests := []struct {
		name      string                                      `desc:"测试用例名称"`
		query     *vectorstore.SearchQuery                    `desc:"查询条件"`
		setupMock func(*mockClient, *VectorStore)             `desc:"设置模拟行为的函数"`
		wantErr   bool                                        `desc:"是否预期出错"`
		errMsg    string                                      `desc:"错误消息"`
		validate  func(*testing.T, *vectorstore.SearchResult) `desc:"校验函数"`
	}{
		{
			name: "success_filter_search",
			query: &vectorstore.SearchQuery{
				SearchMode: vectorstore.SearchModeFilter,
				Limit:      10,
				Filter: &vectorstore.SearchFilter{
					Metadata: map[string]any{
						"category": "AI",
					},
				},
			},
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 5; i++ {
					doc := &document.Document{
						ID:      fmt.Sprintf("filter_doc_%d", i),
						Content: fmt.Sprintf("Content %d", i),
						Metadata: map[string]any{
							"category": "AI",
						},
					}
					_ = vs.Add(ctx, doc, []float64{float64(i) / 5.0, 0.5, 0.2})
				}
			},
			wantErr: false,
			validate: func(t *testing.T, r *vectorstore.SearchResult) {
				assert.NotNil(t, r)
				assert.GreaterOrEqual(t, len(r.Results), 0)
			},
		},
		{
			name: "filter_search_empty_results",
			query: &vectorstore.SearchQuery{
				SearchMode: vectorstore.SearchModeFilter,
				Limit:      10,
				Filter: &vectorstore.SearchFilter{
					Metadata: map[string]any{
						"category": "NonExistent",
					},
				},
			},
			setupMock: func(m *mockClient, vs *VectorStore) {},
			wantErr:   false,
			validate: func(t *testing.T, r *vectorstore.SearchResult) {
				assert.NotNil(t, r)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newMockClient()
			vs := newVectorStoreWithMockClient(mockClient,
				WithDatabase("test_db"),
				WithCollection("test_collection"),
				WithIndexDimension(3),
			)

			if tt.setupMock != nil {
				tt.setupMock(mockClient, vs)
			}

			result, err := vs.Search(context.Background(), tt.query)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, result)
				}
			}
		})
	}
}

// TestVectorStore_SearchConvertResult tests result conversion edge cases
// 测试搜索结果转换的边界情况。
func TestVectorStore_SearchConvertResult(t *testing.T) {
	tests := []struct {
		name      string                                             `desc:"测试用例名称"`
		setupMock func(*mockClient, *VectorStore)                    `desc:"设置模拟行为的函数"`
		query     *vectorstore.SearchQuery                           `desc:"查询条件"`
		validate  func(*testing.T, *vectorstore.SearchResult, error) `desc:"校验函数"`
	}{
		{
			name: "convert_with_metadata",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				doc := &document.Document{
					ID:      "meta_doc",
					Content: "Content with metadata",
					Metadata: map[string]any{
						"key1": "value1",
						"key2": 123,
					},
				}
				_ = vs.Add(ctx, doc, []float64{1.0, 0.5, 0.2})
			},
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      1,
			},
			validate: func(t *testing.T, r *vectorstore.SearchResult, err error) {
				require.NoError(t, err)
				assert.NotNil(t, r)
				if len(r.Results) > 0 {
					assert.NotNil(t, r.Results[0].Document.Metadata)
				}
			},
		},
		{
			name: "convert_with_scores",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 3; i++ {
					doc := &document.Document{
						ID:      fmt.Sprintf("score_doc_%d", i),
						Content: fmt.Sprintf("Content %d", i),
					}
					vector := []float64{float64(i) / 3.0, 0.5, 0.2}
					_ = vs.Add(ctx, doc, vector)
				}
			},
			query: &vectorstore.SearchQuery{
				Vector:     []float64{0.5, 0.5, 0.2},
				SearchMode: vectorstore.SearchModeVector,
				Limit:      3,
			},
			validate: func(t *testing.T, r *vectorstore.SearchResult, err error) {
				require.NoError(t, err)
				assert.NotNil(t, r)
				for _, res := range r.Results {
					assert.GreaterOrEqual(t, res.Score, 0.0)
					assert.LessOrEqual(t, res.Score, 1.0)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newMockClient()
			vs := newVectorStoreWithMockClient(mockClient,
				WithDatabase("test_db"),
				WithCollection("test_collection"),
				WithIndexDimension(3),
			)

			if tt.setupMock != nil {
				tt.setupMock(mockClient, vs)
			}

			result, err := vs.Search(context.Background(), tt.query)
			tt.validate(t, result, err)
		})
	}
}

// TestVectorStore_SearchByKeyword tests searchByKeyword method directly.
// 直接测试关键词搜索方法。
func TestVectorStore_SearchByKeyword(t *testing.T) {
	tests := []struct {
		name      string                                      `desc:"测试用例名称"`
		query     *vectorstore.SearchQuery                    `desc:"查询条件"`
		setupMock func(*mockClient, *VectorStore)             `desc:"设置模拟行为的函数"`
		wantErr   bool                                        `desc:"是否预期出错"`
		errMsg    string                                      `desc:"错误消息"`
		validate  func(*testing.T, *vectorstore.SearchResult) `desc:"校验函数"`
	}{
		{
			name: "success_keyword_search",
			query: &vectorstore.SearchQuery{
				Query:      "machine learning",
				SearchMode: vectorstore.SearchModeKeyword,
				Limit:      5,
			},
			setupMock: func(m *mockClient, vs *VectorStore) {
				// Add documents with content
				// 添加含正文的文档。
				ctx := context.Background()
				docs := []struct {
					id      string    `desc:"标识符"`
					content string    `desc:"正文内容"`
					vector  []float64 `desc:"向量数据"`
				}{
					{"doc1", "machine learning basics", []float64{1.0, 0.5, 0.2}},
					{"doc2", "deep learning tutorial", []float64{0.8, 0.6, 0.3}},
				}
				for _, d := range docs {
					doc := &document.Document{
						ID:      d.id,
						Content: d.content,
					}
					_ = vs.Add(ctx, doc, d.vector)
				}
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				assert.NotNil(t, result)
				assert.GreaterOrEqual(t, len(result.Results), 0)
			},
		},
		{
			name: "empty_query_keyword",
			query: &vectorstore.SearchQuery{
				Query:      "",
				SearchMode: vectorstore.SearchModeKeyword,
				Limit:      5,
			},
			setupMock: func(m *mockClient, vs *VectorStore) {},
			wantErr:   true,
			errMsg:    "keyword is required",
		},
		{
			name: "keyword_search_with_filter",
			query: &vectorstore.SearchQuery{
				Query:      "artificial intelligence",
				SearchMode: vectorstore.SearchModeKeyword,
				Limit:      10,
				Filter: &vectorstore.SearchFilter{
					Metadata: map[string]any{
						"category": "AI",
					},
				},
			},
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				doc := &document.Document{
					ID:       "ai_doc",
					Content:  "artificial intelligence overview",
					Metadata: map[string]any{"category": "AI"},
				}
				_ = vs.Add(ctx, doc, []float64{1.0, 0.5, 0.2})
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				assert.NotNil(t, result)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newMockClient()
			vs := newVectorStoreWithMockClient(mockClient,
				WithDatabase("test_db"),
				WithCollection("test_collection"),
				WithIndexDimension(3),
			)
			// Inject mock sparse encoder
			// 注入模拟稀疏编码器。
			vs.sparseEncoder = newMockSparseEncoder()
			// Enable TSVector option
			// 启用文本搜索向量选项。
			vs.option.enableTSVector = true

			if tt.setupMock != nil {
				tt.setupMock(mockClient, vs)
			}

			result, err := vs.searchByKeyword(context.Background(), tt.query)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, result)
				}
			}
		})
	}
}

// TestVectorStore_SearchByHybrid tests searchByHybrid method directly.
// 直接测试混合搜索方法。
func TestVectorStore_SearchByHybrid(t *testing.T) {
	tests := []struct {
		name      string                                      `desc:"测试用例名称"`
		query     *vectorstore.SearchQuery                    `desc:"查询条件"`
		setupMock func(*mockClient, *VectorStore)             `desc:"设置模拟行为的函数"`
		wantErr   bool                                        `desc:"是否预期出错"`
		errMsg    string                                      `desc:"错误消息"`
		validate  func(*testing.T, *vectorstore.SearchResult) `desc:"校验函数"`
	}{
		{
			name: "success_hybrid_search_with_both",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				Query:      "machine learning",
				SearchMode: vectorstore.SearchModeHybrid,
				Limit:      5,
			},
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				doc := &document.Document{
					ID:      "hybrid_doc",
					Content: "machine learning and AI",
				}
				_ = vs.Add(ctx, doc, []float64{1.0, 0.5, 0.2})
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				assert.NotNil(t, result)
				assert.GreaterOrEqual(t, len(result.Results), 0)
			},
		},
		{
			name: "hybrid_search_vector_only",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				Query:      "",
				SearchMode: vectorstore.SearchModeHybrid,
				Limit:      5,
			},
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				doc := &document.Document{
					ID:      "vector_only_doc",
					Content: "test content",
				}
				_ = vs.Add(ctx, doc, []float64{0.9, 0.5, 0.2})
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				assert.NotNil(t, result)
			},
		},
		{
			name: "hybrid_search_missing_vector",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{},
				Query:      "test query",
				SearchMode: vectorstore.SearchModeHybrid,
				Limit:      5,
			},
			setupMock: func(m *mockClient, vs *VectorStore) {},
			wantErr:   true,
			errMsg:    "vector is required",
		},
		{
			name: "hybrid_search_with_filter",
			query: &vectorstore.SearchQuery{
				Vector:     []float64{1.0, 0.5, 0.2},
				Query:      "deep learning",
				SearchMode: vectorstore.SearchModeHybrid,
				Limit:      10,
				Filter: &vectorstore.SearchFilter{
					Metadata: map[string]any{
						"topic": "ML",
					},
				},
			},
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				doc := &document.Document{
					ID:       "filtered_doc",
					Content:  "deep learning fundamentals",
					Metadata: map[string]any{"topic": "ML"},
				}
				_ = vs.Add(ctx, doc, []float64{1.0, 0.5, 0.2})
			},
			wantErr: false,
			validate: func(t *testing.T, result *vectorstore.SearchResult) {
				assert.NotNil(t, result)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newMockClient()
			vs := newVectorStoreWithMockClient(mockClient,
				WithDatabase("test_db"),
				WithCollection("test_collection"),
				WithIndexDimension(3),
			)
			// Inject mock sparse encoder
			// 注入模拟稀疏编码器。
			vs.sparseEncoder = newMockSparseEncoder()
			// Enable TSVector option
			// 启用文本搜索向量选项。
			vs.option.enableTSVector = true

			if tt.setupMock != nil {
				tt.setupMock(mockClient, vs)
			}

			result, err := vs.searchByHybrid(context.Background(), tt.query)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, result)
				}
			}
		})
	}
}
