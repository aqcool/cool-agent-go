package milvus

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/milvus-io/milvus/client/v2/column"
	client "github.com/milvus-io/milvus/client/v2/milvusclient"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/aqcool/cool-agent-go/knowledge/document"
)

type mockClient struct {
	HasCollectionFn    func(ctx context.Context, option client.HasCollectionOption, callOptions ...grpc.CallOption) (has bool, err error)      `desc:"检查集合是否存在的函数"`
	CreateCollectionFn func(ctx context.Context, option client.CreateCollectionOption, callOptions ...grpc.CallOption) error                   `desc:"创建集合的函数"`
	LoadCollectionFn   func(ctx context.Context, option client.LoadCollectionOption, callOptions ...grpc.CallOption) (client.LoadTask, error)  `desc:"加载集合的函数"`
	InsertFn           func(ctx context.Context, option client.InsertOption, callOptions ...grpc.CallOption) (client.InsertResult, error)      `desc:"插入函数"`
	UpsertFn           func(ctx context.Context, option client.UpsertOption, callOptions ...grpc.CallOption) (client.UpsertResult, error)      `desc:"插入或更新函数"`
	QueryFn            func(ctx context.Context, option client.QueryOption, callOptions ...grpc.CallOption) (client.ResultSet, error)          `desc:"查询函数"`
	DeleteFn           func(ctx context.Context, option client.DeleteOption, callOptions ...grpc.CallOption) (client.DeleteResult, error)      `desc:"删除函数"`
	SearchFn           func(ctx context.Context, option client.SearchOption, callOptions ...grpc.CallOption) ([]client.ResultSet, error)       `desc:"检索函数"`
	HybridSearchFn     func(ctx context.Context, option client.HybridSearchOption, callOptions ...grpc.CallOption) ([]client.ResultSet, error) `desc:"混合检索函数"`
	CloseFn            func(ctx context.Context) error                                                                                         `desc:"关闭函数"`

	// In-memory storage
	// 内存存储。
	documents map[string]*mockDocument `desc:"文档列表"`
	mu        sync.RWMutex             `desc:"保护共享状态的锁"`

	// Call tracking
	// 跟踪调用。
	insertCalls       int `desc:"插入调用记录"`
	upsertCalls       int `desc:"插入或更新调用记录"`
	queryCalls        int `desc:"查询调用记录"`
	deleteCalls       int `desc:"删除调用记录"`
	searchCalls       int `desc:"检索调用记录"`
	hybridSearchCalls int `desc:"混合检索调用记录"`
	closeCalls        int `desc:"关闭调用记录"`

	// Error simulation
	// 模拟错误。
	insertError       error `desc:"插入错误"`
	upsertError       error `desc:"插入或更新错误"`
	queryError        error `desc:"查询错误"`
	deleteError       error `desc:"删除错误"`
	searchError       error `desc:"检索错误"`
	hybridSearchError error `desc:"混合检索错误"`
}

type mockDocument struct {
	doc    *document.Document `desc:"文档"`
	vector []float64          `desc:"向量数据"`
}

// newMockClient creates a new mock client for testing
// 创建测试用模拟客户端。
func newMockClient() *mockClient {
	return &mockClient{
		documents: make(map[string]*mockDocument),
	}
}

// AddDocument adds a document to the mock storage
// 向模拟存储添加文档。
func (m *mockClient) AddDocument(id string, doc *document.Document, vector []float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.documents[id] = &mockDocument{
		doc:    doc,
		vector: vector,
	}
}

// GetDocumentCount returns the number of documents in storage
// 返回存储中的文档数。
func (m *mockClient) GetDocumentCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.documents)
}

// GetInsertCalls returns the number of insert calls
// 返回插入调用次数。
func (m *mockClient) GetInsertCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.insertCalls
}

// GetUpsertCalls returns the number of upsert calls
// 返回插入或更新调用次数。
func (m *mockClient) GetUpsertCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.upsertCalls
}

