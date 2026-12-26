// Package tcvector provides a vector store for tcvectordb.
// 提供腾讯云向量数据库存储实现。
package tcvector

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
	storage "github.com/aqcool/cool-agent-go/storage/tcvector"
	"github.com/tencent/vectordatabase-sdk-go/tcvdbtext/encoder"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
	tcdocument "github.com/tencent/vectordatabase-sdk-go/tcvectordb/api/document"
)

var _ vectorstore.VectorStore = (*VectorStore)(nil)

var (
	// errDocumentRequired is the error when document is required.
	// 缺少必填文档时的错误。
	errDocumentRequired = errors.New("tcvectordb document is required")
	// errDocumentIDRequired is the error when document ID is required.
	// 缺少必填文档标识时返回的错误。
	errDocumentIDRequired = errors.New("tcvectordb document ID is required")
	// errQueryRequired is the error when query is required.
	// 缺少必填查询时返回的错误。
	errQueryRequired = errors.New("tcvectordb query is required")
)

const (
	// Batch processing constants
	// 批处理常量。
	// Maximum records per batch when querying all metadata
	// 读取全部元数据时每批最多记录数。
	metadataBatchSize = 5000
)

// TCSparseEncoder encodes text into sparse vectors for keyword and hybrid search.
// 将文本编码为关键词和混合搜索所需的稀疏向量。
type TCSparseEncoder interface {
	// EncodeText encodes a single text into sparse vector format.
	// 将单段文本编码为稀疏向量。
	EncodeText(text string) ([]encoder.SparseVecItem, error)
	// EncodeQuery encodes a single query into sparse vector format.
	// 将单个查询编码为稀疏向量。
	EncodeQuery(query string) ([]encoder.SparseVecItem, error)
	// EncodeQueries encodes multiple queries into sparse vector format.
	// 将多个查询编码为稀疏向量。
	EncodeQueries(queries []string) ([][]encoder.SparseVecItem, error)
}

// VectorStore is the vector store for tcvectordb.
// 腾讯云向量数据库的向量存储。
type VectorStore struct {
	client          storage.ClientInterface                    `desc:"服务客户端"`
	option          options                                    `desc:"配置选项"`
	sparseEncoder   TCSparseEncoder                            `desc:"稀疏向量编码器"`
	filterConverter searchfilter.Converter[*tcvectordb.Filter] `desc:"过滤条件转换器"`
}

// New creates a new tcvectordb vector store.
// 创建腾讯云向量数据库存储。
func New(opts ...Option) (*VectorStore, error) {
	option := defaultOptions
	for _, opt := range opts {
		opt(&option)
	}

	builder := storage.GetClientBuilder()
	var builderOpts []storage.ClientBuilderOpt

	if option.instanceName != "" {
		// Priority 1: Instance Name
		// 第一优先级：实例名。
		var ok bool
		builderOpts, ok = storage.GetTcVectorInstance(option.instanceName)
		if !ok {
			return nil, fmt.Errorf("tcvectordb instance %s not found", option.instanceName)
		}
	} else if option.url != "" {
		// Priority 2: URL with username and password
		// 第二优先级：带用户名和密码的 URL。
		builderOpts = []storage.ClientBuilderOpt{
			storage.WithClientBuilderHTTPURL(option.url),
			storage.WithClientBuilderUserName(option.username),
			storage.WithClientBuilderKey(option.password),
		}
	}

	// Allow caller-provided extra options for custom client builders.
	// 允许调用方为自定义客户端构建器提供额外选项。
	if len(option.extraOptions) > 0 {
		builderOpts = append(builderOpts, storage.WithExtraOptions(option.extraOptions...))
	}

	c, err := builder(builderOpts...)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb create client failed: %w", err)
	}
	if err = initVectorDB(c, option); err != nil {
		return nil, err
	}

	var sparseEncoder TCSparseEncoder
	if option.enableTSVector {
		sparseEncoder = option.sparseEncoder
		if sparseEncoder == nil {
			sparseEncoder, err = encoder.NewBM25Encoder(&encoder.BM25EncoderParams{Bm25Language: option.language})
			if err != nil {
				return nil, fmt.Errorf("tcvectordb new bm25 encoder: %w", err)
			}
		}
	}

	return &VectorStore{
		client:          c,
		option:          option,
		sparseEncoder:   sparseEncoder,
		filterConverter: &tcVectorConverter{},
	}, nil
}

// isRemoteEmbeddingEnabled checks if remote embedding is enabled.
// Remote embedding is enabled when embeddingModel is set.
// 检查是否指定向量模型，已指定即启用远程向量化。
func (vs *VectorStore) isRemoteEmbeddingEnabled() bool {
	return vs.option.embeddingModel != ""
}

