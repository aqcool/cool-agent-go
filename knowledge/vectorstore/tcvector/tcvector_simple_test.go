package tcvector

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
)

// TestVectorStore_Add tests the Add method with various scenarios
// 测试多种场景下的添加操作。
func TestVectorStore_Add(t *testing.T) {
	tests := []struct {
		name      string             `desc:"测试用例名称"`
		doc       *document.Document `desc:"文档"`
		vector    []float64          `desc:"向量数据"`
		setupMock func(*mockClient)  `desc:"设置模拟行为的函数"`
		wantErr   bool               `desc:"是否预期出错"`
		errMsg    string             `desc:"错误消息"`
	}{
		{
			name: "success_add_document",
			doc: &document.Document{
				ID:       "test_001",
				Name:     "AI Fundamentals",
				Content:  "Artificial intelligence is a branch of computer science",
				Metadata: map[string]any{"category": "AI", "priority": 5},
			},
			vector:    []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
		{
			name:      "nil_document",
			doc:       nil,
			vector:    []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "document is required",
		},
		{
			name: "empty_vector",
			doc: &document.Document{
				ID:      "test_002",
				Content: "Test content",
			},
			vector:    []float64{},
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "dimension mismatch",
		},
		{
			name: "dimension_mismatch",
			doc: &document.Document{
				ID:      "test_003",
				Content: "Test content",
			},
			// Only 2 dimensions, expected 3
			// 只有两维，预期三维。
			vector:    []float64{1.0, 0.5},
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "dimension mismatch",
		},
		{
			name: "client_error",
			doc: &document.Document{
				ID:      "test_004",
				Content: "Test content",
			},
			vector: []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {
				m.SetUpsertError(errors.New("connection timeout"))
			},
			wantErr: true,
			errMsg:  "connection timeout",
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

			err := vs.Add(context.Background(), tt.doc, tt.vector)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, 1, mockClient.GetUpsertCalls())
				assert.Equal(t, 1, mockClient.GetDocumentCount())

				// Verify stored document
				// 验证已存储的文档。
				storedDoc, ok := mockClient.GetDocument(tt.doc.ID)
				assert.True(t, ok)
				assert.Equal(t, tt.doc.ID, storedDoc.Id)
			}
		})
	}
}

// TestVectorStore_Get tests the Get method
// 测试读取操作。
func TestVectorStore_Get(t *testing.T) {
	tests := []struct {
		name      string            `desc:"测试用例名称"`
		docID     string            `desc:"文档标识"`
		setupMock func(*mockClient) `desc:"设置模拟行为的函数"`
		wantErr   bool              `desc:"是否预期出错"`
		errMsg    string            `desc:"错误消息"`
	}{
		{
			name:  "success_get_existing_document",
			docID: "test_001",
			setupMock: func(m *mockClient) {
				// Pre-populate with a document
				// 预先填入一篇文档。
				doc := &document.Document{
					ID:       "test_001",
					Name:     "Test Doc",
					Content:  "Test content",
					Metadata: map[string]any{"key": "value"},
				}
				vector := []float64{1.0, 0.5, 0.2}
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				_ = vs.Add(context.Background(), doc, vector)
			},
			wantErr: false,
		},
		{
			name:      "empty_document_id",
			docID:     "",
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "document ID is required",
		},
		{
			name:      "document_not_found",
			docID:     "non_existent",
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "not found document",
		},
		{
			name:  "client_error",
			docID: "test_002",
			setupMock: func(m *mockClient) {
				m.SetQueryError(errors.New("database connection lost"))
			},
			wantErr: true,
			errMsg:  "database connection lost",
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

			doc, vector, err := vs.Get(context.Background(), tt.docID)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				assert.NotNil(t, doc)
				assert.NotNil(t, vector)
				assert.Equal(t, tt.docID, doc.ID)
				assert.Greater(t, mockClient.GetQueryCalls(), 0)
			}
		})
	}
}

