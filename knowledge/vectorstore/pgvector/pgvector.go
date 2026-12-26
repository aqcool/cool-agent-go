// Package pgvector provides a PostgreSQL pgvector-based implementation of the VectorStore interface.
// 提供基于 PostgreSQL 和 pgvector 的向量存储实现。
package pgvector

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/storage/postgres"
	"github.com/pgvector/pgvector-go"
)

var _ vectorstore.VectorStore = (*VectorStore)(nil)

var (
	// errDocumentRequired is the error when document is nil.
	// 文档为 nil 时返回的错误。
	errDocumentRequired = errors.New("pgvector document is required")
	// errDocumentIDRequired is the error when document ID is required.
	// 缺少必填文档标识时返回的错误。
	errDocumentIDRequired = errors.New("pgvector document ID is required")
	// errIDRequired is the error when ID is required.
	// 缺少必填标识时返回的错误。
	errIDRequired = errors.New("pgvector id is required")
)

const (
	// Batch processing constants
	// 批处理常量。
	// Maximum records per batch when querying all metadata
	// 读取全部元数据时每批最多记录数。
	metadataBatchSize = 5000
)

// SQL templates for better maintainability and safety.
// 使用 SQL 模板提高可维护性和安全性。
const (
	sqlCreateTable = `
		CREATE TABLE IF NOT EXISTS %s (
			%s TEXT PRIMARY KEY,            -- Unique document identifier, supports arbitrary length strings
			%s VARCHAR(255),                -- Document name for display and search
			%s TEXT,                        -- Main document content with unlimited length
			%s vector(%d),                  -- Vector embedding for similarity search
			%s JSONB,                       -- Metadata supporting complex structured data and indexing
			%s BIGINT,                      -- Creation timestamp (Unix timestamp)
			%s BIGINT                       -- Update timestamp (Unix timestamp)
		)`

	sqlCreateIndexHNSW = `
		CREATE INDEX IF NOT EXISTS %s_embedding_idx ON %s USING hnsw (%s vector_cosine_ops) WITH (m = %d, ef_construction = %d)`

	sqlCreateIndexIVFFlat = `
		CREATE INDEX IF NOT EXISTS %s_embedding_idx ON %s USING ivfflat (%s vector_cosine_ops) WITH (lists = %d)`

	sqlCreateTextIndex = `
		CREATE INDEX IF NOT EXISTS %s_content_fts_idx ON %s USING gin (to_tsvector('%s', %s))`

	sqlUpsertDocument = `
		INSERT INTO %s (%s, %s, %s, %s, %s, %s, %s)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (%s) DO UPDATE SET
			%s = EXCLUDED.%s,
			%s = EXCLUDED.%s,
			%s = EXCLUDED.%s,
			%s = EXCLUDED.%s,
			%s = EXCLUDED.%s`

	sqlSelectDocument = `SELECT *, 0.0 as vector_score, 0.0 as text_score, 0.0 as score FROM %s WHERE %s = $1 LIMIT 1`

	sqlDeleteDocument = `DELETE FROM %s WHERE %s = $1`

	sqlTruncateTable = `TRUNCATE TABLE %s`
)

// VectorStore is the vector store for pgvector.
// 基于 pgvector 的向量存储。
type VectorStore struct {
	client          postgres.Client                            `desc:"服务客户端"`
	option          options                                    `desc:"配置选项"`
	filterConverter searchfilter.Converter[*condConvertResult] `desc:"过滤条件转换器"`
}

// New creates a new pgvector vector store.
// 创建 pgvector 向量存储。
func New(opts ...Option) (*VectorStore, error) {
	option := defaultOptions
	for _, opt := range opts {
		opt(&option)
	}

	builder := postgres.GetClientBuilder()
	var builderOpts []postgres.ClientBuilderOpt

	if option.instanceName != "" {
		// Priority 1: Instance Name
		// 第一优先级：实例名。
		var ok bool
		builderOpts, ok = postgres.GetPostgresInstance(option.instanceName)
		if !ok {
			return nil, fmt.Errorf("postgres instance %s not found", option.instanceName)
		}
	} else if option.dsn != "" {
		// Priority 2: DSN
		// 第二优先级：连接串。
		builderOpts = []postgres.ClientBuilderOpt{
			postgres.WithClientConnString(option.dsn),
		}
	} else if option.host != "" {
		// Priority 3: Custom Configuration (Host is checked as sufficient condition)
		// 第三优先级：自定义配置，提供主机即满足条件。
		encodedUser := url.QueryEscape(option.user)
		encodedPassword := url.QueryEscape(option.password)
		connStr := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=%s",
			encodedUser, encodedPassword, option.host, option.port, option.database, option.sslMode)

		builderOpts = []postgres.ClientBuilderOpt{
			postgres.WithClientConnString(connStr),
		}
	}

	if len(option.extraOptions) > 0 {
		builderOpts = append(builderOpts, postgres.WithExtraOptions(option.extraOptions...))
	}

	client, err := builder(context.Background(), builderOpts...)
	if err != nil {
		return nil, fmt.Errorf("create postgres client failed: %w", err)
	}

	vs := &VectorStore{
		client: client,
		option: option,
	}

	if err := vs.initDB(context.Background()); err != nil {
		// Close client on initialization failure to prevent resource leak
		// 初始化失败时关闭客户端以防资源泄漏。
		_ = client.Close()
		return nil, err
	}

	return vs, nil
}