func initVectorDB(client storage.ClientInterface, options options) error {
	_, err := client.CreateDatabaseIfNotExists(context.Background(), options.database)
	if err != nil {
		return fmt.Errorf("tcvectordb create database: %w", err)
	}
	db := client.Database(options.database)
	if db == nil {
		return fmt.Errorf("tcvectordb database %s not found", options.database)
	}

	// Check collection exists.
	// 检查集合是否存在。
	exists, err := db.ExistsCollection(context.Background(), options.collection)
	if err != nil {
		return fmt.Errorf("tcvectordb check collection exists: %w", err)
	}
	if exists {
		return checkIndexes(db, options)
	}

	indexes := tcvectordb.Indexes{}
	indexes.FilterIndex = append(indexes.FilterIndex, tcvectordb.FilterIndex{
		FieldName: options.idFieldName,
		IndexType: tcvectordb.PRIMARY,
		FieldType: tcvectordb.String,
	})
	// add filter index for created_at
	// 为创建时间添加过滤索引。
	indexes.FilterIndex = append(indexes.FilterIndex, tcvectordb.FilterIndex{
		FieldName: options.createdAtFieldName,
		IndexType: tcvectordb.FILTER,
		FieldType: tcvectordb.Uint64,
	})

	indexes.FilterIndex = append(indexes.FilterIndex, tcvectordb.FilterIndex{
		FieldName: options.metadataFieldName,
		IndexType: tcvectordb.FILTER,
		FieldType: tcvectordb.Json,
	})

	// Add filter indexes for configured filterFields.
	// 为已配置的过滤字段添加过滤索引。
	indexes.FilterIndex = append(indexes.FilterIndex, options.filterIndexes...)
	indexes.VectorIndex = append(indexes.VectorIndex, tcvectordb.VectorIndex{
		FilterIndex: tcvectordb.FilterIndex{
			FieldName: options.embeddingFieldName,
			IndexType: tcvectordb.HNSW,
			FieldType: tcvectordb.Vector,
			ElemType:  tcvectordb.Double,
		},
		Dimension:  uint32(options.indexDimension),
		MetricType: tcvectordb.COSINE,
		Params: &tcvectordb.HNSWParam{
			M:              32,
			EfConstruction: 400,
		},
	})
	if options.enableTSVector {
		indexes.SparseVectorIndex = append(indexes.SparseVectorIndex, tcvectordb.SparseVectorIndex{
			FieldName:  options.sparseVectorFieldName,
			FieldType:  tcvectordb.SparseVector,
			IndexType:  tcvectordb.SPARSE_INVERTED,
			MetricType: tcvectordb.IP,
		})
	}

	// Prepare collection creation parameters
	// 准备集合创建参数。
	createParams := &tcvectordb.CreateCollectionParams{}

	// Configure remote embedding when model is specified
	// 指定模型时配置远程向量化。
	if options.embeddingModel != "" {
		createParams.Embedding = &tcvectordb.Embedding{
			Field:       options.contentFieldName,
			VectorField: options.embeddingFieldName,
			ModelName:   options.embeddingModel,
		}
	}

	// Configure filter index settings
	// 配置过滤索引设置。
	if options.filterAll {
		createParams.FilterIndexConfig = &tcvectordb.FilterIndexConfig{
			FilterAll: true,
		}
	}

	if _, err := db.CreateCollectionIfNotExists(
		context.Background(),
		options.collection,
		options.sharding,
		options.replicas,
		"cool-agent-go documents storage collection",
		indexes,
		createParams,
	); err != nil {
		return fmt.Errorf("tcvectordb create collection: %w", err)
	}

	return nil
}

func checkIndexes(db *tcvectordb.Database, option options) error {
	collection, err := db.DescribeCollection(context.Background(), option.collection)
	if err != nil {
		return fmt.Errorf("tcvectordb describe collection: %w", err)
	}
	if collection == nil {
		return fmt.Errorf("tcvectordb collection %s not found", option.collection)
	}
	if len(collection.Indexes.VectorIndex) == 0 {
		return fmt.Errorf("tcvectordb collection %s vector index not found, not cool-agent-go collection, you can adjust vector index by yourself", option.collection)
	}
	vectorIndexExist := false
	for _, index := range collection.Indexes.VectorIndex {
		if index.FieldName == option.embeddingFieldName {
			vectorIndexExist = true
		}
	}
	if !vectorIndexExist {
		return fmt.Errorf("tcvectordb collection %s vector index [%s] not found, not cool-agent-go collection, you can adjust vector index by yourself", option.collection, option.embeddingFieldName)
	}
	if option.enableTSVector {
		sparseVectorIndexExist := false
		for _, index := range collection.Indexes.SparseVectorIndex {
			if index.FieldName == option.sparseVectorFieldName {
				sparseVectorIndexExist = true
			}
		}
		if !sparseVectorIndexExist {
			return fmt.Errorf("tcvectordb collection %s sparse vector index [%s] not found, not cool-agent-go collection, you can adjust sparse vector index by yourself", option.collection, option.sparseVectorFieldName)
		}
	}

	// Skip filter index validation and creation when filterAll is enabled
	// 开启全字段过滤时跳过过滤索引校验和创建。
	if option.filterAll {
		log.Infof("tcvectordb collection %s has filterAll enabled, skipping filter index validation and creation", option.collection)
		// return nil
		// 返回空值。
	}

	existingFilterIndex := make(map[string]struct{})
	filterIndexToAdd := make([]tcvectordb.FilterIndex, 0)
	for _, index := range collection.Indexes.FilterIndex {
		existingFilterIndex[index.FieldName] = struct{}{}
	}
	for _, index := range option.filterIndexes {
		if _, exists := existingFilterIndex[index.FieldName]; exists {
			continue
		}
		filterIndexToAdd = append(filterIndexToAdd, index)
	}
	if len(filterIndexToAdd) == 0 {
		return nil
	}

	log.Infof("tcvectordb collection %s filter index need to add %v", option.collection, filterIndexToAdd)
	addIndexParam := &tcvectordb.AddIndexParams{
		FilterIndexs:     filterIndexToAdd,
		BuildExistedData: &[]bool{true}[0],
	}
	if err := collection.AddIndex(context.Background(), addIndexParam); err != nil {
		return fmt.Errorf("tcvectordb add indexes: %w", err)
	}
	log.Infof("tcvectordb collection %s add filter indexes success, filter indexes: %v", option.collection, filterIndexToAdd)
	return nil
}

