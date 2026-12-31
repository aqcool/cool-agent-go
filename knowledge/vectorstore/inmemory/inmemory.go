// Package inmemory provides an in-memory vector store implementation.
// 提供内存向量存储实现。
package inmemory

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/filter"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

var (
	// errDocumentCannotBeNil is the error when the document is nil.
	// 文档为 nil 时的错误。
	errDocumentCannotBeNil = errors.New("document cannot be nil")
	// errDocumentIDCannotBeEmpty is the error when the document ID is empty.
	// 文档标识为空时的错误。
	errDocumentIDCannotBeEmpty = errors.New("document ID cannot be empty")
	// errEmbeddingCannotBeEmpty is the error when the embedding is empty.
	// 向量为空时返回的错误。
	errEmbeddingCannotBeEmpty = errors.New("embedding cannot be empty")

	// defaultMaxResults is the default maximum number of search results.
	// 默认搜索结果数上限。
	defaultMaxResults = 10
)
var _ vectorstore.VectorStore = (*VectorStore)(nil)

// VectorStore implements vectorstore.VectorStore interface using in-memory storage.
// 在内存中实现向量存储接口。
type VectorStore struct {
	documents  map[string]*document.Document `desc:"文档列表"`
	embeddings map[string][]float64          `desc:"嵌入向量列表"`
	mutex      sync.RWMutex                  `desc:"保护共享状态的锁"`

	// maxResults is the maximum number of search results.
	// 搜索结果数上限。
	maxResults int `desc:"最多返回的结果数"`

	filterConverter searchfilter.Converter[filter.Predicate] `desc:"过滤条件转换器"`
}

// Option represents a functional option for configuring VectorStore.
// 配置向量存储的函数式选项。
type Option func(*VectorStore)

// WithMaxResults sets the maximum number of search results.
// 设置搜索结果数上限。
func WithMaxResults(maxResults int) Option {
	return func(vs *VectorStore) {
		if maxResults <= 0 {
			maxResults = defaultMaxResults
		}
		vs.maxResults = maxResults
	}
}

// New creates a new in-memory vector store instance with options.
// 按选项创建内存向量存储实例。
func New(opts ...Option) *VectorStore {
	vs := &VectorStore{
		documents:       make(map[string]*document.Document),
		embeddings:      make(map[string][]float64),
		maxResults:      defaultMaxResults,
		filterConverter: &filter.Converter{},
	}

	// Apply options.
	// 应用配置选项。
	for _, opt := range opts {
		opt(vs)
	}

	return vs
}

// Add implements vectorstore.VectorStore interface.
// 实现向量存储的添加方法。
func (vs *VectorStore) Add(ctx context.Context, doc *document.Document, embedding []float64) error {
	if doc == nil {
		return errDocumentCannotBeNil
	}
	if doc.ID == "" {
		return errDocumentIDCannotBeEmpty
	}
	if len(embedding) == 0 {
		return errEmbeddingCannotBeEmpty
	}

	vs.mutex.Lock()
	defer vs.mutex.Unlock()

	clonedDoc := doc.Clone()
	now := time.Now()
	if clonedDoc.CreatedAt.IsZero() {
		clonedDoc.CreatedAt = now
	}
	clonedDoc.UpdatedAt = now

	vs.documents[doc.ID] = clonedDoc
	vs.embeddings[doc.ID] = make([]float64, len(embedding))
	copy(vs.embeddings[doc.ID], embedding)

	return nil
}

// Get implements vectorstore.VectorStore interface.
// 实现向量存储的读取方法。
func (vs *VectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	if id == "" {
		return nil, nil, errDocumentIDCannotBeEmpty
	}

	vs.mutex.RLock()
	defer vs.mutex.RUnlock()

	doc, exists := vs.documents[id]
	if !exists {
		return nil, nil, fmt.Errorf("document not found: %s", id)
	}

	embedding, exists := vs.embeddings[id]
	if !exists {
		return nil, nil, fmt.Errorf("embedding not found: %s", id)
	}

	embeddingCopy := make([]float64, len(embedding))
	copy(embeddingCopy, embedding)

	return doc.Clone(), embeddingCopy, nil
}