func (vs *VectorStore) initDB(ctx context.Context) error {
	// Enable pgvector extension.
	// 启用 pgvector 扩展。
	_, err := vs.client.ExecContext(ctx, "CREATE EXTENSION IF NOT EXISTS vector")
	if err != nil {
		return fmt.Errorf("pgvector enable extension: %w", err)
	}

	// Create table if not exists with detailed column comments.
	// 表不存在时创建并添加详细列注释。
	createTableSQL := fmt.Sprintf(sqlCreateTable, vs.option.table,
		vs.option.idFieldName,
		vs.option.nameFieldName,
		vs.option.contentFieldName,
		vs.option.embeddingFieldName, vs.option.indexDimension,
		vs.option.metadataFieldName,
		vs.option.createdAtFieldName,
		vs.option.updatedAtFieldName,
	)
	_, err = vs.client.ExecContext(ctx, createTableSQL)
	if err != nil {
		return fmt.Errorf("pgvector create table: %w", err)
	}

	// Create vector index based on configured type
	// 按配置的类型创建向量索引。
	if err := vs.createVectorIndex(ctx); err != nil {
		return err
	}

	// If tsvector is enabled, create GIN index for full-text search on content.
	// 启用文本搜索向量时，为内容创建全文检索 GIN 索引。
	if vs.option.enableTSVector {
		textIndexSQL := fmt.Sprintf(sqlCreateTextIndex, vs.option.table, vs.option.table, vs.option.language, vs.option.contentFieldName)
		_, err = vs.client.ExecContext(ctx, textIndexSQL)
		if err != nil {
			return fmt.Errorf("pgvector create text search index: %w", err)
		}
	}

	converter, err := newFilterConverter(ctx, vs.client, vs.option.metadataFieldName)
	if err != nil {
		return err
	}
	vs.filterConverter = converter
	return nil
}

// createVectorIndex creates the appropriate vector index based on configuration.
// 根据配置创建相应的向量索引。
func (vs *VectorStore) createVectorIndex(ctx context.Context) error {
	var indexSQL string

	switch vs.option.vectorIndexType {
	case VectorIndexHNSW:
		// Create HNSW index for fast approximate nearest neighbor search
		// Using cosine distance operator for semantic similarity
		// 创建快速近似近邻搜索用的 HNSW 索引，以余弦距离衡量语义相似度。
		m := defaultHNSWM
		efConstruction := defaultHNSWEfConstruction
		if vs.option.hnswParams != nil {
			if vs.option.hnswParams.M > 0 {
				m = vs.option.hnswParams.M
			}
			if vs.option.hnswParams.EfConstruction > 0 {
				efConstruction = vs.option.hnswParams.EfConstruction
			}
		}
		indexSQL = fmt.Sprintf(sqlCreateIndexHNSW,
			vs.option.table,
			vs.option.table,
			vs.option.embeddingFieldName,
			m,
			efConstruction,
		)
	case VectorIndexIVFFlat:
		// Create IVFFlat index for memory-efficient approximate search
		// Using cosine distance operator for semantic similarity
		// 创建节省内存的 IVFFlat 近似搜索索引，以余弦距离衡量语义相似度。
		lists := defaultIVFFlatLists
		if vs.option.ivfflatParams != nil && vs.option.ivfflatParams.Lists > 0 {
			lists = vs.option.ivfflatParams.Lists
		}
		indexSQL = fmt.Sprintf(sqlCreateIndexIVFFlat,
			vs.option.table,
			vs.option.table,
			vs.option.embeddingFieldName,
			lists,
		)
	default:
		return fmt.Errorf("pgvector unsupported vector index type: %s", vs.option.vectorIndexType)
	}

	_, err := vs.client.ExecContext(ctx, indexSQL)
	if err != nil {
		return fmt.Errorf("pgvector create vector index (%s): %w", vs.option.vectorIndexType, err)
	}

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
	if len(embedding) == 0 {
		return fmt.Errorf("pgvector embedding is required for %s", doc.ID)
	}

	upsertSQL := buildUpsertSQL(vs.option)
	now := time.Now().Unix()
	vector := pgvector.NewVector(convertToFloat32Vector(embedding))
	metadataJSON := mapToJSON(doc.Metadata)

	_, err := vs.client.ExecContext(ctx, upsertSQL, doc.ID, doc.Name, doc.Content, vector, metadataJSON, now, now)
	if err != nil {
		return fmt.Errorf("pgvector insert document: %w", err)
	}

	return nil
}