// Add stores a document with its embedding vector.
// 存储文档及其向量。
func (vs *VectorStore) Add(ctx context.Context, doc *document.Document, embedding []float64) error {
	if doc == nil {
		return errDocumentRequired
	}
	if doc.ID == "" {
		return errDocumentIDRequired
	}

	if !vs.isRemoteEmbeddingEnabled() && len(embedding) != int(vs.option.indexDimension) {
		return fmt.Errorf("tcvectordb vector dimension mismatch, expected: %d, got: %d", vs.option.indexDimension, len(embedding))
	}

	now := time.Now().Unix()
	fields := map[string]tcvectordb.Field{
		vs.option.nameFieldName:      {Val: doc.Name},
		vs.option.contentFieldName:   {Val: doc.Content},
		vs.option.createdAtFieldName: {Val: now},
		vs.option.updatedAtFieldName: {Val: now},
		vs.option.metadataFieldName:  {Val: doc.Metadata},
	}

	// Extract filterField data from metadata and add as separate fields.
	// 从元数据提取过滤字段并作为独立字段添加。
	for _, filterField := range vs.option.filterFields {
		if value, exists := doc.Metadata[filterField]; exists {
			fields[filterField] = tcvectordb.Field{Val: value}
		}
	}

	tcDoc := tcvectordb.Document{
		Id:     doc.ID,
		Fields: fields,
	}

	// Only set vector when not using remote embedding
	// 仅在不使用远程向量化时设置向量。
	if !vs.isRemoteEmbeddingEnabled() {
		tcDoc.Vector = covertToVector32(embedding)
	}

	if vs.option.enableTSVector {
		sparseVector, err := vs.sparseEncoder.EncodeText(doc.Content)
		if err != nil {
			return fmt.Errorf("tcvectordb bm25 encode text: %w", err)
		}
		tcDoc.SparseVector = sparseVector
	}

	if _, err := vs.client.Upsert(
		ctx,
		vs.option.database,
		vs.option.collection,
		[]tcvectordb.Document{tcDoc},
	); err != nil {
		return fmt.Errorf("tcvectordb upsert document: %w", err)
	}
	return nil
}

// Get retrieves a document by ID along with its embedding.
// 按标识读取文档及向量。
func (vs *VectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	if id == "" {
		return nil, nil, errDocumentIDRequired
	}
	result, err := vs.client.Query(
		ctx,
		vs.option.database,
		vs.option.collection,
		[]string{id},
		&tcvectordb.QueryDocumentParams{
			RetrieveVector: true,
			Limit:          1,
		},
	)
	if err != nil {
		return nil, nil, fmt.Errorf("tcvectordb get document: %w", err)
	}
	if result.AffectedCount == 0 || len(result.Documents) == 0 {
		return nil, nil, fmt.Errorf("tcvectordb not found document id: %s", id)
	}
	if result.AffectedCount > 1 {
		return nil, nil, fmt.Errorf("tcvectordb get multiple documents, affected count: %d", result.AffectedCount)
	}

	tcDoc := result.Documents[0]
	doc, embedding, err := vs.docBuilder(tcDoc)
	if err != nil {
		return nil, nil, fmt.Errorf("tcvectordb covert to document: %w", err)
	}
	return doc, embedding, nil
}

// Update modifies an existing document and its embedding.
// 修改已有文档及其向量。
func (vs *VectorStore) Update(ctx context.Context, doc *document.Document, embedding []float64) error {
	if doc.ID == "" {
		return errDocumentIDRequired
	}

	// When remote embedding is enabled, embedding parameter can be empty
	// The server will compute the embedding from the content field
	// 启用远程向量化时向量参数可为空，服务端会根据内容字段计算。
	if !vs.isRemoteEmbeddingEnabled() {
		if len(embedding) != int(vs.option.indexDimension) {
			return fmt.Errorf("tcvectordb vector dimension mismatch, expected: %d, got: %d", vs.option.indexDimension, len(embedding))
		}
	}

	updateFields := map[string]tcvectordb.Field{}
	updateFields[vs.option.updatedAtFieldName] = tcvectordb.Field{Val: time.Now().Unix()}
	if len(doc.Name) > 0 {
		updateFields[vs.option.nameFieldName] = tcvectordb.Field{Val: doc.Name}
	}

	var sparseVector []encoder.SparseVecItem
	var err error
	if len(doc.Content) > 0 {
		updateFields[vs.option.contentFieldName] = tcvectordb.Field{Val: doc.Content}
		if vs.option.enableTSVector {
			sparseVector, err = vs.sparseEncoder.EncodeText(doc.Content)
			if err != nil {
				return fmt.Errorf("tcvectordb bm25 encode text: %w", err)
			}
		}
	}
	if len(doc.Metadata) > 0 {
		updateFields[vs.option.metadataFieldName] = tcvectordb.Field{Val: doc.Metadata}
		// Extract filterField data from metadata and update as separate fields.
		// 从元数据提取过滤字段并作为独立字段更新。
		for _, filterField := range vs.option.filterFields {
			if value, exists := doc.Metadata[filterField]; exists {
				updateFields[filterField] = tcvectordb.Field{Val: value}
			}
		}
	}

	updateParams := tcvectordb.UpdateDocumentParams{}
	updateParams.QueryIds = []string{doc.ID}
	updateParams.UpdateFields = updateFields

	// Only set vector when not using remote embedding
	// 仅在不使用远程向量化时设置向量。
	if !vs.isRemoteEmbeddingEnabled() {
		updateParams.UpdateVector = covertToVector32(embedding)
	}

	if len(sparseVector) > 0 {
		updateParams.UpdateSparseVec = sparseVector
	}

	result, err := vs.client.Update(ctx, vs.option.database, vs.option.collection, updateParams)
	if err != nil {
		return fmt.Errorf("tcvectordb update document: %w", err)
	}
	if result.AffectedCount == 0 {
		return fmt.Errorf("tcvectordb not found document, affected count: %d, id: %s", result.AffectedCount, doc.ID)
	}
	return nil
}

