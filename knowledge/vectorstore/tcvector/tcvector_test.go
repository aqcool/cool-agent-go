package tcvector

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	storage "github.com/aqcool/cool-agent-go/storage/tcvector"
	tcvdbtext "github.com/tencent/vectordatabase-sdk-go/tcvdbtext"
	"github.com/tencent/vectordatabase-sdk-go/tcvdbtext/encoder"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
)

// mockClient is a mock implementation of storage.ClientInterface for testing.
// It provides an in-memory storage and allows simulating various scenarios.
// 模拟存储客户端接口，提供内存存储并支持模拟多种场景。
type mockClient struct {
	// Embed interfaces to satisfy the interface requirements
	// 嵌入接口以满足接口要求。
	tcvectordb.DatabaseInterface `desc:"数据库接口"`
	tcvectordb.FlatInterface     `desc:"平面集合接口"`

	// In-memory storage
	// 内存存储。
	documents map[string]tcvectordb.Document `desc:"文档列表"`
	mu        sync.RWMutex                   `desc:"保护共享状态的锁"`

	// Call tracking for verification
	// 跟踪调用以供验证。
	upsertCalls  int `desc:"插入或更新调用记录"`
	queryCalls   int `desc:"查询调用记录"`
	searchCalls  int `desc:"检索调用记录"`
	deleteCalls  int `desc:"删除调用记录"`
	updateCalls  int `desc:"更新调用记录"`
	hybridCalls  int `desc:"混合检索调用记录"`
	batchCalls   int `desc:"批处理调用记录"`
	rebuildCalls int `desc:"重建调用记录"`

	// Error simulation
	// 模拟错误。
	upsertError  error `desc:"插入或更新错误"`
	queryError   error `desc:"查询错误"`
	searchError  error `desc:"检索错误"`
	deleteError  error `desc:"删除错误"`
	updateError  error `desc:"更新错误"`
	hybridError  error `desc:"混合检索错误"`
	batchError   error `desc:"批处理错误"`
	rebuildError error `desc:"重建错误"`

	// Database and collection tracking
	// 跟踪数据库和集合。
	databases map[string]bool `desc:"数据库列表"`
	// db -> collection -> exists
	// 按数据库和集合记录是否存在。
	collections map[string]map[string]bool `desc:"集合列表"`

	// Additional error simulation for specific scenarios
	// 为特定场景额外模拟错误。
	existsCollectionError   error `desc:"检查集合存在性时的错误"`
	createCollectionError   error `desc:"创建集合错误"`
	describeCollectionError error `desc:"获取集合描述的错误"`

	// Track the collection interface for parameter validation
	// 记录集合接口以校验参数。
	lastCollectionInterface *mockCollectionInterface `desc:"最近使用的集合接口"`
}

// newMockClient creates a new mock client for testing.
// 创建测试用模拟客户端。
func newMockClient() *mockClient {
	return &mockClient{
		documents:   make(map[string]tcvectordb.Document),
		databases:   make(map[string]bool),
		collections: make(map[string]map[string]bool),
	}
}

// Reset clears all state and counters.
// 清除全部状态和计数器。
func (m *mockClient) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.documents = make(map[string]tcvectordb.Document)
	m.databases = make(map[string]bool)
	m.collections = make(map[string]map[string]bool)

	m.upsertCalls = 0
	m.queryCalls = 0
	m.searchCalls = 0
	m.deleteCalls = 0
	m.updateCalls = 0
	m.hybridCalls = 0
	m.batchCalls = 0
	m.rebuildCalls = 0

	m.upsertError = nil
	m.queryError = nil
	m.searchError = nil
	m.deleteError = nil
	m.updateError = nil
	m.hybridError = nil
	m.batchError = nil
	m.rebuildError = nil
}

// Error setters for simulating failures
// 用于模拟失败的错误设置方法。

func (m *mockClient) SetUpsertError(err error)  { m.upsertError = err }
func (m *mockClient) SetQueryError(err error)   { m.queryError = err }
func (m *mockClient) SetSearchError(err error)  { m.searchError = err }
func (m *mockClient) SetDeleteError(err error)  { m.deleteError = err }
func (m *mockClient) SetUpdateError(err error)  { m.updateError = err }
func (m *mockClient) SetHybridError(err error)  { m.hybridError = err }
func (m *mockClient) SetBatchError(err error)   { m.batchError = err }
func (m *mockClient) SetRebuildError(err error) { m.rebuildError = err }

// Getters for verification
// 用于验证的读取方法。

func (m *mockClient) GetDocument(id string) (tcvectordb.Document, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	doc, ok := m.documents[id]
	return doc, ok
}

func (m *mockClient) GetDocumentCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.documents)
}

func (m *mockClient) GetUpsertCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.upsertCalls
}

func (m *mockClient) GetQueryCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.queryCalls
}

func (m *mockClient) GetSearchCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.searchCalls
}

func (m *mockClient) GetDeleteCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.deleteCalls
}

func (m *mockClient) GetUpdateCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.updateCalls
}

func (m *mockClient) GetHybridCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.hybridCalls
}

func (m *mockClient) GetBatchCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.batchCalls
}

func (m *mockClient) GetRebuildCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.rebuildCalls
}

// Implementation of storage.ClientInterface methods
// 实现存储客户端接口方法。

func (m *mockClient) Upsert(ctx context.Context, db, collection string, docs any, params ...*tcvectordb.UpsertDocumentParams) (*tcvectordb.UpsertDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.upsertCalls++

	if m.upsertError != nil {
		return nil, m.upsertError
	}

	// Convert docs to []tcvectordb.Document
	// 将文档转为腾讯云向量数据库文档切片。
	docSlice, ok := docs.([]tcvectordb.Document)
	if !ok {
		return nil, errors.New("invalid document type")
	}

	for _, doc := range docSlice {
		m.documents[doc.Id] = doc
	}

	return &tcvectordb.UpsertDocumentResult{AffectedCount: len(docSlice)}, nil
}