// Get retrieves a document by ID along with its embedding.
// 按标识读取文档及向量。
func (vs *VectorStore) Get(ctx context.Context, id string) (*document.Document, []float64, error) {
	if id == "" {
		return nil, nil, errIDRequired
	}

	querySQL := fmt.Sprintf(sqlSelectDocument, vs.option.table, vs.option.idFieldName)

	var scoredDoc *vectorstore.ScoredDocument
	var embedding []float64
	var found bool

	err := vs.client.Query(ctx, func(rows *sql.Rows) error {
		if !rows.Next() {
			return nil
		}
		found = true

		var err error
		scoredDoc, embedding, err = vs.option.docBuilder(rows)
		if err != nil {
			return fmt.Errorf("build document: %w", err)
		}
		return nil
	}, querySQL, id)

	if err != nil {
		return nil, nil, fmt.Errorf("pgvector get document: %w", err)
	}

	if !found || scoredDoc == nil || scoredDoc.Document == nil {
		return nil, nil, fmt.Errorf("pgvector get document: not found")
	}

	return scoredDoc.Document, embedding, nil
}

// Update modifies an existing document.
// 修改已有文档。
func (vs *VectorStore) Update(ctx context.Context, doc *document.Document, embedding []float64) error {
	if doc == nil {
		return errDocumentRequired
	}
	if doc.ID == "" {
		return errDocumentIDRequired
	}

	// Build update using updateBuilder.
	// 使用更新构建器生成更新语句。
	ub := newUpdateBuilder(vs.option, doc.ID)

	if doc.Name != "" {
		ub.addField(vs.option.nameFieldName, doc.Name)
	}

	if doc.Content != "" {
		ub.addField(vs.option.contentFieldName, doc.Content)
	}

	if len(embedding) > 0 {
		ub.addField(vs.option.embeddingFieldName, pgvector.NewVector(convertToFloat32Vector(embedding)))
	}

	if len(doc.Metadata) > 0 {
		ub.addField(vs.option.metadataFieldName, mapToJSON(doc.Metadata))
	}

	updateSQL, args := ub.build()
	result, err := vs.client.ExecContext(ctx, updateSQL, args...)
	if err != nil {
		return fmt.Errorf("pgvector update document: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("pgvector get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("pgvector document not updated: %s", doc.ID)
	}
	return nil
}

// Delete removes a document and its embedding.
// 删除文档及其向量。
func (vs *VectorStore) Delete(ctx context.Context, id string) error {
	if id == "" {
		return errIDRequired
	}

	deleteSQL := fmt.Sprintf(sqlDeleteDocument, vs.option.table, vs.option.idFieldName)

	result, err := vs.client.ExecContext(ctx, deleteSQL, id)
	if err != nil {
		return fmt.Errorf("pgvector delete document: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("pgvector get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("pgvector document not found: %s", id)
	}
	return nil
}

// Search performs similarity search and returns the most similar documents.
// 执行相似度搜索并返回最相似的文档。
func (vs *VectorStore) Search(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query == nil {
		return nil, errors.New("pgvector: query is required")
	}

	if !vs.option.enableTSVector &&
		(query.SearchMode == vectorstore.SearchModeKeyword ||
			query.SearchMode == vectorstore.SearchModeHybrid) {
		log.InfofContext(ctx,
			"pgvector: keyword or hybrid search is not supported when enableTSVector "+
				"is disabled, use filter/vector search instead")
		if len(query.Vector) > 0 {
			return vs.searchByVector(ctx, query)
		}
		return vs.searchByFilter(ctx, query)
	}

	// default is hybrid search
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
		return nil, fmt.Errorf("pgvector: invalid search mode: %d", query.SearchMode)
	}
}

// searchByVector performs pure vector similarity search
// 执行纯向量相似度搜索。
func (vs *VectorStore) searchByVector(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if len(query.Vector) == 0 {
		return nil, errors.New("pgvector: searching with a nil or empty vector is not supported")
	}

	// Build vector search query
	// 构建向量搜索查询。
	qb := newVectorQueryBuilder(vs.option)

	// add vector arg, used above
	// 添加上方使用的向量参数。
	qb.addVectorArg(pgvector.NewVector(convertToFloat32Vector(query.Vector)))

	if query.MinScore > 0 {
		qb.addScoreFilter(query.MinScore)
	}
	// Add filters
	// 添加过滤条件。
	if err := vs.buildQueryFilter(qb, query.Filter); err != nil {
		return nil, err
	}

	sql, args := qb.build(vs.getMaxResult(query.Limit))
	return vs.executeSearch(ctx, sql, args, vectorstore.SearchModeVector, qb.bindsMetadataKey)
}

// searchByKeyword performs full-text search.
// 执行全文搜索。
func (vs *VectorStore) searchByKeyword(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query.Query == "" {
		return nil, errors.New("pgvector keyword is required for keyword search")
	}

	// Build keyword search query with full-text search
	// 用全文检索构建关键词查询。
	qb := newKeywordQueryBuilder(vs.option)

	// Add keyword and score conditions
	// 添加关键词和分数条件。
	qb.addKeywordSearchConditions(query.Query, query.MinScore)

	// Add filters
	// 添加过滤条件。
	if err := vs.buildQueryFilter(qb, query.Filter); err != nil {
		return nil, err
	}

	sql, args := qb.build(vs.getMaxResult(query.Limit))
	return vs.executeSearch(ctx, sql, args, vectorstore.SearchModeKeyword, false)
}

// searchByHybrid combines vector similarity and keyword matching.
// Dispatches to weighted fusion or RRF based on fusionMode.
// 结合向量相似度与关键词匹配，按配置分派到加权融合或倒数排名融合。
func (vs *VectorStore) searchByHybrid(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if len(query.Vector) == 0 {
		return nil, errors.New("pgvector vector is required for hybrid search")
	}

	if vs.option.fusionMode == HybridFusionRRF {
		return vs.searchByHybridRRF(ctx, query)
	}

	return vs.searchByHybridWeighted(ctx, query)
}

// searchByHybridWeighted performs hybrid search using weighted score fusion.
// 使用分数加权融合执行混合搜索。
func (vs *VectorStore) searchByHybridWeighted(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	vectorWeight := vs.option.vectorWeight
	textWeight := vs.option.textWeight
	if query.Query == "" {
		vectorWeight = 1.0
		textWeight = 0.0
	}

	qb := newHybridQueryBuilder(vs.option, vectorWeight, textWeight)
	qb.addVectorArg(pgvector.NewVector(convertToFloat32Vector(query.Vector)))

	if query.Query != "" {
		qb.addHybridFtsCondition(query.Query)
	}

	if query.MinScore > 0 {
		qb.addScoreFilter(query.MinScore)
	}

	if err := vs.buildQueryFilter(qb, query.Filter); err != nil {
		return nil, err
	}

	sqlStr, args := qb.build(vs.getMaxResult(query.Limit))
	return vs.executeSearch(ctx, sqlStr, args, vectorstore.SearchModeHybrid, false)
}

// rrfRankedID holds an ID and its rank from a sub-search.
// 保存子搜索返回的标识及其名次。
type rrfRankedID struct {
	id   string `desc:"标识符"`
	rank int    `desc:"排名"`
}

// queryRRFRanks builds both branches before starting either query. Only the
// vector branch orders by distance and needs a key-specific plan.
// 在发起查询前构建两个分支；仅向量分支按距离排序，需要针对具体键的执行计划。
func (vs *VectorStore) queryRRFRanks(ctx context.Context, query *vectorstore.SearchQuery, candidateLimit int) ([]rrfRankedID, []rrfRankedID, error) {
	vector := pgvector.NewVector(convertToFloat32Vector(query.Vector))

	// Build vector rank query.
	// 构建向量排名查询。
	vectorRB := newRRFRankQueryBuilder(vs.option)
	vectorRB.args = append(vectorRB.args, vector)
	vectorRB.argIndex++
	if err := vs.buildQueryFilter(vectorRB, query.Filter); err != nil {
		return nil, nil, err
	}
	vectorSQL, vectorArgs := vectorRB.buildVectorRankQuery(candidateLimit)

	// Build text rank query (if text query is provided).
	// 提供文本查询时构建文本排名查询。
	hasTextQuery := query.Query != ""
	var textSQL string
	var textArgs []any
	if hasTextQuery {
		textRB := newRRFRankQueryBuilder(vs.option)
		textRB.args = append(textRB.args, query.Query)
		textQueryPos := textRB.argIndex
		textRB.argIndex++
		if err := vs.buildQueryFilter(textRB, query.Filter); err != nil {
			return nil, nil, err
		}
		textSQL, textArgs = textRB.buildTextRankQuery(textQueryPos, candidateLimit)
	}

	// Execute sub-searches in parallel.
	// 并行执行子搜索。
	type rankResult struct {
		ranks []rrfRankedID `desc:"各项排名"`
		err   error         `desc:"错误"`
	}

	vectorCh := make(chan rankResult, 1)
	textCh := make(chan rankResult, 1)

	go func() {
		ranks, err := vs.executeRankQuery(ctx, vectorSQL, vectorArgs, vectorRB.bindsMetadataKey)
		vectorCh <- rankResult{ranks: ranks, err: err}
	}()

	if hasTextQuery {
		go func() {
			ranks, err := vs.executeRankQuery(ctx, textSQL, textArgs, false)
			textCh <- rankResult{ranks: ranks, err: err}
		}()
	} else {
		textCh <- rankResult{}
	}

	vectorResult := <-vectorCh
	textResult := <-textCh

	if vectorResult.err != nil {
		return nil, nil, fmt.Errorf("pgvector rrf vector search: %w", vectorResult.err)
	}
	if textResult.err != nil {
		return nil, nil, fmt.Errorf("pgvector rrf text search: %w", textResult.err)
	}

	return vectorResult.ranks, textResult.ranks, nil
}

// searchByHybridRRF performs hybrid search using Reciprocal Rank Fusion.
// It runs vector and text sub-searches in parallel, fuses ranks in Go, then
// fetches full documents for the top-N fused results.
// 并行搜索向量和文本，在 Go 中融合排名，再读取排名靠前的完整文档。
func (vs *VectorStore) searchByHybridRRF(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	limit := vs.getMaxResult(query.Limit)
	rrfK := vs.option.rrfParams.K
	candidateLimit := limit * vs.option.rrfParams.CandidateRatio

	vectorRanks, textRanks, err := vs.queryRRFRanks(ctx, query, candidateLimit)
	if err != nil {
		return nil, err
	}

	// Fuse ranks using RRF formula: score(d) = sum(1/(k + rank_i))
	// 按倒数排名公式融合，对各分支的 1/(k+名次) 求和。
	type rrfScore struct {
		vectorScore float64 `desc:"向量检索得分"`
		textScore   float64 `desc:"文本检索得分"`
	}
	scoreMap := make(map[string]*rrfScore)

	for _, r := range vectorRanks {
		s, ok := scoreMap[r.id]
		if !ok {
			s = &rrfScore{}
			scoreMap[r.id] = s
		}
		s.vectorScore = 1.0 / float64(rrfK+r.rank)
	}
	for _, r := range textRanks {
		s, ok := scoreMap[r.id]
		if !ok {
			s = &rrfScore{}
			scoreMap[r.id] = s
		}
		s.textScore = 1.0 / float64(rrfK+r.rank)
	}

	// Sort by combined RRF score descending.
	// 按融合总分降序排列。
	type idScore struct {
		id          string  `desc:"标识符"`
		vectorScore float64 `desc:"向量检索得分"`
		textScore   float64 `desc:"文本检索得分"`
		score       float64 `desc:"检索得分"`
	}
	ranked := make([]idScore, 0, len(scoreMap))
	for id, s := range scoreMap {
		ranked = append(ranked, idScore{
			id:          id,
			vectorScore: s.vectorScore,
			textScore:   s.textScore,
			score:       s.vectorScore + s.textScore,
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].score > ranked[j].score
	})

	// Note: MinScore is intentionally NOT applied in RRF mode.
	// RRF scores are rank-based (e.g. ~0.03 for K=60) and incompatible with
	// the [0,1] similarity score semantics that MinScore expects.
	// 倒数排名模式刻意不应用最低分；其分数基于名次，常数为 60 时约为 0.03，与 0 到 1 的相似度语义不兼容。

	// Take top N.
	// 取前 N 条。
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}

	if len(ranked) == 0 {
		return &vectorstore.SearchResult{
			Results: make([]*vectorstore.ScoredDocument, 0),
		}, nil
	}

	fetchIDs := make([]any, len(ranked))
	for i, r := range ranked {
		fetchIDs[i] = r.id
	}

	// Fetch full documents by IDs.
	// 按标识读取完整文档。
	fetchSQL := buildFetchByIDsQuery(vs.option, len(fetchIDs))
	docMap := make(map[string]*vectorstore.ScoredDocument)

	err = vs.client.Query(ctx, func(rows *sql.Rows) error {
		for rows.Next() {
			scoredDoc, _, err := vs.option.docBuilder(rows)
			if err != nil {
				return fmt.Errorf("parse document: %w", err)
			}
			if scoredDoc != nil && scoredDoc.Document != nil {
				docMap[scoredDoc.Document.ID] = scoredDoc
			}
		}
		return nil
	}, fetchSQL, fetchIDs...)

	if err != nil {
		return nil, fmt.Errorf("pgvector rrf fetch documents: %w", err)
	}

	// Assemble final results in ranked order, attaching RRF scores.
	// 按排名组装最终结果并附上融合分数。
	results := make([]*vectorstore.ScoredDocument, 0, len(ranked))
	for _, r := range ranked {
		doc, ok := docMap[r.id]
		if !ok {
			continue
		}
		doc.Score = r.score
		if doc.Document.Metadata == nil {
			doc.Document.Metadata = make(map[string]any)
		}
		doc.Document.Metadata[source.MetadataDenseScore] = r.vectorScore
		doc.Document.Metadata[source.MetadataSparseScore] = r.textScore

		log.DebugfContext(ctx,
			"pgvector rrf result: score: %v (dense: %v, sparse: %v) id: %v",
			r.score, r.vectorScore, r.textScore, r.id)

		results = append(results, doc)
	}

	return &vectorstore.SearchResult{Results: results}, nil
}