// Delete removes a document and its embedding.
// 删除文档及其向量。
func (vs *VectorStore) Delete(ctx context.Context, id string) error {
	if id == "" {
		return errDocumentIDRequired
	}
	if _, err := vs.client.Delete(
		ctx,
		vs.option.database,
		vs.option.collection,
		tcvectordb.DeleteDocumentParams{
			DocumentIds: []string{id},
			Limit:       1,
		},
	); err != nil {
		return fmt.Errorf("tcvectordb delete document: %w", err)
	}
	return nil
}

// Search performs similarity search and returns the most similar documents.
// Automatically chooses the appropriate search method based on query parameters.
// Tencent VectorDB not support hybrid search of structure filter and vector/sparse vector.
// 按查询参数自动选择搜索方法并返回最相似的文档；腾讯云向量数据库不支持结构化过滤与向量或稀疏向量的混合搜索。
func (vs *VectorStore) Search(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query == nil {
		return nil, errQueryRequired
	}
	if !vs.option.enableTSVector && (query.SearchMode == vectorstore.SearchModeKeyword || query.SearchMode == vectorstore.SearchModeHybrid) {
		log.InfofContext(ctx,
			"tcvectordb: keyword or hybrid search is not supported when enableTSVector "+
				"is disabled, use filter/vector search instead")
		if len(query.Vector) > 0 {
			return vs.searchByVector(ctx, query)
		}
		return vs.searchByFilter(ctx, query)
	}

	// Default is hybrid search.
	// 默认使用混合搜索。
	switch query.SearchMode {
	case vectorstore.SearchModeVector:
		return vs.searchByVector(ctx, query)
	case vectorstore.SearchModeKeyword:
		return vs.searchByKeyword(ctx, query)
	case vectorstore.SearchModeHybrid:
		return vs.searchByHybrid(ctx, query)
	case vectorstore.SearchModeFilter:
		return vs.searchByFilter(ctx, query)
	default:
		return nil, fmt.Errorf("tcvectordb: invalid search mode: %d", query.SearchMode)
	}
}

// searchByVector performs pure vector similarity search using dense embeddings.
// It routes to either local embedding search or remote embedding search based on configuration.
// 使用稠密向量执行纯相似度搜索，根据配置选择本地或远程向量化路径。
func (vs *VectorStore) searchByVector(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	hasVector := len(query.Vector) > 0
	hasText := query.Query != ""

	// Route to remote embedding search if enabled and only text is provided
	// 开启远程向量化且仅提供文本时使用远程搜索。
	if vs.isRemoteEmbeddingEnabled() && hasText && !hasVector {
		return vs.searchWithRemoteEmbedding(ctx, query)
	}

	// Otherwise use local embedding search
	// 其余情况使用本地向量搜索。
	return vs.searchWithLocalEmbedding(ctx, query)
}

// searchWithLocalEmbedding performs vector search using pre-computed local embeddings.
// 用本地预先计算的向量搜索。
func (vs *VectorStore) searchWithLocalEmbedding(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if len(query.Vector) == 0 {
		return nil, errors.New("tcvectordb: searching with a nil or empty vector is not supported")
	}
	if len(query.Vector) != int(vs.option.indexDimension) {
		return nil, fmt.Errorf("tcvectordb vector dimension mismatch, expected: %d, got: %d", vs.option.indexDimension, len(query.Vector))
	}

	cond, err := vs.getCondFromQuery(query.Filter)
	if err != nil {
		return nil, err
	}

	queryParams := tcvectordb.SearchDocumentParams{
		Filter:         cond,
		Limit:          int64(vs.getMaxResult(query.Limit)),
		RetrieveVector: true,
	}

	// Set minimum score threshold if specified.
	// 指定最低分时设置阈值。
	if query.MinScore > 0 {
		radius := float32(query.MinScore)
		queryParams.Radius = &radius
	}

	vector32 := covertToVector32(query.Vector)
	searchResult, err := vs.client.Search(
		ctx,
		vs.option.database,
		vs.option.collection,
		[][]float32{vector32},
		&queryParams,
	)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb vector search: %w", err)
	}

	return vs.convertSearchResult(vectorstore.SearchModeVector, searchResult)
}