func (m *mockClient) Query(ctx context.Context, db, collection string, ids []string, params ...*tcvectordb.QueryDocumentParams) (*tcvectordb.QueryDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.queryCalls++

	if m.queryError != nil {
		return nil, m.queryError
	}

	var docs []tcvectordb.Document
	if len(ids) > 0 {
		// Query by specific IDs
		// 按指定标识查询。
		for _, id := range ids {
			if doc, ok := m.documents[id]; ok {
				docs = append(docs, doc)
			}
		}
	} else {
		// Query all documents (for GetMetadata)
		// 查询所有文档以获取元数据。
		for _, doc := range m.documents {
			docs = append(docs, doc)
		}
	}

	// Apply offset and limit
	// 应用偏移量和数量限制。
	offset := 0
	limit := len(docs)
	if len(params) > 0 && params[0] != nil {
		if params[0].Offset > 0 {
			offset = int(params[0].Offset)
		}
		if params[0].Limit > 0 {
			limit = int(params[0].Limit)
		}
	}

	// Apply pagination
	// 应用分页。
	if offset >= len(docs) {
		return &tcvectordb.QueryDocumentResult{
			Documents:     []tcvectordb.Document{},
			AffectedCount: 0,
		}, nil
	}

	end := offset + limit
	if end > len(docs) {
		end = len(docs)
	}

	docs = docs[offset:end]

	return &tcvectordb.QueryDocumentResult{
		Documents:     docs,
		AffectedCount: len(docs),
	}, nil
}

func (m *mockClient) Search(ctx context.Context, db, collection string, vectors [][]float32, params ...*tcvectordb.SearchDocumentParams) (*tcvectordb.SearchDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.searchCalls++

	if m.searchError != nil {
		return nil, m.searchError
	}

	return m.searchByVectors(vectors, params...), nil
}

// SearchByText simulates text-based search with remote embedding
// For testing purposes, we generate a simple vector from the text hash
// 模拟远程向量化的文本搜索，测试中根据文本哈希生成简单向量。
func (m *mockClient) SearchByText(ctx context.Context, db, collection string, textMap map[string][]string, params ...*tcvectordb.SearchDocumentParams) (*tcvectordb.SearchDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.searchCalls++

	if m.searchError != nil {
		return nil, m.searchError
	}

	// For testing, generate a simple vector from text
	// In real implementation, this would be done by the server
	// 测试时由文本生成简单向量，实际由服务端完成。
	var queryVectors [][]float32
	for _, texts := range textMap {
		for _, text := range texts {
			// Simple hash-based vector generation for testing
			// 测试用的简易哈希向量生成方式。
			// Assuming dimension 3 for tests
			// 测试假定向量为三维。
			vector := make([]float32, 3)
			for i, c := range text {
				vector[i%3] += float32(c) / 1000.0
			}
			queryVectors = append(queryVectors, vector)
		}
	}

	return m.searchByVectors(queryVectors, params...), nil
}

// searchByVectors is a helper method to perform vector search with similarity calculation
// 执行向量搜索并计算相似度的辅助方法。
func (m *mockClient) searchByVectors(vectors [][]float32, params ...*tcvectordb.SearchDocumentParams) *tcvectordb.SearchDocumentResult {
	var results [][]tcvectordb.Document
	for _, queryVector := range vectors {
		var batch []tcvectordb.Document

		// Calculate similarity scores
		// 计算相似度分数。
		type docWithScore struct {
			doc   tcvectordb.Document `desc:"文档"`
			score float32             `desc:"检索得分"`
		}
		var scored []docWithScore

		for _, doc := range m.documents {
			score := cosineSimilarity(queryVector, doc.Vector)
			docCopy := doc
			docCopy.Score = score
			scored = append(scored, docWithScore{doc: docCopy, score: score})
		}

		// Sort by score descending
		// 按分数降序排列。
		sort.Slice(scored, func(i, j int) bool {
			return scored[i].score > scored[j].score
		})

		// Apply limit if specified
		// 按需应用数量限制。
		limit := len(scored)
		if len(params) > 0 && params[0] != nil && params[0].Limit > 0 {
			limit = int(params[0].Limit)
			if limit > len(scored) {
				limit = len(scored)
			}
		}

		// Apply score threshold if specified
		// 按需应用分数阈值。
		minScore := float32(0.0)
		if len(params) > 0 && params[0] != nil && params[0].Radius != nil {
			minScore = *params[0].Radius
		}

		for i := 0; i < limit; i++ {
			if scored[i].score >= minScore {
				batch = append(batch, scored[i].doc)
			}
		}

		results = append(results, batch)
	}

	return &tcvectordb.SearchDocumentResult{Documents: results}
}

// cosineSimilarity calculates cosine similarity between two vectors
// 计算两个向量之间的余弦相似度。
func cosineSimilarity(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}

	var dotProduct, normA, normB float64
	for i := range a {
		dotProduct += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}

	if normA == 0 || normB == 0 {
		return 0
	}

	return float32(dotProduct / (math.Sqrt(normA) * math.Sqrt(normB)))
}

func (m *mockClient) Delete(ctx context.Context, db, collection string, params tcvectordb.DeleteDocumentParams) (*tcvectordb.DeleteDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.deleteCalls++

	if m.deleteError != nil {
		return nil, m.deleteError
	}

	count := 0
	for _, id := range params.DocumentIds {
		if _, ok := m.documents[id]; ok {
			delete(m.documents, id)
			count++
		}
	}

	return &tcvectordb.DeleteDocumentResult{AffectedCount: count}, nil
}

func (m *mockClient) Update(ctx context.Context, db, collection string, params tcvectordb.UpdateDocumentParams) (*tcvectordb.UpdateDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.updateCalls++

	if m.updateError != nil {
		return nil, m.updateError
	}

	// Update existing documents
	// For mock purposes, we just track that update was called
	// In real implementation, this would update the document fields
	// 模拟实现仅记录更新调用，实际实现会修改已有文档字段。
	affectedCount := 0
	for _, id := range params.QueryIds {
		if _, ok := m.documents[id]; ok {
			affectedCount++
		}
	}

	return &tcvectordb.UpdateDocumentResult{AffectedCount: affectedCount}, nil
}

func (m *mockClient) HybridSearch(ctx context.Context, db, collection string, params tcvectordb.HybridSearchDocumentParams) (*tcvectordb.SearchDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.hybridCalls++

	if m.hybridError != nil {
		return nil, m.hybridError
	}

	// Simple implementation: return all documents
	// 简化为返回全部文档。
	var batch []tcvectordb.Document
	for _, doc := range m.documents {
		batch = append(batch, doc)
	}

	return &tcvectordb.SearchDocumentResult{Documents: [][]tcvectordb.Document{batch}}, nil
}