// A generic plan cannot select a fixed-key expression index. An approximate
// vector scan may then discard every candidate during post-filtering.
// 通用执行计划无法选择固定键表达式索引，近似向量扫描后再过滤可能丢掉全部候选。
func (vs *VectorStore) queryRows(ctx context.Context, customPlan bool, fn postgres.HandlerFunc, query string, args ...any) error {
	if !customPlan {
		return vs.client.Query(ctx, fn, query, args...)
	}

	// Avoiding a named statement alone cannot override force_generic_plan.
	// Keep the setting and the query on the same transaction and connection.
	// 仅避免命名语句不能覆盖强制通用计划，设置和查询须使用同一事务及连接。
	return vs.client.Transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "SET LOCAL plan_cache_mode = force_custom_plan"); err != nil {
			return fmt.Errorf("set pgvector query plan: %w", err)
		}
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		if err := fn(rows); err != nil {
			return err
		}
		return rows.Err()
	})
}

// executeRankQuery executes a rank query and returns (id, rank) pairs.
// 执行排名查询并返回标识与名次对。
func (vs *VectorStore) executeRankQuery(ctx context.Context, query string, args []any, customPlan bool) ([]rrfRankedID, error) {
	var ranks []rrfRankedID
	err := vs.queryRows(ctx, customPlan, func(rows *sql.Rows) error {
		for rows.Next() {
			var id string
			var rank int
			if err := rows.Scan(&id, &rank); err != nil {
				return fmt.Errorf("scan rank result: %w", err)
			}
			ranks = append(ranks, rrfRankedID{id: id, rank: rank})
		}
		return nil
	}, query, args...)
	if err != nil {
		return nil, err
	}
	return ranks, nil
}

