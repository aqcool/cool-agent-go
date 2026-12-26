// Package vectorstore provides interfaces for vector storage and similarity search.
// vectorstore 包提供向量存储和相似度检索接口。
package vectorstore

import (
	"context"
	"fmt"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
)

// VectorStore defines the interface for vector storage and similarity search operations.
// VectorStore 定义向量存储和相似度检索操作。
type VectorStore interface {
	// Add stores a document with its embedding vector.
	// Add 保存文档及其嵌入向量。
	Add(ctx context.Context, doc *document.Document, embedding []float64) error

	// Get retrieves a document by ID along with its embedding.
	// Get 按 ID 获取文档及其嵌入向量。
	Get(ctx context.Context, id string) (*document.Document, []float64, error)

	// Update modifies an existing document and its embedding.
	// Update 更新已有文档及其嵌入向量。
	Update(ctx context.Context, doc *document.Document, embedding []float64) error

	// Delete removes a document and its embedding.
	// Delete 删除文档及其嵌入向量。
	Delete(ctx context.Context, id string) error

	// Search performs similarity search and returns the most similar documents.
	// Used for search tool
	// Search 执行相似度检索，返回最相似的文档，供搜索工具使用。
	Search(ctx context.Context, query *SearchQuery) (*SearchResult, error)

	// DeleteByFilter deletes documents by filter.
	// DeleteByFilter 删除符合筛选条件的文档。
	DeleteByFilter(ctx context.Context, opts ...DeleteOption) error

	// UpdateByFilter updates documents matching the filter with the specified field values.
	// Supported fields: name, content, embedding, metadata.* (e.g., metadata.category, metadata.status)
	// Note: id, created_at cannot be updated via this method.
	// UpdateByFilter 将指定字段值写入符合条件的文档。支持 name、content、embedding 和 metadata.*（如 metadata.category、metadata.status）；不支持修改 id 或 created_at。
	UpdateByFilter(ctx context.Context, opts ...UpdateByFilterOption) (int64, error)

	// Count counts documents in the vector store.
	// Count 统计向量存储中的文档数量。
	Count(ctx context.Context, opts ...CountOption) (int, error)

	// GetMetadata retrieves metadata from the vector store.
	// GetMetadata 从向量存储读取元数据。
	GetMetadata(ctx context.Context, opts ...GetMetadataOption) (map[string]DocumentMetadata, error)

	// Close closes the vector store connection.
	// Close 关闭向量存储连接。
	Close() error
}

// DeleteOption represents a functional option for DeleteByFilter.
// DeleteOption 是用于配置 DeleteByFilter 的函数式选项。
type DeleteOption func(*DeleteConfig)

// DeleteConfig holds the configuration for delete operations.
// DeleteConfig 保存删除操作的配置。
type DeleteConfig struct {
	DocumentIDs []string       `desc:"要删除的文档 ID"`
	Filter      map[string]any `desc:"删除操作的筛选条件"`
	DeleteAll   bool           `desc:"是否删除全部匹配文档"`
}

// WithDeleteDocumentIDs sets the document IDs to delete.
// WithDeleteDocumentIDs 指定要删除的文档 ID。
func WithDeleteDocumentIDs(ids []string) DeleteOption {
	return func(c *DeleteConfig) {
		c.DocumentIDs = ids
	}
}

// WithDeleteFilter sets the filter for delete operations.
// WithDeleteFilter 设置删除操作的筛选条件。
func WithDeleteFilter(filter map[string]any) DeleteOption {
	return func(c *DeleteConfig) {
		c.Filter = filter
	}
}

// WithDeleteAll enables deleting all matching documents.
// WithDeleteAll 允许删除全部匹配文档。
func WithDeleteAll(deleteAll bool) DeleteOption {
	return func(c *DeleteConfig) {
		c.DeleteAll = deleteAll
	}
}

// CountOption represents a functional option for Count.
// CountOption 是用于配置 Count 的函数式选项。
type CountOption func(*CountConfig)

// CountConfig holds the configuration for count operations.
// CountConfig 保存计数操作的配置。
type CountConfig struct {
	Filter map[string]any `desc:"计数操作的筛选条件"`
}

// WithCountFilter sets the filter for count operations.
// WithCountFilter 设置计数操作的筛选条件。
func WithCountFilter(filter map[string]any) CountOption {
	return func(c *CountConfig) {
		c.Filter = filter
	}
}

// GetMetadataOption represents a functional option for GetMetadata.
// GetMetadataOption 是用于配置 GetMetadata 的函数式选项。
type GetMetadataOption func(*GetMetadataConfig)

// GetMetadataConfig holds the configuration for get metadata operations.
// GetMetadataConfig 保存读取元数据的配置。
type GetMetadataConfig struct {
	IDs    []string       `desc:"要读取元数据的文档 ID"`
	Filter map[string]any `desc:"读取元数据的筛选条件"`
	Limit  int            `desc:"最多返回的元数据条数"`
	Offset int            `desc:"读取元数据时跳过的条目数"`
}