// searchWithRemoteEmbedding performs vector search using remote embedding computation.
// The text will be sent to tcvectordb server for embedding.
// 将文本发送至向量数据库服务端计算向量并搜索。
func (vs *VectorStore) searchWithRemoteEmbedding(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query.Query == "" {
		return nil, errors.New("tcvectordb: query text is required for remote embedding search")
	}

	cond, err := vs.getCondFromQuery(query.Filter)
	if err != nil {
		return nil, err
	}

	queryParams := tcvectordb.SearchDocumentParams{
		Filter:         cond,
		Limit:          int64(vs.getMaxResult(query.Limit)),
		RetrieveVector: true,
	}

	// Set minimum score threshold if specified.
	// 指定最低分时设置阈值。
	if query.MinScore > 0 {
		radius := float32(query.MinScore)
		queryParams.Radius = &radius
	}

	// Use SearchByText API which sends text to server for embedding
	// 使用文本搜索接口将文本发送至服务端计算向量。
	textMap := map[string][]string{
		vs.option.contentFieldName: {query.Query},
	}

	searchResult, err := vs.client.SearchByText(
		ctx,
		vs.option.database,
		vs.option.collection,
		textMap,
		&queryParams,
	)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb remote embedding search: %w", err)
	}

	return vs.convertSearchResult(vectorstore.SearchModeVector, searchResult)
}

// keywordSearch performs pure keyword search using BM25 sparse vectors.
// 使用 BM25 稀疏向量执行纯关键词搜索。
func (vs *VectorStore) searchByKeyword(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query.Query == "" {
		return nil, errors.New("tcvectordb keyword is required for keyword search")
	}
	if !vs.option.enableTSVector {
		return nil, errors.New("tcvectordb: keyword search requires enableTSVector to be enabled")
	}
	cond, err := vs.getCondFromQuery(query.Filter)
	if err != nil {
		return nil, err
	}

	querySparseVector, err := vs.sparseEncoder.EncodeQueries([]string{query.Query})
	if err != nil {
		return nil, fmt.Errorf("tcvectordb encode query text: %w", err)
	}
	limit := vs.getMaxResult(query.Limit)
	queryParams := tcvectordb.FullTextSearchParams{
		Filter:         cond,
		Limit:          &limit,
		RetrieveVector: true,
		Match: &tcvectordb.FullTextSearchMatchOption{
			FieldName: vs.option.sparseVectorFieldName,
			Data:      querySparseVector,
		},
	}

	searchResult, err := vs.client.FullTextSearch(
		ctx,
		vs.option.database,
		vs.option.collection,
		queryParams,
	)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb keyword search: %w", err)
	}

	return vs.convertSearchResult(vectorstore.SearchModeKeyword, searchResult)
}

// searchByHybrid performs hybrid search combining dense vector similarity and BM25 keyword matching.
// It routes to either local embedding hybrid search or remote embedding hybrid search based on configuration.
// 结合稠密向量相似度和 BM25 关键词匹配，按配置选择本地或远程向量化混合搜索。
func (vs *VectorStore) searchByHybrid(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	hasVector := len(query.Vector) > 0
	hasText := query.Query != ""

	// Route to remote embedding hybrid search if enabled and only text is provided
	// 开启远程向量化且仅提供文本时使用远程混合搜索。
	if vs.isRemoteEmbeddingEnabled() && hasText && !hasVector {
		return vs.hybridSearchWithRemoteEmbedding(ctx, query)
	}

	// Otherwise use local embedding hybrid search
	// 其余情况使用本地向量混合搜索。
	return vs.hybridSearchWithLocalEmbedding(ctx, query)
}

// hybridSearchWithLocalEmbedding performs hybrid search using pre-computed local embeddings.
// 使用本地预先计算的向量执行混合搜索。
func (vs *VectorStore) hybridSearchWithLocalEmbedding(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if len(query.Vector) == 0 {
		return nil, errors.New("tcvectordb vector is required for hybrid search")
	}
	if !vs.option.enableTSVector {
		return nil, errors.New("tcvectordb: hybrid search requires enableTSVector to be enabled")
	}

	vectorWeight := vs.option.vectorWeight
	textWeight := vs.option.textWeight
	if query.Query == "" {
		vectorWeight = 1.0
		textWeight = 0.0
	}

	cond, err := vs.getCondFromQuery(query.Filter)
	if err != nil {
		return nil, err
	}

	// Encode the query text using BM25 for sparse vector.
	// 用 BM25 将查询文本编码为稀疏向量。
	querySparseVector, err := vs.sparseEncoder.EncodeQuery(query.Query)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb encode query text: %w", err)
	}

	limit := vs.getMaxResult(query.Limit)
	queryParams := tcvectordb.HybridSearchDocumentParams{
		Limit:          &limit,
		RetrieveVector: true,
		AnnParams: []*tcvectordb.AnnParam{
			{
				FieldName: vs.option.embeddingFieldName,
				Data:      covertToVector32(query.Vector),
			},
		},
		Match: []*tcvectordb.MatchOption{
			{
				FieldName: vs.option.sparseVectorFieldName,
				Data:      querySparseVector,
			},
		},
		Filter: cond,
		// Use weighted rerank
		// 使用加权重排。
		Rerank: &tcvectordb.RerankOption{
			Method:    tcvectordb.RerankWeighted,
			FieldList: []string{vs.option.embeddingFieldName, vs.option.sparseVectorFieldName},
			Weight:    []float32{float32(vectorWeight), float32(textWeight)},
		},
	}
	searchResult, err := vs.client.HybridSearch(
		ctx,
		vs.option.database,
		vs.option.collection,
		queryParams,
	)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb hybrid search: %w", err)
	}

	return vs.convertSearchResult(vectorstore.SearchModeHybrid, searchResult)
}