func (m *mockClient) FullTextSearch(ctx context.Context, db, collection string, params tcvectordb.FullTextSearchParams) (*tcvectordb.SearchDocumentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Return all documents for keyword search in mock
	// 模拟关键词搜索返回所有文档。
	var batch []tcvectordb.Document
	for _, doc := range m.documents {
		batch = append(batch, doc)
	}

	return &tcvectordb.SearchDocumentResult{Documents: [][]tcvectordb.Document{batch}}, nil
}

func (m *mockClient) Count(ctx context.Context, db, collection string, params ...tcvectordb.CountDocumentParams) (*tcvectordb.CountDocumentResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	count := len(m.documents)
	return &tcvectordb.CountDocumentResult{Count: uint64(count)}, nil
}

func (m *mockClient) SearchByContents(ctx context.Context, db, collection string, contents []string, params ...*tcvectordb.SearchDocumentParams) (*tcvectordb.SearchDocumentResult, error) {
	// Delegate to Search for simplicity
	// 为简化实现委托普通搜索。
	return m.Search(ctx, db, collection, nil, params...)
}

func (m *mockClient) RebuildIndex(ctx context.Context, db, collection string, params *tcvectordb.RebuildIndexParams) (*tcvectordb.RebuildIndexResult, error) {
	m.rebuildCalls++

	if m.rebuildError != nil {
		return nil, m.rebuildError
	}

	return &tcvectordb.RebuildIndexResult{}, nil
}

// Close closes the connection to the vector store.
// 关闭向量存储连接。
func (m *mockClient) Close() {
	// No-op for mock
	// 模拟实现不执行操作。
}

// Database operations (minimal implementation for testing)
// 供测试使用的最简数据库操作。

func (m *mockClient) CreateDatabaseIfNotExists(ctx context.Context, dbName string) (*tcvectordb.CreateDatabaseResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.databases[dbName] = true
	return &tcvectordb.CreateDatabaseResult{}, nil
}

func (m *mockClient) DropDatabase(ctx context.Context, dbName string) (*tcvectordb.DropDatabaseResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.databases, dbName)
	return &tcvectordb.DropDatabaseResult{}, nil
}

func (m *mockClient) ListDatabases(ctx context.Context) ([]*tcvectordb.Database, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var dbs []*tcvectordb.Database
	for name := range m.databases {
		dbs = append(dbs, &tcvectordb.Database{DatabaseName: name})
	}
	return dbs, nil
}

func (m *mockClient) Database(dbName string) *tcvectordb.Database {
	// Return a mock database with our custom collection interface
	// 返回使用自定义集合接口的模拟数据库。
	mockColInterface := &mockCollectionInterface{client: m}
	m.lastCollectionInterface = mockColInterface
	return &tcvectordb.Database{
		DatabaseName:        dbName,
		CollectionInterface: mockColInterface,
	}
}

// mockCollectionInterface implements tcvectordb.CollectionInterface for error injection.
// 实现集合接口以注入错误。
type mockCollectionInterface struct {
	client *mockClient `desc:"服务客户端"`

	// Capture CreateCollectionParams for validation
	// 记录集合创建参数供验证。
	lastCreateParams *tcvectordb.CreateCollectionParams `desc:"最近的创建参数"`

	// Mock collection description for testing checkIndexes
	// 模拟集合描述以测试索引检查。
	describeCollectionResult *tcvectordb.DescribeCollectionResult `desc:"集合描述结果"`
}

func (m *mockCollectionInterface) ExistsCollection(ctx context.Context, collectionName string) (bool, error) {
	if m.client.existsCollectionError != nil {
		return false, m.client.existsCollectionError
	}

	m.client.mu.RLock()
	defer m.client.mu.RUnlock()

	// Check if collection exists in our tracking map
	// 在跟踪映射中检查集合是否存在。
	// Using empty string as default db
	// 用空字符串表示默认数据库。
	if collections, ok := m.client.collections[""]; ok {
		return collections[collectionName], nil
	}
	return false, nil
}

func (m *mockCollectionInterface) CreateCollectionIfNotExists(
	ctx context.Context,
	collectionName string,
	shardNum, replicaNum uint32,
	description string,
	index tcvectordb.Indexes,
	params ...*tcvectordb.CreateCollectionParams,
) (*tcvectordb.Collection, error) {
	if m.client.createCollectionError != nil {
		return nil, m.client.createCollectionError
	}

	m.client.mu.Lock()
	defer m.client.mu.Unlock()

	// Capture the params for validation
	// 记录参数供验证。
	if len(params) > 0 && params[0] != nil {
		m.lastCreateParams = params[0]
	}

	// Track the collection creation
	// 跟踪集合创建。
	if m.client.collections[""] == nil {
		m.client.collections[""] = make(map[string]bool)
	}
	m.client.collections[""][collectionName] = true

	return &tcvectordb.Collection{}, nil
}

func (m *mockCollectionInterface) DescribeCollection(ctx context.Context, collectionName string) (*tcvectordb.DescribeCollectionResult, error) {
	if m.client.describeCollectionError != nil {
		return nil, m.client.describeCollectionError
	}
	// Return the configured collection description, or a basic one
	// 返回配置的集合描述，未配置时返回基础描述。
	if m.describeCollectionResult != nil {
		return m.describeCollectionResult, nil
	}
	// Return a basic collection description with vector index
	// 返回含向量索引的基础集合描述。
	return createMockCollectionDesc(true, false, []string{"id", "created_at", "metadata"}), nil
}

// Implement other required methods with no-op or basic implementations
// 其他必需方法使用空操作或基本实现。
func (m *mockCollectionInterface) CreateCollection(ctx context.Context, name string, shardNum, replicaNum uint32, description string, index tcvectordb.Indexes, params ...*tcvectordb.CreateCollectionParams) (*tcvectordb.Collection, error) {
	return m.CreateCollectionIfNotExists(ctx, name, shardNum, replicaNum, description, index, params...)
}

func (m *mockCollectionInterface) ListCollection(ctx context.Context) (*tcvectordb.ListCollectionResult, error) {
	return &tcvectordb.ListCollectionResult{}, nil
}

func (m *mockCollectionInterface) DropCollection(ctx context.Context, collectionName string) (*tcvectordb.DropCollectionResult, error) {
	return &tcvectordb.DropCollectionResult{}, nil
}

func (m *mockCollectionInterface) TruncateCollection(ctx context.Context, collectionName string) (*tcvectordb.TruncateCollectionResult, error) {
	return &tcvectordb.TruncateCollectionResult{}, nil
}