// WithGetMetadataIDs sets the document IDs to retrieve metadata for.
// WithGetMetadataIDs 指定要读取元数据的文档 ID。
func WithGetMetadataIDs(ids []string) GetMetadataOption {
	return func(c *GetMetadataConfig) {
		c.IDs = ids
	}
}

// WithGetMetadataFilter sets the filter for get metadata operations.
// WithGetMetadataFilter 设置元数据读取的筛选条件。
func WithGetMetadataFilter(filter map[string]any) GetMetadataOption {
	return func(c *GetMetadataConfig) {
		c.Filter = filter
	}
}

// WithGetMetadataLimit sets the limit for get metadata operations.
// WithGetMetadataLimit 限制元数据读取的返回数量。
func WithGetMetadataLimit(limit int) GetMetadataOption {
	return func(c *GetMetadataConfig) {
		c.Limit = limit
	}
}

// WithGetMetadataOffset sets the offset for get metadata operations.
// WithGetMetadataOffset 设置读取元数据时的偏移量。
func WithGetMetadataOffset(offset int) GetMetadataOption {
	return func(c *GetMetadataConfig) {
		c.Offset = offset
	}
}

// UpdateByFilterOption represents a functional option for UpdateByFilter.
// UpdateByFilterOption 是用于配置 UpdateByFilter 的函数式选项。
type UpdateByFilterOption func(*UpdateByFilterConfig)

// UpdateByFilterConfig holds the configuration for update by filter operations.
// UpdateByFilterConfig 保存按条件更新文档的配置。
type UpdateByFilterConfig struct {
	// DocumentIDs filters documents by IDs.
	// DocumentIDs 按文档 ID 筛选文档。
	DocumentIDs []string `desc:"按 ID 限定待更新文档"`
	// FilterCondition filters documents by universal filter conditions.
	// FilterCondition 使用通用过滤表达式筛选文档。
	FilterCondition *searchfilter.UniversalFilterCondition `desc:"用于筛选待更新文档的通用条件"`
	// Updates contains the field-value pairs to update.
	// Supported fields:
	//   - name: update document name
	//   - content: update document content
	//   - embedding: update document embedding vector (value must be []float64)
	//   - metadata.{key}: update specific metadata field (e.g., metadata.category, metadata.status)
	// Note: id, created_at fields cannot be updated.
	// Updates 保存待更新的字段和值。支持 name、content、embedding（值必须是 []float64）和 metadata.{key}（如 metadata.category、metadata.status）；不支持修改 id 或 created_at。
	Updates map[string]any `desc:"要更新的字段和值"`
}

// WithUpdateByFilterDocumentIDs sets the document IDs to filter.
// WithUpdateByFilterDocumentIDs 指定更新操作所匹配的文档 ID。
func WithUpdateByFilterDocumentIDs(ids []string) UpdateByFilterOption {
	return func(c *UpdateByFilterConfig) {
		c.DocumentIDs = ids
	}
}

// WithUpdateByFilterCondition sets the filter condition for update operations.
// WithUpdateByFilterCondition 设置更新时的筛选条件。
func WithUpdateByFilterCondition(cond *searchfilter.UniversalFilterCondition) UpdateByFilterOption {
	return func(c *UpdateByFilterConfig) {
		c.FilterCondition = cond
	}
}

// WithUpdateByFilterUpdates sets the field-value pairs to update.
// Supported fields:
//   - name: update document name
//   - content: update document content
//   - embedding: update document embedding vector (value must be []float64)
//   - metadata.{key}: update specific metadata field (e.g., metadata.category, metadata.status)
//
// Note: id, created_at fields cannot be updated.
// WithUpdateByFilterUpdates 设置待更新的字段和值。支持 name、content、embedding（值必须是 []float64）和 metadata.{key}（如 metadata.category、metadata.status）；不支持修改 id 或 created_at。
func WithUpdateByFilterUpdates(updates map[string]any) UpdateByFilterOption {
	return func(c *UpdateByFilterConfig) {
		c.Updates = updates
	}
}

// ApplyDeleteOptions parses delete options and returns a DeleteConfig.
// ApplyDeleteOptions 解析删除选项并返回 DeleteConfig。
func ApplyDeleteOptions(opts ...DeleteOption) *DeleteConfig {
	config := &DeleteConfig{}
	for _, opt := range opts {
		opt(config)
	}
	return config
}

// ApplyCountOptions parses count options and returns a CountConfig.
// ApplyCountOptions 解析计数选项并返回 CountConfig。
func ApplyCountOptions(opts ...CountOption) *CountConfig {
	config := &CountConfig{}
	for _, opt := range opts {
		opt(config)
	}
	return config
}