// hybridSearchWithRemoteEmbedding performs hybrid search using remote embedding for dense vector
// and local BM25 encoding for sparse vector.
// 稠密向量由远程生成，稀疏向量由本地 BM25 编码，结合两者执行混合搜索。
func (vs *VectorStore) hybridSearchWithRemoteEmbedding(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query.Query == "" {
		return nil, errors.New("tcvectordb: query text is required for hybrid search with remote embedding")
	}
	if !vs.option.enableTSVector {
		return nil, errors.New("tcvectordb: hybrid search with remote embedding requires enableTSVector to be enabled for BM25 sparse vector encoding")
	}

	vectorWeight := vs.option.vectorWeight
	textWeight := vs.option.textWeight

	cond, err := vs.getCondFromQuery(query.Filter)
	if err != nil {
		return nil, err
	}

	// Encode the query text using BM25 for sparse vector.
	// 用 BM25 将查询文本编码为稀疏向量。
	querySparseVector, err := vs.sparseEncoder.EncodeQuery(query.Query)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb encode query text: %w", err)
	}

	limit := vs.getMaxResult(query.Limit)
	queryParams := tcvectordb.HybridSearchDocumentParams{
		Limit:          &limit,
		RetrieveVector: true,
		AnnParams: []*tcvectordb.AnnParam{
			{
				FieldName: vs.option.contentFieldName,
				// Send text for remote embedding
				// 发送文本以进行远程向量化。
				Data: query.Query,
			},
		},
		Match: []*tcvectordb.MatchOption{
			{
				FieldName: vs.option.sparseVectorFieldName,
				Data:      querySparseVector,
			},
		},
		Filter: cond,
		// Use weighted rerank
		// 使用加权重排。
		Rerank: &tcvectordb.RerankOption{
			Method:    tcvectordb.RerankWeighted,
			FieldList: []string{vs.option.embeddingFieldName, vs.option.sparseVectorFieldName},
			Weight:    []float32{float32(vectorWeight), float32(textWeight)},
		},
	}

	searchResult, err := vs.client.HybridSearch(
		ctx,
		vs.option.database,
		vs.option.collection,
		queryParams,
	)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb hybrid search with remote embedding: %w", err)
	}

	return vs.convertSearchResult(vectorstore.SearchModeHybrid, searchResult)
}

// filterSearch performs filter-only search when no vector or keyword is provided.
// 未提供向量和关键词时仅按过滤条件搜索。
func (vs *VectorStore) searchByFilter(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query.Filter == nil {
		return &vectorstore.SearchResult{Results: make([]*vectorstore.ScoredDocument, 0)}, nil
	}
	var cond *tcvectordb.Filter
	cond, err := vs.getCondFromQuery(query.Filter)
	if err != nil {
		return nil, err
	}
	queryParams := tcvectordb.QueryDocumentParams{
		Filter:         cond,
		Limit:          int64(vs.getMaxResult(query.Limit)),
		RetrieveVector: true,
	}
	result, err := vs.client.Query(
		ctx,
		vs.option.database,
		vs.option.collection,
		nil,
		&queryParams,
	)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb filter search: %w", err)
	}
	return vs.convertQueryResult(result)
}

// DeleteByFilter deletes documents from the vector store based on filter conditions.
// 根据过滤条件从向量存储删除文档。
func (vs *VectorStore) DeleteByFilter(ctx context.Context, opts ...vectorstore.DeleteOption) error {
	options := vectorstore.ApplyDeleteOptions(opts...)

	if err := vs.validateDeleteOptions(options); err != nil {
		return err
	}

	if options.DeleteAll {
		return vs.deleteAll(ctx)
	}

	return vs.deleteByFilter(ctx, options)
}

func (vs *VectorStore) validateDeleteOptions(options *vectorstore.DeleteConfig) error {
	if options.DeleteAll && (len(options.DocumentIDs) > 0 || len(options.Filter) > 0) {
		return fmt.Errorf("tcvectordb delete all documents, but document ids or filter are provided")
	}
	if !options.DeleteAll && len(options.DocumentIDs) == 0 && len(options.Filter) == 0 {
		return fmt.Errorf("tcvectordb delete by filter: no filter conditions specified")
	}
	return nil
}

func (vs *VectorStore) deleteAll(ctx context.Context) error {
	db := vs.client.Database(vs.option.database)
	if _, err := db.TruncateCollection(ctx, vs.option.collection); err != nil {
		return fmt.Errorf("tcvectordb truncate collection: %w", err)
	}
	return nil
}

func (vs *VectorStore) deleteByFilter(ctx context.Context, options *vectorstore.DeleteConfig) error {
	cond, err := vs.getCondFromQuery(&vectorstore.SearchFilter{Metadata: options.Filter})
	if err != nil {
		return fmt.Errorf("tcvectordb delete documents by filter: %w", err)
	}
	deleteParams := tcvectordb.DeleteDocumentParams{
		DocumentIds: options.DocumentIDs,
		Filter:      cond,
	}

	if _, err := vs.client.Delete(ctx, vs.option.database, vs.option.collection, deleteParams); err != nil {
		return fmt.Errorf("tcvectordb delete documents by filter: %w", err)
	}
	return nil
}