func (m *mockCollectionInterface) Collection(name string) *tcvectordb.Collection {
	return &tcvectordb.Collection{
		CollectionName: name,
		IndexInterface: &mockIndexInterface{},
	}
}

// mockIndexInterface implements tcvectordb.IndexInterface for testing.
// 供测试使用的模拟索引接口。
type mockIndexInterface struct{}

func (m *mockIndexInterface) AddIndex(ctx context.Context, params ...*tcvectordb.AddIndexParams) error {
	// No-op for testing
	// 测试时不执行操作。
	return nil
}

func (m *mockIndexInterface) DropIndex(ctx context.Context, params tcvectordb.DropIndexParams) error {
	return nil
}

func (m *mockIndexInterface) ModifyVectorIndex(ctx context.Context, param tcvectordb.ModifyVectorIndexParam) error {
	return nil
}

func (m *mockIndexInterface) RebuildIndex(ctx context.Context, params ...*tcvectordb.RebuildIndexParams) (*tcvectordb.RebuildIndexResult, error) {
	return &tcvectordb.RebuildIndexResult{}, nil
}

func (m *mockIndexInterface) Debug(v bool) {}

func (m *mockIndexInterface) WithTimeout(t time.Duration) {}

func (m *mockIndexInterface) Close() {}

func (m *mockIndexInterface) Options() tcvectordb.ClientOption {
	return tcvectordb.ClientOption{}
}

func (m *mockIndexInterface) Request(ctx context.Context, req, res any) error {
	return nil
}

func (m *mockCollectionInterface) Debug(v bool) {}

func (m *mockCollectionInterface) WithTimeout(t time.Duration) {}

func (m *mockCollectionInterface) Close() {}

func (m *mockCollectionInterface) Options() tcvectordb.ClientOption {
	return tcvectordb.ClientOption{}
}

func (m *mockCollectionInterface) Request(ctx context.Context, req, res any) error {
	return nil
}

// TruncateCollection truncates a collection (for DeleteAll support).
// 清空集合以支持全部删除。
func (m *mockClient) TruncateCollection(ctx context.Context, dbName, collectionName string) (*tcvectordb.TruncateCollectionResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Clear all documents
	// 清除所有文档。
	m.documents = make(map[string]tcvectordb.Document)
	return &tcvectordb.TruncateCollectionResult{}, nil
}

// defaultMockDocBuilder creates a default document builder for mock testing
// 为模拟测试创建默认文档构建器。
func defaultMockDocBuilder(opt options) DocBuilderFunc {
	return func(tcDoc tcvectordb.Document) (*document.Document, []float64, error) {
		doc := &document.Document{
			ID: tcDoc.Id,
		}

		// Extract fields
		// 提取字段。
		if nameField, ok := tcDoc.Fields[opt.nameFieldName]; ok {
			if name, ok := nameField.Val.(string); ok {
				doc.Name = name
			}
		}
		if contentField, ok := tcDoc.Fields[opt.contentFieldName]; ok {
			if content, ok := contentField.Val.(string); ok {
				doc.Content = content
			}
		}
		if metadataField, ok := tcDoc.Fields[opt.metadataFieldName]; ok {
			if metadata, ok := metadataField.Val.(map[string]any); ok {
				doc.Metadata = metadata
			}
		}

		// Convert vector from float32 to float64
		// 将单精度向量转为双精度向量。
		embedding := make([]float64, len(tcDoc.Vector))
		for i, v := range tcDoc.Vector {
			embedding[i] = float64(v)
		}

		return doc, embedding, nil
	}
}

// Helper function to create a VectorStore with mock client for testing
// 使用模拟客户端创建测试用向量存储。
func newVectorStoreWithMockClient(mockClient *mockClient, opts ...Option) *VectorStore {
	option := defaultOptions
	// Disable TSVector by default in mock tests to avoid encoder dependency
	// 模拟测试默认关闭文本搜索向量，避免依赖编码器。
	option.enableTSVector = false

	for _, opt := range opts {
		opt(&option)
	}

	// Set default docBuilder if not provided
	// 未提供时设置默认文档构建器。
	if option.docBuilder == nil {
		option.docBuilder = defaultMockDocBuilder(option)
	}

	vs := &VectorStore{
		client:          mockClient,
		option:          option,
		filterConverter: &tcVectorConverter{},
		// Will be initialized if enableTSVector is true
		// 启用文本搜索向量时初始化。
		sparseEncoder: nil,
	}

	// Initialize sparse encoder if needed
	// 按需初始化稀疏编码器。
	if option.enableTSVector {
		// For testing, we can skip the sparse encoder initialization
		// or use a mock encoder if needed
		// sparseEncoder, _ := encoder.NewBM25Encoder(&encoder.BM25EncoderParams{Bm25Language: option.language})
		// vs.sparseEncoder = sparseEncoder
		// 测试中可跳过稀疏编码器初始化或按需使用模拟编码器。
	}

	return vs
}

// mockSparseEncoder is a mock implementation of sparseEncoder interface for testing.
// 测试用的模拟稀疏编码器实现。
type mockSparseEncoder struct{}

// newMockSparseEncoder creates a new mock sparse encoder.
// 创建模拟稀疏编码器。
func newMockSparseEncoder() *mockSparseEncoder {
	return &mockSparseEncoder{}
}

// EncodeText encodes a single text into sparse vector format.
// 将单段文本编码为稀疏向量。
func (m *mockSparseEncoder) EncodeText(text string) ([]encoder.SparseVecItem, error) {
	// Return a simple mock sparse vector
	// 返回简单的模拟稀疏向量。
	return []encoder.SparseVecItem{
		{TermId: 1, Score: 0.8},
		{TermId: 2, Score: 0.6},
	}, nil
}

// EncodeQuery encodes a single query into sparse vector format.
// 将单个查询编码为稀疏向量。
func (m *mockSparseEncoder) EncodeQuery(query string) ([]encoder.SparseVecItem, error) {
	return m.EncodeText(query)
}

// EncodeQueries encodes multiple queries into sparse vector format.
// 将多个查询编码为稀疏向量。
func (m *mockSparseEncoder) EncodeQueries(queries []string) ([][]encoder.SparseVecItem, error) {
	result := make([][]encoder.SparseVecItem, len(queries))
	for i, query := range queries {
		sparseVec, err := m.EncodeText(query)
		if err != nil {
			return nil, err
		}
		result[i] = sparseVec
	}
	return result, nil
}