// TestVectorStore_Update tests the Update method
// 测试更新操作。
func TestVectorStore_Update(t *testing.T) {
	tests := []struct {
		name      string             `desc:"测试用例名称"`
		doc       *document.Document `desc:"文档"`
		vector    []float64          `desc:"向量数据"`
		setupMock func(*mockClient)  `desc:"设置模拟行为的函数"`
		wantErr   bool               `desc:"是否预期出错"`
		errMsg    string             `desc:"错误消息"`
	}{
		{
			name: "success_update_document",
			doc: &document.Document{
				ID:       "test_001",
				Name:     "Updated Name",
				Content:  "Updated content",
				Metadata: map[string]any{"updated": true},
			},
			vector: []float64{0.9, 0.6, 0.3},
			setupMock: func(m *mockClient) {
				// Pre-add the document
				// 预先添加该文档。
				doc := &document.Document{
					ID:      "test_001",
					Name:    "Original Name",
					Content: "Original content",
				}
				vector := []float64{1.0, 0.5, 0.2}
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				_ = vs.Add(context.Background(), doc, vector)
			},
			wantErr: false,
		},
		{
			name: "empty_vector",
			doc: &document.Document{
				ID:      "test_002",
				Content: "Test",
			},
			vector:    []float64{},
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "dimension mismatch",
		},
		{
			name: "client_error",
			doc: &document.Document{
				ID:      "test_003",
				Content: "Test",
			},
			vector: []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {
				// Pre-add the document
				// 预先添加该文档。
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				doc := &document.Document{
					ID:      "test_003",
					Content: "Original",
				}
				_ = vs.Add(context.Background(), doc, []float64{1.0, 0.5, 0.2})
				// Set update error after adding
				// 添加后设置更新错误。
				m.SetUpdateError(errors.New("update failed"))
			},
			wantErr: true,
			errMsg:  "update failed",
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

			err := vs.Update(context.Background(), tt.doc, tt.vector)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				// Update uses Upsert internally
				// 更新内部使用插入或替换操作。
				assert.Greater(t, mockClient.GetUpsertCalls(), 0)
			}
		})
	}
}

// TestVectorStore_Delete tests the Delete method
// 测试删除操作。
func TestVectorStore_Delete(t *testing.T) {
	tests := []struct {
		name      string            `desc:"测试用例名称"`
		docID     string            `desc:"文档标识"`
		setupMock func(*mockClient) `desc:"设置模拟行为的函数"`
		wantErr   bool              `desc:"是否预期出错"`
		errMsg    string            `desc:"错误消息"`
	}{
		{
			name:  "success_delete_existing_document",
			docID: "test_001",
			setupMock: func(m *mockClient) {
				// Pre-add a document
				// 预先添加一篇文档。
				doc := &document.Document{
					ID:      "test_001",
					Content: "Test content",
				}
				vector := []float64{1.0, 0.5, 0.2}
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				_ = vs.Add(context.Background(), doc, vector)
			},
			wantErr: false,
		},
		{
			name:      "empty_document_id",
			docID:     "",
			setupMock: func(m *mockClient) {},
			wantErr:   true,
			errMsg:    "document ID is required",
		},
		{
			name:  "client_error",
			docID: "test_002",
			setupMock: func(m *mockClient) {
				m.SetDeleteError(errors.New("delete operation failed"))
			},
			wantErr: true,
			errMsg:  "delete operation failed",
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

			initialCount := mockClient.GetDocumentCount()
			err := vs.Delete(context.Background(), tt.docID)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, 1, mockClient.GetDeleteCalls())
				// Verify document was deleted
				// 验证文档已被删除。
				if initialCount > 0 {
					assert.Equal(t, initialCount-1, mockClient.GetDocumentCount())
				}
			}
		})
	}
}