// GetQueryCalls returns the number of query calls
// 返回查询调用次数。
func (m *mockClient) GetQueryCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.queryCalls
}

// GetDeleteCalls returns the number of delete calls
// 返回删除调用次数。
func (m *mockClient) GetDeleteCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.deleteCalls
}

// GetSearchCalls returns the number of search calls
// 返回搜索调用次数。
func (m *mockClient) GetSearchCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.searchCalls
}

// GetCloseCalls returns the number of close calls
// 返回关闭调用次数。
func (m *mockClient) GetCloseCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.closeCalls
}

// SetInsertError sets the error to return for insert operations
// 设置插入操作返回的错误。
func (m *mockClient) SetInsertError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.insertError = err
}

// SetUpsertError sets the error to return for upsert operations
// 设置插入或更新操作返回的错误。
func (m *mockClient) SetUpsertError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.upsertError = err
}

// SetQueryError sets the error to return for query operations
// 设置查询操作返回的错误。
func (m *mockClient) SetQueryError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queryError = err
}

// SetHybridSearchError sets the error to return for hybrid search operations
// 设置混合搜索返回的错误。
func (m *mockClient) SetHybridSearchError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hybridSearchError = err
}

// SetDeleteError sets the error to return for delete operations
// 设置删除操作返回的错误。
func (m *mockClient) SetDeleteError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteError = err
}

// SetSearchError sets the error to return for search operations
// 设置搜索操作返回的错误。
func (m *mockClient) SetSearchError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.searchError = err
}

func (m *mockClient) HasCollection(ctx context.Context, option client.HasCollectionOption, callOptions ...grpc.CallOption) (has bool, err error) {
	if m.HasCollectionFn != nil {
		return m.HasCollectionFn(ctx, option, callOptions...)
	}
	return true, nil
}

func (m *mockClient) CreateCollection(ctx context.Context, option client.CreateCollectionOption, callOptions ...grpc.CallOption) error {
	if m.CreateCollectionFn != nil {
		return m.CreateCollectionFn(ctx, option, callOptions...)
	}
	return nil
}

func (m *mockClient) LoadCollection(ctx context.Context, option client.LoadCollectionOption, callOptions ...grpc.CallOption) (client.LoadTask, error) {
	if m.LoadCollectionFn != nil {
		return m.LoadCollectionFn(ctx, option, callOptions...)
	}
	return client.LoadTask{}, nil
}

func (m *mockClient) Insert(ctx context.Context, option client.InsertOption, callOptions ...grpc.CallOption) (client.InsertResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.insertCalls++

	if m.insertError != nil {
		return client.InsertResult{}, m.insertError
	}

	if m.InsertFn != nil {
		return m.InsertFn(ctx, option, callOptions...)
	}

	return client.InsertResult{}, nil
}

func (m *mockClient) Upsert(ctx context.Context, option client.UpsertOption, callOptions ...grpc.CallOption) (client.UpsertResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.upsertCalls++

	if m.upsertError != nil {
		return client.UpsertResult{}, m.upsertError
	}

	if m.UpsertFn != nil {
		return m.UpsertFn(ctx, option, callOptions...)
	}

	return client.UpsertResult{UpsertCount: 1}, nil
}

func (m *mockClient) Query(ctx context.Context, option client.QueryOption, callOptions ...grpc.CallOption) (client.ResultSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.queryCalls++

	if m.queryError != nil {
		return client.ResultSet{}, m.queryError
	}

	if m.QueryFn != nil {
		return m.QueryFn(ctx, option, callOptions...)
	}

	// Return documents from storage
	// 返回存储中的文档。
	var docs []*mockDocument
	for _, doc := range m.documents {
		docs = append(docs, doc)
	}

	if len(docs) == 0 {
		return client.ResultSet{}, nil
	}

	return m.buildResultSet(docs), nil
}

func (m *mockClient) Delete(ctx context.Context, option client.DeleteOption, callOptions ...grpc.CallOption) (client.DeleteResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.deleteCalls++

	if m.deleteError != nil {
		return client.DeleteResult{}, m.deleteError
	}

	if m.DeleteFn != nil {
		return m.DeleteFn(ctx, option, callOptions...)
	}

	return client.DeleteResult{}, nil
}