// TestVectorStore_GetFilterFieldName tests the getFilterFieldName method.
// 测试获取过滤字段名的方法。
func TestVectorStore_GetFilterFieldName(t *testing.T) {
	tests := []struct {
		name         string   `desc:"测试用例名称"`
		filterFields []string `desc:"用于过滤的字段"`
		inputField   string   `desc:"输入字段"`
		expected     string   `desc:"预期结果"`
	}{
		{
			name:         "field_in_filterFields",
			filterFields: []string{"category", "content_type", "topic"},
			inputField:   "content_type",
			expected:     "content_type",
		},
		{
			name:         "field_not_in_filterFields",
			filterFields: []string{"category", "topic"},
			inputField:   "content_type",
			expected:     "metadata.content_type",
		},
		{
			name:         "empty_filterFields",
			filterFields: []string{},
			inputField:   "category",
			expected:     "metadata.category",
		},
		{
			name:         "field_in_default_filterFields",
			filterFields: []string{"uri", "source_name"},
			inputField:   "uri",
			expected:     "uri",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newMockClient()
			vs := newVectorStoreWithMockClient(mockClient,
				WithDatabase("test_db"),
				WithCollection("test_collection"),
				WithIndexDimension(3),
				WithFilterIndexFields(tt.filterFields),
			)

			result := vs.getFilterFieldName(tt.inputField)
			if result != tt.expected {
				t.Errorf("getFilterFieldName() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// Test_initVectorDB tests the initVectorDB function error handling.
// 测试初始化向量数据库时的错误处理。
func Test_initVectorDB(t *testing.T) {
	baseOptions := options{
		database:              "test_db",
		collection:            "test_collection",
		indexDimension:        128,
		sharding:              1,
		replicas:              0,
		idFieldName:           "id",
		contentFieldName:      "content",
		embeddingFieldName:    "vector",
		metadataFieldName:     "metadata",
		createdAtFieldName:    "created_at",
		sparseVectorFieldName: "sparse_vector",
		filterIndexes:         []tcvectordb.FilterIndex{},
	}

	tests := []struct {
		name        string                         `desc:"测试用例名称"`
		setupClient func() storage.ClientInterface `desc:"配置客户端的函数"`
		options     options                        `desc:"配置选项"`
		wantErr     bool                           `desc:"是否预期出错"`
		errContains string                         `desc:"错误消息应包含的文本"`
	}{
		{
			name: "create_database_error",
			setupClient: func() storage.ClientInterface {
				return &mockClientWithDBError{
					mockClient:          newMockClient(),
					createDatabaseError: errors.New("database creation failed"),
				}
			},
			options:     baseOptions,
			wantErr:     true,
			errContains: "database creation failed",
		},
		{
			name: "database_not_found",
			setupClient: func() storage.ClientInterface {
				return &mockClientWithDBError{
					mockClient:  newMockClient(),
					returnNilDB: true,
				}
			},
			options:     baseOptions,
			wantErr:     true,
			errContains: "not found",
		},
		{
			name: "check_collection_exists_error",
			setupClient: func() storage.ClientInterface {
				return &mockClientWithCollectionError{
					mockClient:            newMockClient(),
					existsCollectionError: errors.New("check exists failed"),
				}
			},
			options:     baseOptions,
			wantErr:     true,
			errContains: "check collection exists",
		},
		{
			name: "collection_already_exists",
			setupClient: func() storage.ClientInterface {
				client := newMockClient()
				client.databases["test_db"] = true
				if client.collections["test_db"] == nil {
					client.collections["test_db"] = make(map[string]bool)
				}
				client.collections["test_db"]["test_collection"] = true
				return client
			},
			options: baseOptions,
			wantErr: false,
		},
		{
			name: "create_collection_with_enableTSVector",
			setupClient: func() storage.ClientInterface {
				return newMockClient()
			},
			options: options{
				database:              "test_db",
				collection:            "test_collection",
				indexDimension:        128,
				sharding:              1,
				replicas:              0,
				idFieldName:           "id",
				contentFieldName:      "content",
				embeddingFieldName:    "vector",
				metadataFieldName:     "metadata",
				createdAtFieldName:    "created_at",
				sparseVectorFieldName: "sparse_vector",
				filterIndexes:         []tcvectordb.FilterIndex{},
				enableTSVector:        true,
			},
			wantErr: false,
		},
		{
			name: "create_collection_error",
			setupClient: func() storage.ClientInterface {
				return &mockClientWithCollectionError{
					mockClient:            newMockClient(),
					createCollectionError: errors.New("create collection failed"),
				}
			},
			options:     baseOptions,
			wantErr:     true,
			errContains: "create collection",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := tt.setupClient()
			err := initVectorDB(client, tt.options)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error but got nil")
				}
				if !contains(err.Error(), tt.errContains) {
					t.Errorf("error = %v, want error containing %q", err, tt.errContains)
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error = %v", err)
				}
			}
		})
	}
}

// mockClientWithDBError extends mockClient to simulate database-level errors.
// 扩展模拟客户端以模拟数据库级错误。
type mockClientWithDBError struct {
	*mockClient         `desc:"模拟客户端"`
	createDatabaseError error `desc:"创建数据库错误"`
	returnNilDB         bool  `desc:"是否返回空数据库实例"`
}

// CreateDatabaseIfNotExists simulates database creation with potential errors.
// 模拟可能失败的按需创建数据库操作。
func (m *mockClientWithDBError) CreateDatabaseIfNotExists(ctx context.Context, dbName string) (*tcvectordb.CreateDatabaseResult, error) {
	if m.createDatabaseError != nil {
		return nil, m.createDatabaseError
	}
	return m.mockClient.CreateDatabaseIfNotExists(ctx, dbName)
}

// Database returns nil when configured to simulate database not found.
// 配置为模拟数据库不存在时返回 nil。
func (m *mockClientWithDBError) Database(dbName string) *tcvectordb.Database {
	if m.returnNilDB {
		return nil
	}
	return m.mockClient.Database(dbName)
}

// mockClientWithCollectionError extends mockClient to simulate collection-level errors.
// 扩展模拟客户端以模拟集合级错误。
type mockClientWithCollectionError struct {
	*mockClient           `desc:"模拟客户端"`
	existsCollectionError error `desc:"检查集合存在性时的错误"`
	createCollectionError error `desc:"创建集合错误"`
}

// CreateDatabaseIfNotExists for mockClientWithCollectionError.
// 为模拟集合错误的客户端实现按需建库。
func (m *mockClientWithCollectionError) CreateDatabaseIfNotExists(ctx context.Context, dbName string) (*tcvectordb.CreateDatabaseResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.databases[dbName] = true
	return &tcvectordb.CreateDatabaseResult{}, nil
}

// Database returns a mock database - we set errors on the mockClient level.
// 返回模拟数据库，错误由模拟客户端设置。
func (m *mockClientWithCollectionError) Database(dbName string) *tcvectordb.Database {
	// Set the error flags on the embedded mockClient so that collection operations will fail
	// 在嵌入的模拟客户端上设置错误标志，使集合操作失败。
	m.mockClient.existsCollectionError = m.existsCollectionError
	m.mockClient.createCollectionError = m.createCollectionError
	return m.mockClient.Database(dbName)
}

// contains checks if a string contains a substring.
// 检查字符串是否包含指定子串。
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		(len(s) > 0 && len(substr) > 0 && findSubstring(s, substr)))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// Test_initVectorDB_CreateCollectionParams tests CreateCollectionParams configuration.
// 测试集合创建参数配置。
func Test_initVectorDB_CreateCollectionParams(t *testing.T) {
	tests := []struct {
		name               string `desc:"测试用例名称"`
		embeddingModel     string `desc:"嵌入模型"`
		filterAll          bool   `desc:"是否匹配全部记录"`
		expectEmbedding    bool   `desc:"预期嵌入向量"`
		expectFilterConfig bool   `desc:"预期过滤配置"`
		expectedModelName  string `desc:"预期模型名"`
	}{
		{
			name:               "no_remote_embedding_no_filterAll",
			embeddingModel:     "",
			filterAll:          false,
			expectEmbedding:    false,
			expectFilterConfig: false,
		},
		{
			name:               "with_remote_embedding_bge-base-zh",
			embeddingModel:     "bge-base-zh",
			filterAll:          false,
			expectEmbedding:    true,
			expectFilterConfig: false,
			expectedModelName:  "bge-base-zh",
		},
		{
			name:               "with_remote_embedding_m3e-base",
			embeddingModel:     "m3e-base",
			filterAll:          false,
			expectEmbedding:    true,
			expectFilterConfig: false,
			expectedModelName:  "m3e-base",
		},
		{
			name:               "with_filterAll_only",
			embeddingModel:     "",
			filterAll:          true,
			expectEmbedding:    false,
			expectFilterConfig: true,
		},
		{
			name:               "with_both_remote_embedding_and_filterAll",
			embeddingModel:     "text-embedding-ada-002",
			filterAll:          true,
			expectEmbedding:    true,
			expectFilterConfig: true,
			expectedModelName:  "text-embedding-ada-002",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create mock client
			// 创建模拟客户端。
			mockClient := newMockClient()

			// Prepare options
			// 准备选项。
			opts := options{
				database:           "test_db",
				collection:         "test_collection",
				indexDimension:     128,
				embeddingModel:     tt.embeddingModel,
				filterAll:          tt.filterAll,
				contentFieldName:   "content",
				embeddingFieldName: "vector",
				metadataFieldName:  "metadata",
				idFieldName:        "id",
				createdAtFieldName: "created_at",
				sharding:           1,
				replicas:           0,
				filterIndexes:      []tcvectordb.FilterIndex{},
			}

			// Call initVectorDB
			// 调用向量数据库初始化函数。
			err := initVectorDB(mockClient, opts)
			if err != nil {
				t.Fatalf("initVectorDB failed: %v", err)
			}

			// Get the captured CreateCollectionParams
			// 获取记录的集合创建参数。
			if mockClient.lastCollectionInterface == nil {
				t.Fatal("lastCollectionInterface is nil")
			}

			createParams := mockClient.lastCollectionInterface.lastCreateParams

			// Verify embedding configuration
			// 验证向量化配置。
			if tt.expectEmbedding {
				if createParams == nil || createParams.Embedding == nil {
					t.Error("Expected Embedding config but got nil")
				} else {
					if createParams.Embedding.ModelName != tt.expectedModelName {
						t.Errorf("ModelName = %v, want %v", createParams.Embedding.ModelName, tt.expectedModelName)
					}
					if createParams.Embedding.Field != opts.contentFieldName {
						t.Errorf("Embedding.Field = %v, want %v", createParams.Embedding.Field, opts.contentFieldName)
					}
					if createParams.Embedding.VectorField != opts.embeddingFieldName {
						t.Errorf("Embedding.VectorField = %v, want %v", createParams.Embedding.VectorField, opts.embeddingFieldName)
					}
				}
			} else {
				if createParams != nil && createParams.Embedding != nil {
					t.Error("Expected no Embedding config but got one")
				}
			}

			// Verify filterAll configuration
			// 验证全字段过滤配置。
			if tt.expectFilterConfig {
				if createParams == nil || createParams.FilterIndexConfig == nil {
					t.Error("Expected FilterIndexConfig but got nil")
				} else if !createParams.FilterIndexConfig.FilterAll {
					t.Error("Expected FilterAll to be true")
				}
			} else {
				if createParams != nil && createParams.FilterIndexConfig != nil && createParams.FilterIndexConfig.FilterAll {
					t.Error("Expected no FilterIndexConfig or FilterAll=false")
				}
			}
		})
	}
}