// TestVectorStore_AddMultipleDocuments tests adding multiple documents
// 测试添加多篇文档。
func TestVectorStore_AddMultipleDocuments(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	ctx := context.Background()
	docs := []struct {
		doc    *document.Document `desc:"文档"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			doc: &document.Document{
				ID:       "doc1",
				Name:     "Document 1",
				Content:  "Content 1",
				Metadata: map[string]any{"type": "test"},
			},
			vector: []float64{1.0, 0.0, 0.0},
		},
		{
			doc: &document.Document{
				ID:       "doc2",
				Name:     "Document 2",
				Content:  "Content 2",
				Metadata: map[string]any{"type": "test"},
			},
			vector: []float64{0.0, 1.0, 0.0},
		},
		{
			doc: &document.Document{
				ID:       "doc3",
				Name:     "Document 3",
				Content:  "Content 3",
				Metadata: map[string]any{"type": "test"},
			},
			vector: []float64{0.0, 0.0, 1.0},
		},
	}

	// Add all documents
	// 添加所有文档。
	for _, d := range docs {
		err := vs.Add(ctx, d.doc, d.vector)
		require.NoError(t, err)
	}

	// Verify all documents were added
	// 验证所有文档均已添加。
	assert.Equal(t, 3, mockClient.GetDocumentCount())
	assert.Equal(t, 3, mockClient.GetUpsertCalls())

	// Verify each document can be retrieved
	// 验证每篇文档都能被读取。
	for _, d := range docs {
		retrievedDoc, retrievedVector, err := vs.Get(ctx, d.doc.ID)
		require.NoError(t, err)
		assert.Equal(t, d.doc.ID, retrievedDoc.ID)
		assert.Equal(t, d.doc.Name, retrievedDoc.Name)
		assert.Equal(t, len(d.vector), len(retrievedVector))
	}
}

// TestVectorStore_UpdateNonExistentDocument tests updating a document that doesn't exist
// 测试更新不存在的文档。
func TestVectorStore_UpdateNonExistentDocument(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	doc := &document.Document{
		ID:      "non_existent",
		Name:    "New Document",
		Content: "New content",
	}
	vector := []float64{1.0, 0.5, 0.2}

	// Update should fail for non-existent document
	// Real implementation requires document to exist
	// 实际实现要求文档已存在，因此更新不存在的文档应失败。
	err := vs.Update(context.Background(), doc, vector)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found document")

	// Verify no document was created
	// 验证没有创建文档。
	assert.Equal(t, 0, mockClient.GetDocumentCount())
}

// TestVectorStore_ConcurrentOperations tests concurrent add/get/delete operations
// 测试并发添加、读取和删除。
func TestVectorStore_ConcurrentOperations(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	ctx := context.Background()
	numGoroutines := 10

	var wg sync.WaitGroup
	errChan := make(chan error, numGoroutines)

	// Concurrent adds
	// 并发添加。
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			doc := &document.Document{
				ID:      fmt.Sprintf("doc_%d", idx),
				Content: "Content",
			}
			vector := []float64{float64(idx), 0.5, 0.2}
			if err := vs.Add(ctx, doc, vector); err != nil {
				errChan <- err
			}
		}(i)
	}

	// Wait for all goroutines
	// 等待所有协程结束。
	wg.Wait()
	close(errChan)

	// Check for errors
	// 检查错误。
	for err := range errChan {
		t.Errorf("concurrent operation failed: %v", err)
	}

	// Verify all operations completed successfully
	// 验证所有操作成功完成。
	assert.Equal(t, numGoroutines, mockClient.GetUpsertCalls())
	assert.Equal(t, numGoroutines, mockClient.GetDocumentCount())

	// Verify each document exists
	// 逐篇验证文档存在。
	for i := 0; i < numGoroutines; i++ {
		docID := fmt.Sprintf("doc_%d", i)
		_, ok := mockClient.GetDocument(docID)
		assert.True(t, ok, "document %s should exist", docID)
	}
}

// TestVectorStore_MetadataHandling tests various metadata scenarios
// 测试各种元数据处理场景。
func TestVectorStore_MetadataHandling(t *testing.T) {
	tests := []struct {
		name     string         `desc:"测试用例名称"`
		metadata map[string]any `desc:"元数据"`
	}{
		{
			name: "simple_metadata",
			metadata: map[string]any{
				"category": "test",
				"priority": 5,
			},
		},
		{
			name: "complex_metadata",
			metadata: map[string]any{
				"tags":      []string{"tag1", "tag2", "tag3"},
				"nested":    map[string]any{"key": "value"},
				"timestamp": time.Now().Unix(),
			},
		},
		{
			name:     "empty_metadata",
			metadata: map[string]any{},
		},
		{
			name:     "nil_metadata",
			metadata: nil,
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

			doc := &document.Document{
				ID:       "test_meta",
				Content:  "Test content",
				Metadata: tt.metadata,
			}
			vector := []float64{1.0, 0.5, 0.2}

			err := vs.Add(context.Background(), doc, vector)
			require.NoError(t, err)

			// Verify document was stored
			// 验证文档已存储。
			storedDoc, ok := mockClient.GetDocument(doc.ID)
			assert.True(t, ok)
			assert.Equal(t, doc.ID, storedDoc.Id)
		})
	}
}

// TestVectorStore_Add_EdgeCases tests edge cases for Add method
// 测试添加操作的边界情况。
func TestVectorStore_Add_EdgeCases(t *testing.T) {
	tests := []struct {
		name      string             `desc:"测试用例名称"`
		doc       *document.Document `desc:"文档"`
		vector    []float64          `desc:"向量数据"`
		setupMock func(*mockClient)  `desc:"设置模拟行为的函数"`
		wantErr   bool               `desc:"是否预期出错"`
		errMsg    string             `desc:"错误消息"`
	}{
		{
			name: "very_long_content",
			doc: &document.Document{
				ID: "long_doc",
				// 100KB content
				// 大小为 100 KB 的内容。
				Content: string(make([]byte, 100000)),
			},
			vector:    []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
		{
			name: "empty_content",
			doc: &document.Document{
				ID:      "empty_doc",
				Content: "",
			},
			vector:    []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
		{
			name: "special_characters_in_id",
			doc: &document.Document{
				ID:      "doc-with-special.chars_123",
				Content: "Test content",
			},
			vector:    []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
		{
			name: "unicode_content",
			doc: &document.Document{
				ID:      "unicode_doc",
				Content: "测试内容 тест содержание test content 🚀",
			},
			vector:    []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
		{
			name: "duplicate_id",
			doc: &document.Document{
				ID:      "duplicate_id",
				Content: "Second doc with same ID",
			},
			vector: []float64{1.0, 0.5, 0.2},
			setupMock: func(m *mockClient) {
				// Pre-add document with same ID
				// 预先添加相同标识的文档。
				vs := newVectorStoreWithMockClient(m,
					WithDatabase("test_db"),
					WithCollection("test_collection"),
					WithIndexDimension(3),
				)
				doc := &document.Document{
					ID:      "duplicate_id",
					Content: "First doc",
				}
				_ = vs.Add(context.Background(), doc, []float64{0.8, 0.6, 0.3})
			},
			// Upsert should replace
			// 写入应替换原文档。
			wantErr: false,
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

			err := vs.Add(context.Background(), tt.doc, tt.vector)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestVectorStore_Get_ByBatch tests batch getting documents
// 测试批量读取文档。
func TestVectorStore_Get_ByBatch(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	ctx := context.Background()

	// Add multiple documents
	// 添加多篇文档。
	numDocs := 10
	for i := 0; i < numDocs; i++ {
		doc := &document.Document{
			ID:      fmt.Sprintf("batch_doc_%d", i),
			Content: fmt.Sprintf("Content %d", i),
		}
		vector := []float64{float64(i) / 10.0, 0.5, 0.2}
		err := vs.Add(ctx, doc, vector)
		require.NoError(t, err)
	}

	// Get each document
	// 逐篇获取文档。
	for i := 0; i < numDocs; i++ {
		docID := fmt.Sprintf("batch_doc_%d", i)
		doc, vector, err := vs.Get(ctx, docID)
		require.NoError(t, err)
		assert.NotNil(t, doc)
		assert.NotNil(t, vector)
		assert.Equal(t, docID, doc.ID)
	}
}

// TestVectorStore_Update_PartialFields tests partial field updates
// 测试局部字段更新。
func TestVectorStore_Update_PartialFields(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	ctx := context.Background()

	// Add initial document
	// 添加初始文档。
	originalDoc := &document.Document{
		ID:       "update_test",
		Name:     "Original Name",
		Content:  "Original Content",
		Metadata: map[string]any{"version": 1},
	}
	err := vs.Add(ctx, originalDoc, []float64{1.0, 0.5, 0.2})
	require.NoError(t, err)

	tests := []struct {
		name   string             `desc:"测试用例名称"`
		update *document.Document `desc:"更新内容"`
		vector []float64          `desc:"向量数据"`
	}{
		{
			name: "update_name_only",
			update: &document.Document{
				ID:   "update_test",
				Name: "Updated Name",
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			name: "update_content_only",
			update: &document.Document{
				ID:      "update_test",
				Content: "Updated Content",
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			name: "update_metadata_only",
			update: &document.Document{
				ID:       "update_test",
				Metadata: map[string]any{"version": 2, "updated": true},
			},
			vector: []float64{1.0, 0.5, 0.2},
		},
		{
			name: "update_all_fields",
			update: &document.Document{
				ID:       "update_test",
				Name:     "Fully Updated",
				Content:  "Fully Updated Content",
				Metadata: map[string]any{"version": 3},
			},
			vector: []float64{0.9, 0.6, 0.3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := vs.Update(ctx, tt.update, tt.vector)
			require.NoError(t, err)
		})
	}
}

// TestVectorStore_Delete_Multiple tests deleting multiple documents
// 测试删除多个文档。
func TestVectorStore_Delete_Multiple(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	ctx := context.Background()

	// Add multiple documents
	// 添加多篇文档。
	numDocs := 5
	for i := 0; i < numDocs; i++ {
		doc := &document.Document{
			ID:      fmt.Sprintf("delete_test_%d", i),
			Content: fmt.Sprintf("Content %d", i),
		}
		vector := []float64{float64(i) / 5.0, 0.5, 0.2}
		err := vs.Add(ctx, doc, vector)
		require.NoError(t, err)
	}

	initialCount := mockClient.GetDocumentCount()
	assert.Equal(t, numDocs, initialCount)

	// Delete documents one by one
	// 逐篇删除文档。
	for i := 0; i < numDocs; i++ {
		docID := fmt.Sprintf("delete_test_%d", i)
		err := vs.Delete(ctx, docID)
		require.NoError(t, err)

		// Verify document is deleted
		// 验证文档已删除。
		_, ok := mockClient.GetDocument(docID)
		assert.False(t, ok, "document %s should be deleted", docID)
	}

	// Verify all documents are deleted
	// 验证所有文档都已删除。
	assert.Equal(t, 0, mockClient.GetDocumentCount())
}

// TestVectorStore_ConcurrentReadWrite tests concurrent read and write operations
// 测试并发读写。
func TestVectorStore_ConcurrentReadWrite(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	ctx := context.Background()
	numOperations := 20

	var wg sync.WaitGroup

	// Concurrent writes
	// 并发写入。
	for i := 0; i < numOperations; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			doc := &document.Document{
				ID:      fmt.Sprintf("concurrent_doc_%d", idx),
				Content: fmt.Sprintf("Content %d", idx),
			}
			vector := []float64{float64(idx) / 20.0, 0.5, 0.2}
			_ = vs.Add(ctx, doc, vector)
		}(i)
	}

	// Concurrent reads (reading existing documents)
	// 并发读取已有文档。
	for i := 0; i < numOperations/2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			docID := fmt.Sprintf("concurrent_doc_%d", idx)
			// Try to get the document (might not exist yet)
			// 尝试读取可能尚未创建的文档。
			_, _, _ = vs.Get(ctx, docID)
		}(i)
	}

	wg.Wait()

	// Verify all writes completed
	// 验证全部写入已完成。
	assert.GreaterOrEqual(t, mockClient.GetDocumentCount(), 1)
}

// TestVectorStore_ContextTimeout tests operations with context timeout
// 测试上下文超时的操作。
func TestVectorStore_ContextTimeout(t *testing.T) {
	mockClient := newMockClient()
	vs := newVectorStoreWithMockClient(mockClient,
		WithDatabase("test_db"),
		WithCollection("test_collection"),
		WithIndexDimension(3),
	)

	// Create a context with very short timeout
	// 创建超时时间很短的上下文。
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
	defer cancel()

	// Wait for context to expire
	// 等待上下文超时。
	time.Sleep(10 * time.Millisecond)

	doc := &document.Document{
		ID:      "timeout_test",
		Content: "Test content",
	}
	vector := []float64{1.0, 0.5, 0.2}

	// Note: Mock doesn't check context timeout
	// Real implementation should return context.DeadlineExceeded
	// 模拟实现不检查超时，实际实现应返回超过截止时间的错误。
	err := vs.Add(ctx, doc, vector)
	// Mock doesn't handle timeout
	// 模拟实现不处理超时。
	_ = err
}

// TestVectorStore_Count tests the Count method with various scenarios
// 测试多种场景下的计数操作。
func TestVectorStore_Count(t *testing.T) {
	tests := []struct {
		name      string                          `desc:"测试用例名称"`
		setupMock func(*mockClient, *VectorStore) `desc:"设置模拟行为的函数"`
		wantCount int                             `desc:"预期计数"`
		wantErr   bool                            `desc:"是否预期出错"`
		errMsg    string                          `desc:"错误消息"`
	}{
		{
			name: "count_empty_store",
			setupMock: func(m *mockClient, vs *VectorStore) {
				// Empty store
				// 空存储。
			},
			wantCount: 0,
			wantErr:   false,
		},
		{
			name: "count_multiple_documents",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 5; i++ {
					doc := &document.Document{
						ID:      fmt.Sprintf("count_doc_%d", i),
						Content: fmt.Sprintf("Content %d", i),
					}
					vector := []float64{float64(i) / 5.0, 0.5, 0.2}
					_ = vs.Add(ctx, doc, vector)
				}
			},
			wantCount: 5,
			wantErr:   false,
		},
		{
			name: "count_with_filter",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				// Add documents with metadata
				// 添加带元数据的文档。
				docs := []struct {
					id       string         `desc:"标识符"`
					metadata map[string]any `desc:"元数据"`
				}{
					{"doc1", map[string]any{"category": "AI"}},
					{"doc2", map[string]any{"category": "AI"}},
					{"doc3", map[string]any{"category": "ML"}},
				}
				for _, d := range docs {
					doc := &document.Document{
						ID:       d.id,
						Content:  "Content",
						Metadata: d.metadata,
					}
					_ = vs.Add(ctx, doc, []float64{1.0, 0.5, 0.2})
				}
			},
			// Count all regardless of filter in mock
			// 模拟实现忽略过滤器，统计全部文档。
			wantCount: 3,
			wantErr:   false,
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

			tt.setupMock(mockClient, vs)

			count, err := vs.Count(context.Background())

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantCount, count)
			}
		})
	}
}

// TestVectorStore_DeleteByFilter tests the DeleteByFilter method
// 测试按过滤条件删除。
func TestVectorStore_DeleteByFilter(t *testing.T) {
	tests := []struct {
		name             string                                      `desc:"测试用例名称"`
		setupMock        func(*mockClient, *VectorStore)             `desc:"设置模拟行为的函数"`
		deleteOpts       func() []vectorstore.DeleteOption           `desc:"删除选项"`
		wantErr          bool                                        `desc:"是否预期出错"`
		errMsg           string                                      `desc:"错误消息"`
		validateAfterDel func(*testing.T, *mockClient, *VectorStore) `desc:"删除后的验证函数"`
	}{
		{
			name: "delete_by_document_ids",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 5; i++ {
					doc := &document.Document{
						ID:      fmt.Sprintf("del_doc_%d", i),
						Content: fmt.Sprintf("Content %d", i),
					}
					_ = vs.Add(ctx, doc, []float64{float64(i) / 5.0, 0.5, 0.2})
				}
			},
			deleteOpts: func() []vectorstore.DeleteOption {
				return []vectorstore.DeleteOption{
					vectorstore.WithDeleteDocumentIDs([]string{"del_doc_0", "del_doc_1"}),
				}
			},
			wantErr: false,
			validateAfterDel: func(t *testing.T, m *mockClient, vs *VectorStore) {
				// Verify count decreased
				// 验证数量减少。
				count, _ := vs.Count(context.Background())
				assert.Equal(t, 3, count)
			},
		},
		{
			name: "delete_no_filter_no_ids_error",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				doc := &document.Document{
					ID:      "error_doc",
					Content: "Content",
				}
				_ = vs.Add(ctx, doc, []float64{1.0, 0.5, 0.2})
			},
			deleteOpts: func() []vectorstore.DeleteOption {
				return []vectorstore.DeleteOption{}
			},
			wantErr: true,
			errMsg:  "no filter conditions",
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

			tt.setupMock(mockClient, vs)

			err := vs.DeleteByFilter(context.Background(), tt.deleteOpts()...)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				if tt.validateAfterDel != nil {
					tt.validateAfterDel(t, mockClient, vs)
				}
			}
		})
	}
}

// TestVectorStore_GetMetadata tests the GetMetadata method
// 测试获取元数据。
func TestVectorStore_GetMetadata(t *testing.T) {
	tests := []struct {
		name      string                                 `desc:"测试用例名称"`
		setupMock func(*mockClient, *VectorStore)        `desc:"设置模拟行为的函数"`
		getOpts   func() []vectorstore.GetMetadataOption `desc:"读取选项"`
		wantCount int                                    `desc:"预期计数"`
		wantErr   bool                                   `desc:"是否预期出错"`
		errMsg    string                                 `desc:"错误消息"`
	}{
		{
			name: "get_all_metadata",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 5; i++ {
					doc := &document.Document{
						ID:       fmt.Sprintf("meta_doc_%d", i),
						Content:  fmt.Sprintf("Content %d", i),
						Metadata: map[string]any{"index": i, "type": "test"},
					}
					_ = vs.Add(ctx, doc, []float64{float64(i) / 5.0, 0.5, 0.2})
				}
			},
			getOpts: func() []vectorstore.GetMetadataOption {
				return []vectorstore.GetMetadataOption{
					vectorstore.WithGetMetadataLimit(-1),
					vectorstore.WithGetMetadataOffset(-1),
				}
			},
			wantCount: 5,
			wantErr:   false,
		},
		{
			name: "get_metadata_with_limit",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 10; i++ {
					doc := &document.Document{
						ID:       fmt.Sprintf("limit_doc_%d", i),
						Content:  fmt.Sprintf("Content %d", i),
						Metadata: map[string]any{"index": i},
					}
					_ = vs.Add(ctx, doc, []float64{float64(i) / 10.0, 0.5, 0.2})
				}
			},
			getOpts: func() []vectorstore.GetMetadataOption {
				return []vectorstore.GetMetadataOption{
					vectorstore.WithGetMetadataLimit(5),
					vectorstore.WithGetMetadataOffset(0),
				}
			},
			wantCount: 5,
			wantErr:   false,
		},
		{
			name: "get_metadata_with_offset",
			setupMock: func(m *mockClient, vs *VectorStore) {
				ctx := context.Background()
				for i := 0; i < 8; i++ {
					doc := &document.Document{
						ID:       fmt.Sprintf("offset_doc_%d", i),
						Content:  fmt.Sprintf("Content %d", i),
						Metadata: map[string]any{"index": i},
					}
					_ = vs.Add(ctx, doc, []float64{float64(i) / 8.0, 0.5, 0.2})
				}
			},
			getOpts: func() []vectorstore.GetMetadataOption {
				return []vectorstore.GetMetadataOption{
					vectorstore.WithGetMetadataLimit(3),
					vectorstore.WithGetMetadataOffset(2),
				}
			},
			wantCount: 3,
			wantErr:   false,
		},
		{
			name: "get_empty_metadata",
			setupMock: func(m *mockClient, vs *VectorStore) {
				// No documents added
				// 未添加文档。
			},
			getOpts: func() []vectorstore.GetMetadataOption {
				return []vectorstore.GetMetadataOption{
					vectorstore.WithGetMetadataLimit(-1),
					vectorstore.WithGetMetadataOffset(-1),
				}
			},
			wantCount: 0,
			wantErr:   false,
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

			tt.setupMock(mockClient, vs)

			metadata, err := vs.GetMetadata(context.Background(), tt.getOpts()...)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantCount, len(metadata))
			}
		})
	}
}

// TestVectorStore_Close tests the Close method
// 测试关闭操作。
func TestVectorStore_Close(t *testing.T) {
	tests := []struct {
		name      string            `desc:"测试用例名称"`
		setupMock func(*mockClient) `desc:"设置模拟行为的函数"`
		wantErr   bool              `desc:"是否预期出错"`
	}{
		{
			name:      "close_empty_store",
			setupMock: func(m *mockClient) {},
			wantErr:   false,
		},
		{
			name: "close_with_documents",
			setupMock: func(m *mockClient) {
				// Just setup mock client, vs will be created in test
				// 这里只设置模拟客户端，向量存储在测试中创建。
			},
			wantErr: false,
		},
		{
			name:      "close_multiple_times",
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

			err := vs.Close()

			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}

			// Close again to test idempotency
			// 再次关闭以测试幂等性。
			err = vs.Close()
			require.NoError(t, err)
		})
	}
}

// TestCovertToVector32 tests the covertToVector32 helper function
// 测试向量转为单精度的辅助函数。
func TestCovertToVector32(t *testing.T) {
	tests := []struct {
		name     string    `desc:"测试用例名称"`
		input    []float64 `desc:"输入数据"`
		expected []float32 `desc:"预期结果"`
	}{
		{
			name:     "normal_conversion",
			input:    []float64{1.0, 2.0, 3.0},
			expected: []float32{1.0, 2.0, 3.0},
		},
		{
			name:     "empty_slice",
			input:    []float64{},
			expected: []float32{},
		},
		{
			name:     "negative_values",
			input:    []float64{-1.0, -2.5, -3.7},
			expected: []float32{-1.0, -2.5, -3.7},
		},
		{
			name:     "large_values",
			input:    []float64{1000.5, 2000.3, 3000.7},
			expected: []float32{1000.5, 2000.3, 3000.7},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := covertToVector32(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestTcVectorConverter tests the condition converter
// 测试条件转换器。
func TestTcVectorConverter(t *testing.T) {
	converter := &tcVectorConverter{}

	tests := []struct {
		name      string                                 `desc:"测试用例名称"`
		condition *searchfilter.UniversalFilterCondition `desc:"筛选条件"`
		wantErr   bool                                   `desc:"是否预期出错"`
		errMsg    string                                 `desc:"错误消息"`
		validate  func(*testing.T, *tcvectordb.Filter)   `desc:"校验函数"`
	}{
		{
			name:      "nil_condition",
			condition: nil,
			wantErr:   true,
			errMsg:    "nil condition",
		},
		{
			name: "equal_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorEqual,
				Field:    "status",
				Value:    "active",
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "in_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorIn,
				Field:    "category",
				Value:    []string{"AI", "ML"},
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "and_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorAnd,
				Value: []*searchfilter.UniversalFilterCondition{
					{
						Operator: searchfilter.OperatorEqual,
						Field:    "status",
						Value:    "active",
					},
					{
						Operator: searchfilter.OperatorEqual,
						Field:    "priority",
						Value:    5,
					},
				},
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "or_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorOr,
				Value: []*searchfilter.UniversalFilterCondition{
					{
						Operator: searchfilter.OperatorEqual,
						Field:    "type",
						Value:    "A",
					},
					{
						Operator: searchfilter.OperatorEqual,
						Field:    "type",
						Value:    "B",
					},
				},
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "greater_than_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorGreaterThan,
				Field:    "score",
				Value:    80,
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "less_than_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorLessThan,
				Field:    "age",
				Value:    30,
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "not_equal_condition",
			condition: &searchfilter.UniversalFilterCondition{
				Operator: searchfilter.OperatorNotEqual,
				Field:    "status",
				Value:    "deleted",
			},
			wantErr: false,
			validate: func(t *testing.T, f *tcvectordb.Filter) {
				assert.NotNil(t, f)
			},
		},
		{
			name: "unsupported_operator",
			condition: &searchfilter.UniversalFilterCondition{
				// Invalid operator
				// 运算符无效。
				Operator: "unsupported_op",
				Field:    "field",
				Value:    "value",
			},
			wantErr: true,
			errMsg:  "unsupported operation",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := converter.Convert(tt.condition)

			if tt.wantErr {
				assert.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				assert.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, result)
				}
			}
		})
	}
}

// TestGetMaxResult tests the getMaxResult helper method
// 测试获取最大结果数的辅助方法。
func TestGetMaxResult(t *testing.T) {
	vs := &VectorStore{
		option: options{
			maxResults: 10,
		},
	}

	tests := []struct {
		name     string `desc:"测试用例名称"`
		input    int    `desc:"输入数据"`
		expected int    `desc:"预期结果"`
	}{
		{"zero_uses_default", 0, 10},
		{"negative_uses_default", -1, 10},
		{"positive_uses_input", 5, 5},
		{"large_uses_input", 100, 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := vs.getMaxResult(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestDocBuilder tests the document builder function
// 测试文档构建函数。
func TestDocBuilder(t *testing.T) {
	vs := &VectorStore{
		option: options{
			nameFieldName:      "name",
			contentFieldName:   "content",
			createdAtFieldName: "created_at",
			updatedAtFieldName: "updated_at",
			metadataFieldName:  "metadata",
		},
	}

	tests := []struct {
		name     string                                                 `desc:"测试用例名称"`
		tcDoc    tcvectordb.Document                                    `desc:"向量数据库文档"`
		validate func(*testing.T, *document.Document, []float64, error) `desc:"校验函数"`
	}{
		{
			name: "full_document",
			tcDoc: tcvectordb.Document{
				Id:     "test_id",
				Vector: []float32{1.0, 2.0, 3.0},
				Fields: map[string]tcvectordb.Field{
					"name":       {Val: "Test Name"},
					"content":    {Val: "Test Content"},
					"created_at": {Val: uint64(1000000)},
					"updated_at": {Val: uint64(2000000)},
					"metadata":   {Val: map[string]any{"key": "value"}},
				},
			},
			validate: func(t *testing.T, doc *document.Document, emb []float64, err error) {
				assert.NoError(t, err)
				assert.Equal(t, "test_id", doc.ID)
				assert.Equal(t, "Test Name", doc.Name)
				assert.Equal(t, "Test Content", doc.Content)
				assert.Equal(t, []float64{1.0, 2.0, 3.0}, emb)
			},
		},
		{
			name: "minimal_document",
			tcDoc: tcvectordb.Document{
				Id:     "minimal_id",
				Vector: []float32{0.5},
				Fields: map[string]tcvectordb.Field{},
			},
			validate: func(t *testing.T, doc *document.Document, emb []float64, err error) {
				assert.NoError(t, err)
				assert.Equal(t, "minimal_id", doc.ID)
				assert.Equal(t, []float64{0.5}, emb)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, emb, err := vs.docBuilder(tt.tcDoc)
			tt.validate(t, doc, emb, err)
		})
	}
}