// Update implements vectorstore.VectorStore interface.
// 实现向量存储的更新方法。
func (vs *VectorStore) Update(ctx context.Context, doc *document.Document, embedding []float64) error {
	if doc == nil {
		return errDocumentCannotBeNil
	}
	if doc.ID == "" {
		return errDocumentIDCannotBeEmpty
	}
	if len(embedding) == 0 {
		return errEmbeddingCannotBeEmpty
	}

	vs.mutex.Lock()
	defer vs.mutex.Unlock()

	existingDoc, exists := vs.documents[doc.ID]
	if !exists {
		return fmt.Errorf("document not found: %s", doc.ID)
	}

	clonedDoc := doc.Clone()
	// Preserve original creation time
	// 保留原创建时间。
	clonedDoc.CreatedAt = existingDoc.CreatedAt
	clonedDoc.UpdatedAt = time.Now()

	vs.documents[doc.ID] = clonedDoc
	vs.embeddings[doc.ID] = make([]float64, len(embedding))
	copy(vs.embeddings[doc.ID], embedding)

	return nil
}

// Delete implements vectorstore.VectorStore interface.
// 实现向量存储的删除方法。
func (vs *VectorStore) Delete(ctx context.Context, id string) error {
	if id == "" {
		return errDocumentIDCannotBeEmpty
	}

	vs.mutex.Lock()
	defer vs.mutex.Unlock()

	if _, exists := vs.documents[id]; !exists {
		return fmt.Errorf("document not found: %s", id)
	}

	delete(vs.documents, id)
	delete(vs.embeddings, id)

	return nil
}

// Search implements vectorstore.VectorStore interface.
// 实现向量存储的搜索方法。
func (vs *VectorStore) Search(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query == nil {
		return nil, errors.New("query cannot be nil")
	}

	// Handle different search modes
	// 分别处理不同搜索模式。
	switch query.SearchMode {
	case vectorstore.SearchModeVector:
		return vs.searchByVector(ctx, query)
	case vectorstore.SearchModeFilter:
		return vs.searchByFilter(ctx, query)
	case vectorstore.SearchModeHybrid:
		// For in-memory implementation, hybrid mode falls back to vector search
		// since we don't have full-text search capabilities
		// 内存实现不具备全文检索能力，混合模式回退到向量搜索。
		if len(query.Vector) == 0 {
			return nil, fmt.Errorf("query vector cannot be empty for hybrid search")
		}
		return vs.searchByVector(ctx, query)
	case vectorstore.SearchModeKeyword:
		// For in-memory implementation, keyword search is not supported
		// Fall back to filter search
		// 内存实现不支持关键词搜索，回退到条件过滤。
		return vs.searchByFilter(ctx, query)
	default:
		// Default behavior: require vector for backward compatibility
		// 为向后兼容，默认要求提供向量。
		if len(query.Vector) == 0 {
			return nil, fmt.Errorf("query vector cannot be empty")
		}
		return vs.searchByVector(ctx, query)
	}
}

// searchByVector performs vector similarity search
// 执行向量相似度搜索。
func (vs *VectorStore) searchByVector(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if len(query.Vector) == 0 {
		return nil, fmt.Errorf("query vector cannot be empty for vector search")
	}

	vs.mutex.RLock()
	defer vs.mutex.RUnlock()

	var results []*vectorstore.ScoredDocument

	// Calculate similarity scores for all documents
	// 计算所有文档的相似度分数。
	for docID, embedding := range vs.embeddings {
		// Skip if embedding dimensions don't match
		// 跳过向量维度不匹配的文档。
		if len(embedding) != len(query.Vector) {
			continue
		}

		// Apply filter if specified
		// 如有过滤器则应用。
		if query.Filter != nil {
			if !vs.matchesFilter(docID, query.Filter) {
				continue
			}
		}

		// Calculate cosine similarity
		// 计算余弦相似度。
		score := cosineSimilarity(query.Vector, embedding)

		// Apply minimum score threshold
		// 应用最低分阈值。
		if score >= query.MinScore {
			results = append(results, &vectorstore.ScoredDocument{
				Document: vs.documents[docID].Clone(),
				Score:    score,
			})
		}
	}

	// Sort by score (descending)
	// 按分数降序排列。
	sortByScore(results)

	// Apply limit
	// 限制返回数量。
	limit := vs.getMaxResult(query.Limit)
	if len(results) > limit {
		results = results[:limit]
	}

	return &vectorstore.SearchResult{
		Results: results,
	}, nil
}