// Test_checkIndexes_FilterAll tests the filterAll skip logic in checkIndexes.
// 测试全字段过滤模式下跳过索引检查的逻辑。
func Test_checkIndexes_FilterAll(t *testing.T) {
	tests := []struct {
		name            string                               `desc:"测试用例名称"`
		filterAll       bool                                 `desc:"是否匹配全部记录"`
		enableTSVector  bool                                 `desc:"是否启用全文检索向量"`
		existingIndexes *tcvectordb.DescribeCollectionResult `desc:"已有索引"`
		expectError     bool                                 `desc:"是否预期报错"`
	}{
		{
			name:            "filterAll_enabled_skips_filter_index_validation",
			filterAll:       true,
			enableTSVector:  false,
			existingIndexes: createMockCollectionDesc(true, false, []string{}),
			expectError:     false,
		},
		{
			name:            "filterAll_disabled_validates_filter_indexes",
			filterAll:       false,
			enableTSVector:  false,
			existingIndexes: createMockCollectionDesc(true, false, []string{"id", "created_at", "metadata"}),
			expectError:     false,
		},
		{
			name:            "filterAll_with_tsvector_enabled",
			filterAll:       true,
			enableTSVector:  true,
			existingIndexes: createMockCollectionDesc(true, true, []string{}),
			expectError:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create mock client
			// 创建模拟客户端。
			mockClient := newMockClient()

			// Get database and set up the collection description
			// 获取数据库并设置集合描述。
			db := mockClient.Database("test_db")
			if mockColInterface, ok := db.CollectionInterface.(*mockCollectionInterface); ok {
				mockColInterface.describeCollectionResult = tt.existingIndexes
			}

			// Mark collection as existing
			// 将集合标记为已存在。
			mockClient.collections[""] = make(map[string]bool)
			mockClient.collections[""]["test_collection"] = true

			// Prepare options
			// 准备选项。
			opts := options{
				database:              "test_db",
				collection:            "test_collection",
				filterAll:             tt.filterAll,
				enableTSVector:        tt.enableTSVector,
				embeddingFieldName:    "vector",
				sparseVectorFieldName: "sparse_vector",
				idFieldName:           "id",
				createdAtFieldName:    "created_at",
				metadataFieldName:     "metadata",
				filterIndexes: []tcvectordb.FilterIndex{
					{FieldName: "new_field", FieldType: tcvectordb.String, IndexType: tcvectordb.FILTER},
				},
			}

			// Call checkIndexes
			// 调用索引检查函数。
			err := checkIndexes(db, opts)

			if tt.expectError {
				if err == nil {
					t.Error("expected error but got nil")
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
			}
		})
	}
}