// UpdateByFilter updates documents matching the filter with the specified field values.
// Note: This method is not supported in tcvector implementation.
// 按条件更新指定字段，腾讯云向量存储暂不支持。
func (vs *VectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	return 0, errors.New("tcvectordb: UpdateByFilter is not supported")
}

// Count counts the number of documents in the vector store.
// 统计向量存储中的文档数。
func (vs *VectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	options := vectorstore.ApplyCountOptions(opts...)
	cond, err := vs.getCondFromQuery(&vectorstore.SearchFilter{Metadata: options.Filter})
	if err != nil {
		return 0, fmt.Errorf("tcvectordb count documents: %w", err)
	}
	countParams := tcvectordb.CountDocumentParams{
		CountFilter: cond,
	}

	countResult, err := vs.client.Count(ctx, vs.option.database, vs.option.collection, countParams)
	if err != nil {
		return 0, fmt.Errorf("tcvectordb count documents: %w", err)
	}
	result := int(countResult.Count)
	return result, nil
}

// GetMetadata retrieves metadata from the vector store with pagination support.
// If limit < 0, retrieves all metadata in batches ordered by created_at.
// 分页获取元数据，限制为负时按创建时间排序并分批读取全部记录。
func (vs *VectorStore) GetMetadata(
	ctx context.Context,
	opts ...vectorstore.GetMetadataOption,
) (map[string]vectorstore.DocumentMetadata, error) {
	options, err := vectorstore.ApplyGetMetadataOptions(opts...)
	if err != nil {
		return nil, err
	}

	if options.Limit < 0 && options.Offset < 0 {
		return vs.getAllMetadata(ctx, options)
	}

	return vs.queryMetadataBatch(ctx, options.Limit, options.Offset, options.IDs, options.Filter)
}

func (vs *VectorStore) getAllMetadata(ctx context.Context, options *vectorstore.GetMetadataConfig) (map[string]vectorstore.DocumentMetadata, error) {
	result := make(map[string]vectorstore.DocumentMetadata)

	for offset := 0; ; offset += metadataBatchSize {
		batch, err := vs.queryMetadataBatch(ctx, metadataBatchSize, offset, options.IDs, options.Filter)
		if err != nil {
			return nil, err
		}

		for docID, metadata := range batch {
			result[docID] = metadata
		}

		if len(batch) < metadataBatchSize {
			break
		}
	}

	return result, nil
}

// queryMetadataBatch executes a single metadata query with the given limit and offset
// 按指定数量和偏移量执行一次元数据查询。
func (vs *VectorStore) queryMetadataBatch(
	ctx context.Context,
	limit,
	offset int,
	ids []string,
	filter map[string]any,
) (map[string]vectorstore.DocumentMetadata, error) {
	cond, err := vs.getCondFromQuery(&vectorstore.SearchFilter{IDs: ids, Metadata: filter})
	if err != nil {
		return nil, fmt.Errorf("tcvectordb get metadata batch: %w", err)
	}
	QueryDocumentParams := tcvectordb.QueryDocumentParams{
		Offset: int64(offset),
		Limit:  int64(limit),
		Filter: cond,
		Sort: []tcdocument.SortRule{
			{
				FieldName: vs.option.createdAtFieldName,
				Direction: "asc",
			},
		},
	}

	queryResult, err := vs.client.Query(ctx, vs.option.database, vs.option.collection, nil, &QueryDocumentParams)
	if err != nil {
		return nil, fmt.Errorf("tcvectordb get metadata batch: %w", err)
	}

	result := make(map[string]vectorstore.DocumentMetadata)
	for _, tcDoc := range queryResult.Documents {
		doc, _, err := vs.docBuilder(tcDoc)
		if err != nil {
			log.WarnfContext(ctx, "tcvectordb get metadata batch: %v", err)
			continue
		}
		if doc == nil || len(doc.Metadata) == 0 {
			continue
		}
		result[tcDoc.Id] = vectorstore.DocumentMetadata{
			Metadata: doc.Metadata,
		}
	}

	return result, nil
}

// Close closes the vector store connection.
// 关闭向量存储连接。
func (vs *VectorStore) Close() error {
	vs.client.Close()
	return nil
}

// convertSearchResult converts tcvectordb search result to vectorstore result.
// 将腾讯云向量数据库搜索结果转为通用向量存储结果。
func (vs *VectorStore) convertSearchResult(
	searchMode vectorstore.SearchMode,
	searchResult *tcvectordb.SearchDocumentResult,
) (*vectorstore.SearchResult, error) {
	if len(searchResult.Documents) == 0 {
		return &vectorstore.SearchResult{
			Results: make([]*vectorstore.ScoredDocument, 0),
		}, nil
	}

	if len(searchResult.Documents) > 1 {
		return nil, fmt.Errorf(
			"tcvectordb search returned multiple document lists, expected 1, got: %d",
			len(searchResult.Documents),
		)
	}

	result := &vectorstore.SearchResult{
		Results: make([]*vectorstore.ScoredDocument, 0, len(searchResult.Documents[0])),
	}

	for _, tcDoc := range searchResult.Documents[0] {
		log.Debugf("tcvectordb search result: score %v id %v searchMode %v", tcDoc.Score, tcDoc.Id, searchMode)
		doc, _, err := vs.docBuilder(tcDoc)
		if err != nil {
			log.Errorf("tcvectordb convert to document: %w", err)
			continue
		}
		if doc == nil {
			continue
		}
		result.Results = append(result.Results, &vectorstore.ScoredDocument{
			Document: doc,
			Score:    float64(tcDoc.Score),
		})
	}

	return result, nil
}