func (m *mockClient) Search(ctx context.Context, option client.SearchOption, callOptions ...grpc.CallOption) ([]client.ResultSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.searchCalls++

	if m.searchError != nil {
		return nil, m.searchError
	}

	if m.SearchFn != nil {
		return m.SearchFn(ctx, option, callOptions...)
	}

	// Perform similarity search
	// 执行相似度搜索。
	var docs []*mockDocument
	for _, doc := range m.documents {
		docs = append(docs, doc)
	}

	// Sort by similarity (mock implementation)
	// 模拟按相似度排序。
	sort.Slice(docs, func(i, j int) bool {
		// Keep original order for simplicity
		// 为简化实现保留原顺序。
		return true
	})

	if len(docs) == 0 {
		return []client.ResultSet{{}}, nil
	}

	return []client.ResultSet{m.buildResultSet(docs)}, nil
}

func (m *mockClient) HybridSearch(ctx context.Context, option client.HybridSearchOption, callOptions ...grpc.CallOption) ([]client.ResultSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.hybridSearchCalls++

	if m.hybridSearchError != nil {
		return nil, m.hybridSearchError
	}

	if m.HybridSearchFn != nil {
		return m.HybridSearchFn(ctx, option, callOptions...)
	}

	// Return all documents for hybrid search
	// 混合搜索返回全部文档。
	var docs []*mockDocument
	for _, doc := range m.documents {
		docs = append(docs, doc)
	}

	if len(docs) == 0 {
		return []client.ResultSet{{}}, nil
	}

	return []client.ResultSet{m.buildResultSet(docs)}, nil
}

func (m *mockClient) Close(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.closeCalls++

	if m.CloseFn != nil {
		return m.CloseFn(ctx)
	}
	return nil
}

// buildResultSet builds a ResultSet from mock documents
// 根据模拟文档构造结果集。
func (m *mockClient) buildResultSet(docs []*mockDocument) client.ResultSet {
	if len(docs) == 0 {
		return client.ResultSet{}
	}

	ids := make([]string, len(docs))
	names := make([]string, len(docs))
	contents := make([]string, len(docs))
	metadataBytes := make([][]byte, len(docs))
	vectors := make([][]float64, len(docs))
	createdAts := make([]int64, len(docs))
	updatedAts := make([]int64, len(docs))
	scores := make([]float32, len(docs))

	for i, doc := range docs {
		ids[i] = doc.doc.ID
		names[i] = doc.doc.Name
		contents[i] = doc.doc.Content
		if doc.doc.Metadata != nil {
			metadataBytes[i], _ = json.Marshal(doc.doc.Metadata)
		}
		createdAts[i] = doc.doc.CreatedAt.Unix()
		updatedAts[i] = doc.doc.UpdatedAt.Unix()
		// Mock score
		// 模拟分数。
		scores[i] = 0.95
		vectors[i] = doc.vector
	}

	return client.ResultSet{
		ResultCount: len(docs),
		Scores:      scores,
		Fields: []column.Column{
			column.NewColumnVarChar("id", ids),
			column.NewColumnVarChar("name", names),
			column.NewColumnVarChar("content", contents),
			column.NewColumnDoubleArray("vector", vectors),
			column.NewColumnJSONBytes("metadata", metadataBytes),
			column.NewColumnInt64("created_at", createdAts),
			column.NewColumnInt64("updated_at", updatedAts),
		},
	}
}

func TestNew(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cli, err := New(ctx, WithAddress("invalid"),
		WithUsername("invalid"),
		WithPassword("invalid"),
		WithDBName("invalid"),
		WithAPIKey("invalid"))
	require.Error(t, err)
	require.Nil(t, cli)

	cli, err = New(ctx, WithAddress(""))
	require.Error(t, err)
	require.Nil(t, cli)
}