// createMockCollectionDesc creates a mock DescribeCollectionResult for testing.
// 创建测试用模拟集合描述结果。
func createMockCollectionDesc(hasVectorIndex, hasSparseIndex bool, filterFieldNames []string) *tcvectordb.DescribeCollectionResult {
	indexes := tcvectordb.Indexes{
		VectorIndex:       []tcvectordb.VectorIndex{},
		FilterIndex:       []tcvectordb.FilterIndex{},
		SparseVectorIndex: []tcvectordb.SparseVectorIndex{},
	}

	if hasVectorIndex {
		indexes.VectorIndex = append(indexes.VectorIndex, tcvectordb.VectorIndex{
			FilterIndex: tcvectordb.FilterIndex{
				FieldName: "vector",
				FieldType: tcvectordb.Vector,
				IndexType: tcvectordb.HNSW,
			},
			MetricType: tcvectordb.COSINE,
			Dimension:  128,
			Params: &tcvectordb.HNSWParam{
				M:              32,
				EfConstruction: 400,
			},
		})
	}

	if hasSparseIndex {
		indexes.SparseVectorIndex = append(indexes.SparseVectorIndex, tcvectordb.SparseVectorIndex{
			FieldName:  "sparse_vector",
			FieldType:  tcvectordb.SparseVector,
			IndexType:  tcvectordb.SPARSE_INVERTED,
			MetricType: tcvectordb.IP,
		})
	}

	for _, fieldName := range filterFieldNames {
		indexes.FilterIndex = append(indexes.FilterIndex, tcvectordb.FilterIndex{
			FieldName: fieldName,
			FieldType: tcvectordb.String,
			IndexType: tcvectordb.FILTER,
		})
	}

	result := &tcvectordb.DescribeCollectionResult{}
	result.Indexes = indexes
	result.IndexInterface = &mockIndexInterface{}
	return result
}