// searchByFilter returns documents based on filters only
// 仅按过滤条件返回文档。
func (vs *VectorStore) searchByFilter(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	// Build filter-only search query.
	// 构建纯过滤查询。
	qb := newFilterQueryBuilder(vs.option)

	// Add filters
	// 添加过滤条件。
	if err := vs.buildQueryFilter(qb, query.Filter); err != nil {
		return nil, err
	}

	sql, args := qb.build(vs.getMaxResult(query.Limit))
	return vs.executeSearch(ctx, sql, args, vectorstore.SearchModeFilter, false)
}

// executeSearch executes the search query and returns results.
// 执行搜索并返回结果。
func (vs *VectorStore) executeSearch(ctx context.Context, query string, args []any, searchMode vectorstore.SearchMode, customPlan bool) (*vectorstore.SearchResult, error) {
	result := &vectorstore.SearchResult{
		Results: make([]*vectorstore.ScoredDocument, 0),
	}

	err := vs.queryRows(ctx, customPlan, func(rows *sql.Rows) error {
		for rows.Next() {
			scoredDoc, _, err := vs.option.docBuilder(rows)
			if err != nil {
				return fmt.Errorf("parse document: %w", err)
			}
			var score float64
			var id string
			var vectorScore, textScore any

			if scoredDoc != nil && scoredDoc.Document != nil {
				score = scoredDoc.Score
				id = scoredDoc.Document.ID

				// Extract raw scores from metadata for logging
				// 从元数据提取原始分数用于日志。
				vectorScore = scoredDoc.Document.Metadata[source.MetadataDenseScore]
				textScore = scoredDoc.Document.Metadata[source.MetadataSparseScore]
				result.Results = append(result.Results, scoredDoc)
			}
			log.DebugfContext(ctx,
				"pgvector search result: score: %v (dense: %v, sparse: %v) id: %v searchMode: %v, query: %v",
				score, vectorScore, textScore, id, searchMode, query)
		}
		return nil
	}, query, args...)

	if err != nil {
		return nil, fmt.Errorf("pgvector search documents: %w", err)
	}

	return result, nil
}