// searchByFilter performs filter-only search
// 执行纯过滤搜索。
func (vs *VectorStore) searchByFilter(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	vs.mutex.RLock()
	defer vs.mutex.RUnlock()

	var results []*vectorstore.ScoredDocument

	// Filter documents based on criteria
	// 按条件筛选文档。
	for docID := range vs.documents {
		// Apply filter if specified
		// 如有过滤器则应用。
		if query.Filter != nil {
			if !vs.matchesFilter(docID, query.Filter) {
				continue
			}
		}

		// For filter-only search, assign a default score
		// 纯过滤搜索使用默认分数。
		results = append(results, &vectorstore.ScoredDocument{
			Document: vs.documents[docID].Clone(),
			// Default score for filter matches
			// 过滤命中项的默认分数。
			Score: 1.0,
		})
	}

	// Sort by creation time (newest first) for filter-only search
	// 纯过滤搜索按创建时间从新到旧排序。
	sort.Slice(results, func(i, j int) bool {
		return results[i].Document.CreatedAt.After(results[j].Document.CreatedAt)
	})

	// Apply limit
	// 限制返回数量。
	limit := vs.getMaxResult(query.Limit)
	if len(results) > limit {
		results = results[:limit]
	}

	return &vectorstore.SearchResult{
		Results: results,
	}, nil
}

// DeleteByFilter deletes documents by filter.
// 按过滤器删除文档。
func (vs *VectorStore) DeleteByFilter(
	ctx context.Context,
	opts ...vectorstore.DeleteOption,
) error {
	config := vectorstore.ApplyDeleteOptions(opts...)
	docIDs := config.DocumentIDs
	filters := config.Filter
	deleteAll := config.DeleteAll

	// Validate parameters - similar to tcvector's validation
	// 按类似腾讯云向量存储的规则校验参数。
	if deleteAll && (len(docIDs) > 0 || len(filters) > 0) {
		return fmt.Errorf("inmemory delete all documents, but document ids or filter are provided")
	}

	vs.mutex.Lock()
	defer vs.mutex.Unlock()

	// Handle delete all case
	// 处理全部删除。
	if deleteAll {
		vs.documents = make(map[string]*document.Document)
		vs.embeddings = make(map[string][]float64)
		return nil
	}

	// Validate that at least one filter condition is provided
	// 确保至少提供一项过滤条件。
	if len(filters) == 0 && len(docIDs) == 0 {
		return fmt.Errorf("inmemory delete by filter: no filter conditions specified")
	}

	// Create a SearchFilter for reusing matchesFilter logic
	// 构造搜索过滤器以复用匹配逻辑。
	searchFilter := &vectorstore.SearchFilter{}
	if len(docIDs) > 0 {
		searchFilter.IDs = docIDs
	}
	if len(filters) > 0 {
		searchFilter.Metadata = filters
	}

	// Collect document IDs to delete
	// 收集待删除文档标识。
	var toDelete []string
	for docID := range vs.documents {
		if vs.matchesFilter(docID, searchFilter) {
			toDelete = append(toDelete, docID)
		}
	}

	// Delete the matched documents
	// 删除匹配的文档。
	for _, docID := range toDelete {
		delete(vs.documents, docID)
		delete(vs.embeddings, docID)
	}

	return nil
}

// Count counts the number of documents in the vector store.
// 统计向量存储中的文档数。
func (vs *VectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	config := vectorstore.ApplyCountOptions(opts...)
	filter := config.Filter

	vs.mutex.RLock()
	defer vs.mutex.RUnlock()

	// If no filter conditions, return total count
	// 没有过滤条件时返回总数。
	if len(filter) == 0 {
		return len(vs.documents), nil
	}

	// Create a SearchFilter for reusing matchesFilter logic
	// 构造搜索过滤器以复用匹配逻辑。
	searchFilter := &vectorstore.SearchFilter{}
	if len(filter) > 0 {
		searchFilter.Metadata = filter
	}

	// Count documents that match the filter
	// 统计匹配过滤器的文档数。
	count := 0
	for docID := range vs.documents {
		if vs.matchesFilter(docID, searchFilter) {
			count++
		}
	}

	return count, nil
}

// UpdateByFilter updates documents matching the filter with the specified field values.
// Note: This method is not supported in inmemory implementation.
// 按条件更新指定字段，内存实现暂不支持。
func (vs *VectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	return 0, errors.New("inmemory: UpdateByFilter is not supported")
}