// convertQueryResult converts tcvectordb query result to vectorstore result.
// 将腾讯云向量数据库查询结果转为通用向量存储结果。
func (vs *VectorStore) convertQueryResult(queryResult *tcvectordb.QueryDocumentResult) (*vectorstore.SearchResult, error) {
	result := &vectorstore.SearchResult{
		Results: make([]*vectorstore.ScoredDocument, 0, len(queryResult.Documents)),
	}

	for _, tcDoc := range queryResult.Documents {
		doc, _, err := vs.docBuilder(tcDoc)
		if err != nil {
			log.Errorf("tcvectordb convert to document: %w", err)
			continue
		}
		if doc == nil {
			continue
		}
		// For query results, we assign a default score of 1.0.
		// 为查询结果分配默认分数 1.0。
		result.Results = append(result.Results, &vectorstore.ScoredDocument{
			Document: doc,
			Score:    1.0,
		})
	}

	return result, nil
}

func (vs *VectorStore) getMaxResult(maxResults int) int {
	if maxResults <= 0 {
		return vs.option.maxResults
	}
	return maxResults
}

// covertToVector32 converts float64 slice to float32 slice.
// 将双精度切片转换为单精度切片。
func covertToVector32(embedding []float64) []float32 {
	vector32 := make([]float32, len(embedding))
	for i, v := range embedding {
		vector32[i] = float32(v)
	}
	return vector32
}

// getFilterFieldName returns the appropriate field name for filtering.
// Fields in filterFields use dedicated index, others use JSON index path.
// 返回过滤所用字段名，已配置的过滤字段使用专用索引，其余使用 JSON 索引路径。
func (vs *VectorStore) getFilterFieldName(field string) string {
	for _, filterField := range vs.option.filterFields {
		if filterField == field {
			return field
		}
	}
	return fmt.Sprintf("%s.%s", vs.option.metadataFieldName, field)
}

// getCondFromQuery converts filter to tcvectordb filter.
// 将查询过滤器转为腾讯云向量数据库过滤器。
func (vs *VectorStore) getCondFromQuery(searchFilter *vectorstore.SearchFilter) (*tcvectordb.Filter, error) {
	if searchFilter == nil {
		return nil, nil
	}
	var filters []*searchfilter.UniversalFilterCondition
	for k, v := range searchFilter.Metadata {
		filters = append(filters, &searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorEqual,
			Field:    vs.getFilterFieldName(k),
			Value:    v,
		})
	}
	if len(searchFilter.IDs) > 0 {
		filters = append(filters, &searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorIn,
			Field:    vs.option.idFieldName,
			Value:    searchFilter.IDs,
		})
	}
	if searchFilter.FilterCondition != nil {
		filters = append(filters, searchFilter.FilterCondition)
	}

	if len(filters) == 0 {
		return nil, nil
	}

	cond, err := vs.filterConverter.Convert(&searchfilter.UniversalFilterCondition{
		Operator: searchfilter.OperatorAnd,
		Value:    filters,
	})
	if err != nil {
		log.Warnf("tcvectordb build filter query failed: %v", err)
		return nil, err
	}
	return cond, nil
}

// docBuilder converts tcvectordb document to document.Document.
// 将数据库文档转为通用文档。
func (vs *VectorStore) docBuilder(tcDoc tcvectordb.Document) (*document.Document, []float64, error) {
	if vs.option.docBuilder != nil {
		return vs.option.docBuilder(tcDoc)
	}
	doc := &document.Document{
		ID: tcDoc.Id,
	}
	if field, ok := tcDoc.Fields[vs.option.nameFieldName]; ok {
		doc.Name = field.String()
	}
	if field, ok := tcDoc.Fields[vs.option.contentFieldName]; ok {
		doc.Content = field.String()
	}
	if field, ok := tcDoc.Fields[vs.option.createdAtFieldName]; ok {
		u := min(field.Uint64(), uint64(math.MaxInt64))
		//nolint:gosec // u is not overflowed and the conversion is safe. 已限制数值范围，转换不会溢出。
		doc.CreatedAt = time.Unix(int64(u), 0)
	}
	if field, ok := tcDoc.Fields[vs.option.updatedAtFieldName]; ok {
		u := min(field.Uint64(), uint64(math.MaxInt64))
		//nolint:gosec // u is not overflowed and the conversion is safe. 已限制数值范围，转换不会溢出。
		doc.UpdatedAt = time.Unix(int64(u), 0)
	}
	if field, ok := tcDoc.Fields[vs.option.metadataFieldName]; ok {
		if metadata, ok := field.Val.(map[string]any); ok {
			doc.Metadata = metadata
		}
	}

	embedding := make([]float64, len(tcDoc.Vector))
	for i, v := range tcDoc.Vector {
		embedding[i] = float64(v)
	}
	return doc, embedding, nil
}