func Test_initCollection(t *testing.T) {
	mc := &mockClient{
		documents: map[string]*mockDocument{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	defer func() {
		if err := recover(); err != nil {
			t.Logf("wait await err: %v", err)
		}
	}()
	vs := newVectorStoreWithMockClient(mc)
	err := vs.initCollection(ctx)
	require.Error(t, err)
}

func Test_initCollection_create(t *testing.T) {
	mc := &mockClient{
		documents: map[string]*mockDocument{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	defer func() {
		if err := recover(); err != nil {
			t.Logf("wait await err: %v", err)
		}
	}()
	vs := newVectorStoreWithMockClient(mc)

	mc.HasCollectionFn = func(ctx context.Context, option client.HasCollectionOption, callOptions ...grpc.CallOption) (bool, error) {
		return false, nil
	}
	mc.CreateCollectionFn = func(ctx context.Context, option client.CreateCollectionOption, callOptions ...grpc.CallOption) error {
		return nil
	}
	err := vs.initCollection(ctx)
	require.Error(t, err)
}

func Test_initCollection_createFailed(t *testing.T) {
	mc := &mockClient{
		documents: map[string]*mockDocument{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	defer func() {
		if err := recover(); err != nil {
			t.Logf("wait await err: %v", err)
		}
	}()
	vs := newVectorStoreWithMockClient(mc)

	mc.HasCollectionFn = func(ctx context.Context, option client.HasCollectionOption, callOptions ...grpc.CallOption) (bool, error) {
		return false, fmt.Errorf("failed to check collection existence")
	}
	mc.CreateCollectionFn = func(ctx context.Context, option client.CreateCollectionOption, callOptions ...grpc.CallOption) error {
		return fmt.Errorf("create collection failed")
	}
	err := vs.initCollection(ctx)
	require.Error(t, err)

	mc.HasCollectionFn = func(ctx context.Context, option client.HasCollectionOption, callOptions ...grpc.CallOption) (bool, error) {
		return false, nil
	}
	err = vs.initCollection(ctx)
	require.Error(t, err)
}

func customDocBuilder(columns []column.Column) (*document.Document, []float64, error) {
	doc := &document.Document{}
	embedding := make([]float64, 0)
	for _, col := range columns {
		if col == nil {
			continue
		}
		switch col.Name() {
		case "id":
			id, err := col.GetAsString(0)
			if err != nil {
				return nil, nil, err
			}
			doc.ID = id
		case "name":
			name, err := col.GetAsString(0)
			if err != nil {
				return nil, nil, err
			}
			doc.Name = name
		case "content":
			content, err := col.GetAsString(0)
			if err != nil {
				return nil, nil, err
			}
			doc.Content = content
		case "vector":
			vectorColumn, ok := col.(*column.ColumnDoubleArray)
			if !ok {
				return nil, nil, fmt.Errorf("vector column is not a double array")
			}
			for i := 0; i < vectorColumn.Len(); i++ {
				val, err := vectorColumn.Value(i)
				if err != nil {
					return nil, nil, fmt.Errorf("get vector failed: %w", err)
				}
				embedding = append(embedding, val...)
			}
		case "metadata":
			val, err := col.Get(0)
			if err != nil {
				return nil, nil, fmt.Errorf("get metadata failed: %w", err)
			}
			if metadataBytes, ok := val.([]byte); ok {
				var metadata map[string]any
				if err := json.Unmarshal(metadataBytes, &metadata); err == nil {
					doc.Metadata = metadata
				}
			}
		case "created_at":
			createdAt, err := col.GetAsInt64(0)
			if err != nil {
				return nil, nil, fmt.Errorf("get created at failed: %w", err)
			}
			doc.CreatedAt = time.Unix(createdAt, 0)
		case "updated_at":
			updatedAt, err := col.GetAsInt64(0)
			if err != nil {
				return nil, nil, fmt.Errorf("get updated at failed: %w", err)
			}
			doc.UpdatedAt = time.Unix(updatedAt, 0)
		}
	}
	return doc, embedding, nil
}