// ApplyUpdateByFilterOptions parses update by filter options and returns an UpdateByFilterConfig.
// ApplyUpdateByFilterOptions 解析按条件更新的选项并返回 UpdateByFilterConfig。
func ApplyUpdateByFilterOptions(opts ...UpdateByFilterOption) (*UpdateByFilterConfig, error) {
	config := &UpdateByFilterConfig{}
	for _, opt := range opts {
		opt(config)
	}

	// Validate: must have filter conditions
	// 校验：必须提供筛选条件。
	if len(config.DocumentIDs) == 0 && config.FilterCondition == nil {
		return nil, fmt.Errorf("update by filter: no filter conditions specified (document IDs or filter condition required)")
	}

	// Validate: must have updates
	// 校验：必须提供待更新字段。
	if len(config.Updates) == 0 {
		return nil, fmt.Errorf("update by filter: no updates specified")
	}

	return config, nil
}

// ApplyGetMetadataOptions parses get metadata options and returns a GetMetadataConfig.
// ApplyGetMetadataOptions 解析读取元数据的选项并返回 GetMetadataConfig。
func ApplyGetMetadataOptions(opts ...GetMetadataOption) (*GetMetadataConfig, error) {
	config := &GetMetadataConfig{
		Limit:  -1,
		Offset: -1,
	}
	for _, opt := range opts {
		opt(config)
	}

	if config.Limit == 0 {
		return nil, fmt.Errorf("get metadata limit should be greater than 0")
	}

	if config.Limit < 0 && config.Offset > 0 {
		return nil, fmt.Errorf("get metadata limit should be greater than 0 when offset is greater than 0")
	}

	if config.Limit > 0 && config.Offset < 0 {
		// reset offset to 0
		// 将偏移量重置为零。
		config.Offset = 0
	}

	return config, nil
}

// SearchQuery represents a vector similarity search query.
// SearchQuery 表示向量相似度检索请求。
type SearchQuery struct {
	// Query is the original text query for hybrid search capabilities.
	// Query 是供混合检索使用的原始文本查询。
	Query string `desc:"供混合检索使用的原始文本"`

	// Vector is the query embedding vector.
	// Vector 是查询的嵌入向量。
	Vector []float64 `desc:"查询的嵌入向量"`

	// Limit specifies the number of top results to return.
	// Limit 指定最多返回多少条排名靠前的结果。
	Limit int `desc:"最多返回的结果数"`

	// MinScore specifies the minimum similarity score threshold.
	// MinScore 指定最低相似度阈值。
	MinScore float64 `desc:"最低相似度阈值"`

	// Filter specifies additional filtering criteria.
	// Filter 指定附加筛选条件。
	Filter *SearchFilter `desc:"附加筛选条件"`

	// SearchMode specifies the search mode.
	// SearchMode 指定检索模式。
	SearchMode SearchMode `desc:"检索模式"`
}

// SearchMode specifies the search mode.
// SearchMode 表示检索模式。
type SearchMode = int

const (
	// SearchModeHybrid is the default search mode.
	// SearchModeHybrid 表示默认的混合检索模式。
	SearchModeHybrid SearchMode = iota
	// SearchModeVector is the vector search mode.
	// SearchModeVector 表示向量检索模式。
	SearchModeVector
	// SearchModeKeyword is the keyword search mode.
	// SearchModeKeyword 表示关键词检索模式。
	SearchModeKeyword
	// SearchModeFilter is the filter search mode.
	// SearchModeFilter 表示仅按条件筛选的模式。
	SearchModeFilter
)

// SearchFilter represents filtering criteria for vector search.
// SearchFilter 表示向量检索的筛选条件。
type SearchFilter struct {
	// IDs filters results to specific document IDs.
	// IDs 将结果限定为指定的文档 ID。
	IDs []string `desc:"可匹配的文档 ID"`
	// Metadata filters results by metadata key-value pairs.
	// Metadata 按元数据键值对筛选结果。
	Metadata map[string]any `desc:"用于筛选的元数据键值对"`

	// FilterCondition filters documents by universal filter conditions.
	// FilterCondition 使用通用过滤表达式筛选文档。
	FilterCondition *searchfilter.UniversalFilterCondition `desc:"筛选文档的通用过滤表达式"`
}

// SearchResult represents the result of a vector similarity search.
// SearchResult 表示向量相似度检索的结果。
type SearchResult struct {
	// Results contains the matching documents with their similarity scores.
	// Results 包含匹配文档及其相似度得分。
	Results []*ScoredDocument `desc:"匹配文档及其相似度得分"`
}

// ScoredDocument represents a document with its similarity score.
// ScoredDocument 表示带相似度得分的文档。
type ScoredDocument struct {
	// Document is the matched document.
	// Document 是命中的文档。
	Document *document.Document `desc:"命中的文档"`

	// Score is the similarity score (0.0 to 1.0, higher is more similar).
	// Score 是相似度得分，范围为 0.0 至 1.0，越高表示越相似。
	Score float64 `desc:"相似度得分，越高表示越相似"`
}

// DocumentMetadata represents a document metadata.
// DocumentMetadata 表示一条文档的元数据。
type DocumentMetadata struct {
	// Metadata is the document metadata.
	// Metadata 保存文档的元数据。
	Metadata map[string]any `desc:"文档的元数据"`
}