// TestNewConnectionPriority tests the connection priority: Instance Name > URL
// 测试连接优先级，实例名优先于 URL。
func TestNewConnectionPriority(t *testing.T) {
	t.Run("instance_priority_over_url", func(t *testing.T) {
		oldBuilder := storage.GetClientBuilder()
		defer func() { storage.SetClientBuilder(oldBuilder) }()

		var receivedOpts *storage.ClientBuilderOpts
		storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.ClientInterface, error) {
			builderOpts := &storage.ClientBuilderOpts{}
			for _, opt := range opts {
				opt(builderOpts)
			}
			receivedOpts = builderOpts
			return newMockClient(), nil
		})

		instanceURL := "http://instance-host:8080"
		storage.RegisterTcVectorInstance("test-priority-instance",
			storage.WithClientBuilderHTTPURL(instanceURL),
			storage.WithClientBuilderUserName("instance-user"),
			storage.WithClientBuilderKey("instance-key"))

		// Instance should take priority over URL
		// 实例应优先于 URL。
		_, err := New(
			WithTCVectorInstance("test-priority-instance"),
			WithURL("http://url-host:8080"),
			WithUsername("url-user"),
			WithPassword("url-key"),
			WithDatabase("test_db"),
			WithCollection("test_collection"),
			WithIndexDimension(128),
			WithEnableTSVector(false),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if receivedOpts == nil {
			t.Fatal("receivedOpts is nil")
		}
		if receivedOpts.HTTPURL != instanceURL {
			t.Errorf("expected HTTPURL=%s, got %s", instanceURL, receivedOpts.HTTPURL)
		}
		if receivedOpts.UserName != "instance-user" {
			t.Errorf("expected UserName=instance-user, got %s", receivedOpts.UserName)
		}
	})

	t.Run("url_used_when_no_instance", func(t *testing.T) {
		oldBuilder := storage.GetClientBuilder()
		defer func() { storage.SetClientBuilder(oldBuilder) }()

		var receivedOpts *storage.ClientBuilderOpts
		storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.ClientInterface, error) {
			builderOpts := &storage.ClientBuilderOpts{}
			for _, opt := range opts {
				opt(builderOpts)
			}
			receivedOpts = builderOpts
			return newMockClient(), nil
		})

		expectedURL := "http://url-host:8080"
		// URL should be used when no instance is specified
		// 未指定实例时应使用 URL。
		_, err := New(
			WithURL(expectedURL),
			WithUsername("url-user"),
			WithPassword("url-key"),
			WithDatabase("test_db"),
			WithCollection("test_collection"),
			WithIndexDimension(128),
			WithEnableTSVector(false),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if receivedOpts == nil {
			t.Fatal("receivedOpts is nil")
		}
		if receivedOpts.HTTPURL != expectedURL {
			t.Errorf("expected HTTPURL=%s, got %s", expectedURL, receivedOpts.HTTPURL)
		}
		if receivedOpts.UserName != "url-user" {
			t.Errorf("expected UserName=url-user, got %s", receivedOpts.UserName)
		}
	})

	t.Run("instance_not_found_error", func(t *testing.T) {
		_, err := New(
			WithTCVectorInstance("non-existent-instance"),
			WithDatabase("test_db"),
			WithCollection("test_collection"),
		)
		if err == nil {
			t.Fatal("expected error but got nil")
		}
		if !errors.Is(err, nil) && err.Error() != "tcvectordb instance non-existent-instance not found" {
			// Check error message contains expected text
			// 检查错误消息包含预期文本。
			if !containsString(err.Error(), "not found") {
				t.Errorf("expected error to contain 'not found', got: %v", err)
			}
		}
	})

	t.Run("instance_with_extra_options", func(t *testing.T) {
		oldBuilder := storage.GetClientBuilder()
		defer func() { storage.SetClientBuilder(oldBuilder) }()

		var receivedOpts *storage.ClientBuilderOpts
		storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.ClientInterface, error) {
			builderOpts := &storage.ClientBuilderOpts{}
			for _, opt := range opts {
				opt(builderOpts)
			}
			receivedOpts = builderOpts
			return newMockClient(), nil
		})

		instanceURL := "http://instance-host:8080"
		storage.RegisterTcVectorInstance("test-instance-extra-opts",
			storage.WithClientBuilderHTTPURL(instanceURL),
			storage.WithClientBuilderUserName("instance-user"),
			storage.WithClientBuilderKey("instance-key"))

		extraOpt := "instance-extra-option"
		_, err := New(
			WithTCVectorInstance("test-instance-extra-opts"),
			WithExtraOptions(extraOpt),
			WithDatabase("test_db"),
			WithCollection("test_collection"),
			WithIndexDimension(128),
			WithEnableTSVector(false),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if receivedOpts == nil {
			t.Fatal("receivedOpts is nil")
		}
		if receivedOpts.HTTPURL != instanceURL {
			t.Errorf("expected HTTPURL=%s, got %s", instanceURL, receivedOpts.HTTPURL)
		}
		if len(receivedOpts.ExtraOptions) != 1 {
			t.Errorf("expected 1 extra option, got %d", len(receivedOpts.ExtraOptions))
		}
		if receivedOpts.ExtraOptions[0] != extraOpt {
			t.Errorf("expected extra option=%s, got %v", extraOpt, receivedOpts.ExtraOptions[0])
		}
	})

	t.Run("url_with_extra_options", func(t *testing.T) {
		oldBuilder := storage.GetClientBuilder()
		defer func() { storage.SetClientBuilder(oldBuilder) }()

		var receivedOpts *storage.ClientBuilderOpts
		storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.ClientInterface, error) {
			builderOpts := &storage.ClientBuilderOpts{}
			for _, opt := range opts {
				opt(builderOpts)
			}
			receivedOpts = builderOpts
			return newMockClient(), nil
		})

		expectedURL := "http://url-host:8080"
		extraOpt := "url-extra-option"
		_, err := New(
			WithURL(expectedURL),
			WithUsername("url-user"),
			WithPassword("url-key"),
			WithExtraOptions(extraOpt),
			WithDatabase("test_db"),
			WithCollection("test_collection"),
			WithIndexDimension(128),
			WithEnableTSVector(false),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if receivedOpts == nil {
			t.Fatal("receivedOpts is nil")
		}
		if receivedOpts.HTTPURL != expectedURL {
			t.Errorf("expected HTTPURL=%s, got %s", expectedURL, receivedOpts.HTTPURL)
		}
		if len(receivedOpts.ExtraOptions) != 1 {
			t.Errorf("expected 1 extra option, got %d", len(receivedOpts.ExtraOptions))
		}
		if receivedOpts.ExtraOptions[0] != extraOpt {
			t.Errorf("expected extra option=%s, got %v", extraOpt, receivedOpts.ExtraOptions[0])
		}
	})

	t.Run("builder_error", func(t *testing.T) {
		oldBuilder := storage.GetClientBuilder()
		defer func() { storage.SetClientBuilder(oldBuilder) }()

		storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.ClientInterface, error) {
			return nil, errors.New("builder error")
		})

		_, err := New(
			WithURL("http://url-host:8080"),
			WithUsername("url-user"),
			WithPassword("url-key"),
			WithDatabase("test_db"),
			WithCollection("test_collection"),
		)
		if err == nil {
			t.Fatal("expected error but got nil")
		}
		if !containsString(err.Error(), "create client failed") {
			t.Errorf("expected error to contain 'create client failed', got: %v", err)
		}
	})
}

func TestNewWithTCSparseEncoder(t *testing.T) {
	oldBuilder := storage.GetClientBuilder()
	defer func() { storage.SetClientBuilder(oldBuilder) }()

	storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.ClientInterface, error) {
		return newMockClient(), nil
	})

	t.Run("uses_provided_encoder", func(t *testing.T) {
		sparseEncoder := newMockSparseEncoder()
		vs, err := New(
			WithDatabase("test_db"),
			WithCollection("test_collection"),
			WithIndexDimension(128),
			WithEnableTSVector(true),
			WithTCSparseEncoder(sparseEncoder),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if vs.sparseEncoder != sparseEncoder {
			t.Fatalf("expected provided sparse encoder to be used")
		}
	})

	t.Run("creates_default_encoder_when_not_provided", func(t *testing.T) {
		ensureDefaultStopWordsFile(t)

		_, err := New(
			WithDatabase("test_db"),
			WithCollection("test_collection"),
			WithIndexDimension(128),
			WithEnableTSVector(true),
			WithLanguage("invalid"),
		)
		if err == nil {
			t.Fatal("expected error but got nil")
		}
		if !containsString(err.Error(), "tcvectordb new bm25 encoder") {
			t.Fatalf("expected bm25 encoder error, got: %v", err)
		}
	})
}

func ensureDefaultStopWordsFile(t *testing.T) {
	t.Helper()

	path := filepath.Join(tcvdbtext.DefaultStorageDir, tcvdbtext.DefaultStopWordsFileName)
	if _, err := os.Stat(path); err == nil {
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat default stop words file: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create default stop words dir: %v", err)
	}
	if err := os.WriteFile(path, []byte("\n"), 0o644); err != nil {
		t.Fatalf("write default stop words file: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
}

// containsString checks if s contains substr.
// 检查字符串是否包含指定子串。
func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsSubstring(s, substr))
}

func containsSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