// DeleteByFilter deletes documents from the vector store based on filter conditions.
// It supports deletion by document IDs, metadata filters, or all documents.
// 按文档标识、元数据过滤条件或全部删除选项移除文档。
func (vs *VectorStore) DeleteByFilter(ctx context.Context, opts ...vectorstore.DeleteOption) error {
	config := vectorstore.ApplyDeleteOptions(opts...)

	if err := vs.validateDeleteConfig(config); err != nil {
		return err
	}

	if config.DeleteAll {
		return vs.deleteAll(ctx)
	}

	return vs.deleteByFilter(ctx, config)
}

func (vs *VectorStore) validateDeleteConfig(config *vectorstore.DeleteConfig) error {
	if config.DeleteAll && (len(config.DocumentIDs) > 0 || len(config.Filter) > 0) {
		return fmt.Errorf("pgvector delete all documents, but document ids or filter are provided")
	}
	if !config.DeleteAll && len(config.DocumentIDs) == 0 && len(config.Filter) == 0 {
		return fmt.Errorf("pgvector delete by filter: no filter conditions specified")
	}
	return nil
}

func (vs *VectorStore) deleteAll(ctx context.Context) error {
	truncateSQL := fmt.Sprintf(sqlTruncateTable, vs.option.table)
	if _, err := vs.client.ExecContext(ctx, truncateSQL); err != nil {
		return fmt.Errorf("pgvector delete all documents: %w", err)
	}
	log.InfofContext(ctx, "pgvector truncated all documents from table %s", vs.option.table)
	return nil
}