// GetMetadata retrieves metadata from the vector store with filtering and pagination support.
// 从向量存储读取元数据，支持过滤和分页。
func (vs *VectorStore) GetMetadata(
	ctx context.Context,
	opts ...vectorstore.GetMetadataOption,
) (map[string]vectorstore.DocumentMetadata, error) {
	config, err := vectorstore.ApplyGetMetadataOptions(opts...)
	if err != nil {
		return nil, err
	}

	vs.mutex.RLock()
	defer vs.mutex.RUnlock()

	// First, collect all matching documents
	// 先收集全部匹配文档。
	var matchedDocs []string
	for docID := range vs.documents {
		// Check if document matches IDs filter
		// 检查文档标识是否匹配。
		if len(config.IDs) > 0 {
			found := false
			for _, id := range config.IDs {
				if docID == id {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		// Check if document matches metadata filter
		// 检查文档元数据是否匹配。
		if len(config.Filter) > 0 {
			searchFilter := &vectorstore.SearchFilter{Metadata: config.Filter}
			if !vs.matchesFilter(docID, searchFilter) {
				continue
			}
		}

		matchedDocs = append(matchedDocs, docID)
	}

	result := make(map[string]vectorstore.DocumentMetadata)

	// Handle pagination
	// 处理分页。
	limit := config.Limit
	offset := config.Offset

	// If limit < 0, return all matched documents (no pagination)
	// 限制为负时返回全部匹配文档，不分页。
	if limit < 0 {
		for _, docID := range matchedDocs {
			if doc, exists := vs.documents[docID]; exists {
				result[docID] = vectorstore.DocumentMetadata{
					Metadata: doc.Metadata,
				}
			}
		}
		return result, nil
	}

	// Apply offset
	// 应用偏移量。
	if offset >= len(matchedDocs) {
		// Return empty result if offset exceeds total
		// 偏移量超过总数时返回空结果。
		return result, nil
	}

	// Apply limit
	// 限制返回数量。
	end := offset + limit
	if end > len(matchedDocs) {
		end = len(matchedDocs)
	}

	// Get the paginated slice
	// 截取当前页数据。
	for i := offset; i < end; i++ {
		docID := matchedDocs[i]
		if doc, exists := vs.documents[docID]; exists {
			result[docID] = vectorstore.DocumentMetadata{
				Metadata: doc.Metadata,
			}
		}
	}

	return result, nil
}

// Close implements vectorstore.VectorStore interface.
// 实现向量存储的关闭方法。
func (vs *VectorStore) Close() error {
	vs.mutex.Lock()
	defer vs.mutex.Unlock()

	vs.documents = nil
	vs.embeddings = nil

	return nil
}

// cosineSimilarity calculates the cosine similarity between two vectors.
// 计算两个向量的余弦相似度。
func cosineSimilarity(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0.0
	}

	var dotProduct, normA, normB float64

	for i := 0; i < len(a); i++ {
		dotProduct += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}

	if normA == 0 || normB == 0 {
		return 0.0
	}

	return dotProduct / (math.Sqrt(normA) * math.Sqrt(normB))
}

// sortByScore sorts results by score in descending order using efficient sort algorithm.
// 高效地按分数降序排列结果。
func sortByScore(results []*vectorstore.ScoredDocument) {
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})
}

// matchesFilter checks if a document matches the given filter criteria.
// 判断文档是否满足过滤条件。
func (vs *VectorStore) matchesFilter(docID string, filter *vectorstore.SearchFilter) bool {
	doc, exists := vs.documents[docID]
	if !exists {
		return false
	}

	// Check ID filter
	// 检查标识过滤器。
	if len(filter.IDs) > 0 {
		found := false
		for _, id := range filter.IDs {
			if id == docID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	// Check metadata filter
	// 检查元数据过滤器。
	if len(filter.Metadata) > 0 {
		if doc.Metadata == nil {
			return false
		}
		for key, value := range filter.Metadata {
			if docValue, exists := doc.Metadata[key]; !exists || !reflect.DeepEqual(docValue, value) {
				return false
			}
		}
	}

	if filter.FilterCondition != nil {
		condFunc, err := vs.filterConverter.Convert(filter.FilterCondition)
		if err != nil {
			return false
		}
		if condFunc != nil && !condFunc(doc) {
			return false
		}
	}

	return true
}

func (vs *VectorStore) getMaxResult(maxResults int) int {
	if maxResults <= 0 {
		return vs.maxResults
	}
	return maxResults
}