func (vs *VectorStore) deleteByFilter(ctx context.Context, config *vectorstore.DeleteConfig) error {
	dsb := newDeleteSQLBuilder(vs.option)
	if err := vs.buildQueryFilter(dsb, &vectorstore.SearchFilter{
		Metadata: config.Filter,
		IDs:      config.DocumentIDs,
	}); err != nil {
		return fmt.Errorf("pgvector delete by filter: %w", err)
	}

	deleteSQL, args := dsb.build()
	if deleteSQL == "" {
		return fmt.Errorf("pgvector delete by filter: failed to build delete query")
	}

	result, err := vs.client.ExecContext(ctx, deleteSQL, args...)
	if err != nil {
		return fmt.Errorf("pgvector delete by filter: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("pgvector get rows affected: %w", err)
	}
	log.InfofContext(ctx, "pgvector deleted %d documents by filter", rowsAffected)
	return nil
}

// UpdateByFilter updates documents matching the filter with the specified field values.
// Supported update fields:
//   - name: update document name
//   - content: update document content
//   - embedding: update document embedding vector (value must be []float64)
//   - metadata.{key}: update specific metadata field (e.g., metadata.category, metadata.status)
//
// Note: id, created_at, updated_at fields cannot be updated via this method.
// The updated_at field is automatically set to the current timestamp.
// Returns the number of rows affected.
// 按条件更新名称、内容、双精度向量或指定元数据子键；不能直接修改标识和时间字段，更新时间自动设为当前时间，返回受影响行数。
func (vs *VectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	config, err := vectorstore.ApplyUpdateByFilterOptions(opts...)
	if err != nil {
		return 0, fmt.Errorf("pgvector update by filter: %w", err)
	}

	// Build update query
	// 构建更新查询。
	ub := newUpdateByFilterBuilder(vs.option)

	// Add filter conditions
	// 添加过滤条件。
	if err := vs.buildQueryFilter(ub, &vectorstore.SearchFilter{
		IDs:             config.DocumentIDs,
		FilterCondition: config.FilterCondition,
	}); err != nil {
		return 0, fmt.Errorf("pgvector update by filter: %w", err)
	}

	// Process updates
	// 处理更新项。
	for field, value := range config.Updates {
		if err := vs.addUpdateField(ub, field, value); err != nil {
			return 0, fmt.Errorf("pgvector update by filter: %w", err)
		}
	}

	// Build and execute
	// 构建并执行。
	updateSQL, args := ub.build()
	result, err := vs.client.ExecContext(ctx, updateSQL, args...)
	if err != nil {
		return 0, fmt.Errorf("pgvector update by filter: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("pgvector get rows affected: %w", err)
	}

	log.DebugfContext(ctx, "pgvector updated %d documents by filter", rowsAffected)
	return rowsAffected, nil
}

// addUpdateField adds a field to the update builder.
// It validates the field name and handles metadata fields specially.
// 校验字段名并加入更新构建器，元数据字段单独处理。
func (vs *VectorStore) addUpdateField(ub *updateByFilterBuilder, field string, value any) error {
	// Fields that cannot be updated
	// 不可更新的字段。
	forbiddenFields := map[string]bool{
		vs.option.idFieldName:        true,
		vs.option.createdAtFieldName: true,
		// auto-updated
		// 自动更新。
		vs.option.updatedAtFieldName: true,
	}

	if forbiddenFields[field] {
		return fmt.Errorf("field %q cannot be updated", field)
	}

	// Handle embedding field
	// 处理向量字段。
	if field == vs.option.embeddingFieldName {
		embedding, ok := value.([]float64)
		if !ok {
			return fmt.Errorf("embedding field value must be []float64, got %T", value)
		}
		ub.addEmbeddingField(embedding)
		return nil
	}

	// Handle metadata.* fields
	// 处理元数据子字段。
	metadataPrefix := vs.option.metadataFieldName + "."
	if strings.HasPrefix(field, metadataPrefix) {
		metadataKey := field[len(metadataPrefix):]
		if metadataKey == "" {
			return fmt.Errorf("invalid metadata field: %q", field)
		}
		return ub.addMetadataField(metadataKey, value)
	}

	// Handle regular fields (name, content)
	// 处理名称和内容等普通字段。
	if field == vs.option.nameFieldName || field == vs.option.contentFieldName {
		ub.addField(field, value)
		return nil
	}

	return fmt.Errorf("unsupported update field: %q (supported fields: %s, %s, %s, %s.{key})",
		field, vs.option.nameFieldName, vs.option.contentFieldName,
		vs.option.embeddingFieldName, vs.option.metadataFieldName)
}

// Count counts the number of documents in the vector store.
// 统计向量存储中的文档数。
func (vs *VectorStore) Count(ctx context.Context, opts ...vectorstore.CountOption) (int, error) {
	config := vectorstore.ApplyCountOptions(opts...)

	// Create a count query builder
	// 创建计数查询构建器。
	cqb := newCountQueryBuilder(vs.option)
	if err := vs.buildQueryFilter(cqb, &vectorstore.SearchFilter{
		Metadata: config.Filter,
	}); err != nil {
		return 0, fmt.Errorf("pgvector count documents: %w", err)
	}

	// Build and execute the count query
	// 构建并执行计数查询。
	query, args := cqb.build()

	var count int
	err := vs.client.Query(ctx, func(rows *sql.Rows) error {
		if rows.Next() {
			if err := rows.Scan(&count); err != nil {
				return fmt.Errorf("scan count: %w", err)
			}
		}
		return nil
	}, query, args...)

	if err != nil {
		return 0, fmt.Errorf("pgvector count documents: %w", err)
	}

	return count, nil
}

// GetMetadata retrieves metadata from the vector store with pagination support.
// If limit < 0, retrieves all metadata in batches of 5000 records ordered by created_at.
// Page selection uses the document ID to break creation-time ties. Changes to the
// set of matching documents between calls can still shift offset-based pages.
// 分页读取元数据。限制为负时按创建时间排序，每批读取 5000 条，时间相同按文档标识区分。两次调用间匹配集合若变化，偏移分页仍可能移动。
func (vs *VectorStore) GetMetadata(
	ctx context.Context,
	opts ...vectorstore.GetMetadataOption,
) (map[string]vectorstore.DocumentMetadata, error) {
	config, err := vectorstore.ApplyGetMetadataOptions(opts...)
	if err != nil {
		return nil, err
	}

	if config.Limit < 0 && config.Offset < 0 {
		return vs.getAllMetadata(ctx, config)
	}

	return vs.queryMetadataBatch(ctx, config.Limit, config.Offset, config.IDs, config.Filter)
}

func (vs *VectorStore) getAllMetadata(ctx context.Context, config *vectorstore.GetMetadataConfig) (map[string]vectorstore.DocumentMetadata, error) {
	result := make(map[string]vectorstore.DocumentMetadata)

	for offset := 0; ; offset += metadataBatchSize {
		batch, err := vs.queryMetadataBatch(ctx, metadataBatchSize, offset, config.IDs, config.Filter)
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
	docIDs []string,
	filters map[string]any,
) (map[string]vectorstore.DocumentMetadata, error) {
	// Create a metadata query builder
	// 创建元数据查询构建器。
	qb := newMetadataQueryBuilder(vs.option)
	if err := vs.buildQueryFilter(qb, &vectorstore.SearchFilter{
		Metadata: filters,
		IDs:      docIDs,
	}); err != nil {
		return nil, fmt.Errorf("pgvector get metadata: %w", err)
	}

	// Build the query with pagination
	// 构建分页查询。
	query, args := qb.buildWithPagination(limit, offset)

	result := make(map[string]vectorstore.DocumentMetadata)
	err := vs.client.Query(ctx, func(rows *sql.Rows) error {
		for rows.Next() {
			scoredDoc, _, err := vs.option.docBuilder(rows)
			if err != nil {
				return fmt.Errorf("build document: %w", err)
			}
			if scoredDoc == nil || scoredDoc.Document == nil {
				continue
			}

			docID := scoredDoc.Document.ID
			metadata := scoredDoc.Document.Metadata

			result[docID] = vectorstore.DocumentMetadata{
				Metadata: metadata,
			}
		}
		return nil
	}, query, args...)

	if err != nil {
		return nil, fmt.Errorf("pgvector get metadata batch: %w", err)
	}

	return result, nil
}

func (vs *VectorStore) getMaxResult(maxResults int) int {
	if maxResults <= 0 {
		return vs.option.maxResults
	}
	return maxResults
}

// Close closes the vector store connection.
// Each VectorStore instance owns its client and should close it when done.
// 关闭向量存储连接，每个实例拥有自己的客户端，用完应关闭。
func (vs *VectorStore) Close() error {
	if vs.client == nil {
		return nil
	}
	return vs.client.Close()
}

func (vs *VectorStore) buildQueryFilter(qb queryFilterBuilder, cond *vectorstore.SearchFilter) error {
	if cond == nil {
		return nil
	}

	if len(cond.IDs) > 0 {
		qb.addIDFilter(cond.IDs)
	}
	if len(cond.Metadata) > 0 {
		qb.addMetadataFilter(cond.Metadata)
	}

	if cond.FilterCondition == nil {
		return nil
	}

	filter, err := vs.filterConverter.Convert(cond.FilterCondition)
	if err != nil {
		return err
	}

	if filter == nil || strings.TrimSpace(filter.cond) == "" {
		return errors.New("pgvector: empty converted filter")
	}
	qb.addFilterCondition(filter)

	return nil
}

func convertToFloat32Vector(embedding []float64) []float32 {
	vector32 := make([]float32, len(embedding))
	for i, v := range embedding {
		vector32[i] = float32(v)
	}
	return vector32
}

func convertToFloat64Vector(embedding []float32) []float64 {
	vector64 := make([]float64, len(embedding))
	for i, v := range embedding {
		vector64[i] = float64(v)
	}
	return vector64
}

func mapToJSON(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}

	data, err := json.Marshal(m)
	if err != nil {
		// Fallback to empty JSON if marshal fails.
		// 编码失败时回退为空 JSON。
		return "{}"
	}
	return string(data)
}

func jsonToMap(jsonStr string) (map[string]any, error) {
	result := make(map[string]any)
	if jsonStr == "{}" || jsonStr == "" {
		return result, nil
	}

	err := json.Unmarshal([]byte(jsonStr), &result)
	if err != nil {
		// Return empty map if unmarshal fails, but log the error.
		// 解码失败时记录错误并返回空映射。
		return result, fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return result, nil
}
