package pgvector

import (
	"fmt"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"
)

// defaultMaxResults is the default maximum number of search results.
// 默认搜索结果数上限。
const defaultMaxResults = 10

const (
	// Default HNSW index parameters.
	// 默认 HNSW 索引参数。
	// Default: 16 connections per layer
	// 每层默认 16 个连接。
	defaultHNSWM = 16
	// Default: 64 for construction
	// 构建时默认候选数为 64。
	defaultHNSWEfConstruction = 64

	// Default IVFFlat index parameters.
	// 默认 IVFFlat 索引参数。
	// Default: 100 lists
	// 默认 100 个倒排列表。
	defaultIVFFlatLists = 100
)

// VectorIndexType represents the type of vector index to use.
// 表示使用的向量索引类型。
type VectorIndexType string

const (
	// VectorIndexHNSW uses Hierarchical Navigable Small World (HNSW) index.
	// 使用分层可导航小世界索引。
	VectorIndexHNSW VectorIndexType = "hnsw"

	// VectorIndexIVFFlat uses Inverted File with Flat compression.
	// 使用平坦存储的倒排文件索引。
	VectorIndexIVFFlat VectorIndexType = "ivfflat"
)

// HNSWIndexParams contains parameters for HNSW index.
// 保存 HNSW 索引参数。
type HNSWIndexParams struct {
	// M is the maximum number of connections per layer (default: 16, range: 2-100).
	// 每层最大连接数，默认 16，范围 2–100。
	M int `desc:"图索引的连接数参数"`

	// EfConstruction is the size of dynamic candidate list for construction (default: 64, range: 4-1000).
	// 构建时的动态候选列表大小，默认 64，范围 4–1000。
	EfConstruction int `desc:"索引构建时的候选集大小"`
}

// IVFFlatIndexParams contains parameters for IVFFlat index.
// 保存 IVFFlat 索引参数。
type IVFFlatIndexParams struct {
	// Lists is the number of inverted lists (default: 100).
	// 倒排列表数量，默认 100。
	Lists int `desc:"倒排索引的分区数"`
}

// HybridFusionMode represents the fusion mode for hybrid search.
// 表示混合搜索的融合方式。
type HybridFusionMode int

const (
	// HybridFusionWeighted uses weighted fusion (default).
	// Formula: score = vector_score * vectorWeight + text_score * textWeight
	// 默认使用加权融合，将向量分和文本分分别乘以权重后相加。
	HybridFusionWeighted HybridFusionMode = iota

	// HybridFusionRRF uses Reciprocal Rank Fusion.
	// Formula: score = sum(1 / (k + rank_i)) for each ranking list
	// 使用倒数排名融合，对各列表中常数与名次之和的倒数求和。
	HybridFusionRRF
)

// RRFParams contains parameters for Reciprocal Rank Fusion.
// 保存倒数排名融合参数。
type RRFParams struct {
	// K is the RRF constant (default: 60).
	// Smaller values give more weight to top-ranked results.
	// Must be > 0. Typical range: [1, 100].
	// 排名融合常数，默认 60，须大于零，常用范围 1–100；越小越偏重靠前结果。
	K int `desc:"倒数排名融合的平滑常数"`

	// CandidateRatio controls how many candidates to fetch from each sub-search.
	// For RRF, we fetch (limit * CandidateRatio) candidates from each search.
	// Larger values improve fusion quality but increase query cost.
	// Must be > 0. Default: 3 (fetch 3x candidates).
	// 控制各子搜索的候选倍率，须为正，默认取结果上限的 3 倍；增大可改善融合质量但提高查询成本。
	CandidateRatio int `desc:"候选结果扩展比例"`
}

// DocBuilderFunc is the document builder function.
// 文档构建函数。
type DocBuilderFunc func(row pgx.Row) (*vectorstore.ScoredDocument, []float64, error)

func defaultDocBuilder(row pgx.Row) (*vectorstore.ScoredDocument, []float64, error) {
	var id, name, content, metadataJSON string
	var vector pgvector.Vector
	var createdAt, updatedAt int64
	var score, vectorScore, textScore float64

	if err := row.Scan(&id, &name, &content, &vector, &metadataJSON, &createdAt, &updatedAt, &vectorScore, &textScore, &score); err != nil {
		return nil, nil, err
	}
	metadata, err := jsonToMap(metadataJSON)
	if err != nil {
		return nil, nil, fmt.Errorf("pgvector parse metadata: %w", err)
	}

	if metadata == nil {
		metadata = make(map[string]any)
	}
	metadata[source.MetadataDenseScore] = vectorScore
	metadata[source.MetadataSparseScore] = textScore

	doc := &document.Document{
		ID:        id,
		Name:      name,
		Content:   content,
		Metadata:  metadata,
		CreatedAt: time.Unix(createdAt, 0),
		UpdatedAt: time.Unix(updatedAt, 0),
	}
	return &vectorstore.ScoredDocument{
		Document: doc,
		Score:    score,
	}, convertToFloat64Vector(vector.Slice()), nil
}

// options contains the options for pgvector.
// 保存 pgvector 配置选项。
type options struct {
	// PostgreSQL host
	// 数据库主机。
	host string `desc:"主机地址"`
	// PostgreSQL port
	// 数据库端口。
	port int `desc:"数据库端口"`
	// PostgreSQL user
	// 数据库用户。
	user string `desc:"用户标识"`
	// PostgreSQL password
	// 数据库密码。
	password string `desc:"访问密码"`
	// PostgreSQL database
	// 数据库名称。
	database string `desc:"数据库名称"`
	// PostgreSQL table
	// 数据库表名。
	table string `desc:"数据表名"`
	// PostgreSQL index dimension
	// 向量索引维度。
	indexDimension int `desc:"索引向量维数"`
	// PostgreSQL SSL mode
	// 数据库 SSL 模式。
	sslMode string `desc:"数据库加密连接模式"`
	// PostgreSQL DSN
	// 数据库连接串。
	dsn string `desc:"数据库连接字符串"`
	// Enable text search vector
	// 启用文本搜索向量。
	enableTSVector bool `desc:"是否启用全文检索向量"`
	// Registered postgres instance name from storage/postgres
	// 存储包中已注册的 PostgreSQL 实例名。
	instanceName string `desc:"实例名称"`
	// Extra options for storage/postgres
	// 传给 PostgreSQL 存储的额外选项。
	extraOptions []any `desc:"额外配置选项"`

	// Vector index configuration
	// 向量索引配置。
	// Type of vector index (hnsw or ivfflat)
	// 向量索引类型，可选 HNSW 或 IVFFlat。
	vectorIndexType VectorIndexType `desc:"向量索引类型"`
	// HNSW index parameters
	// HNSW 索引参数。
	hnswParams *HNSWIndexParams `desc:"分层图索引参数"`
	// IVFFlat index parameters
	// IVFFlat 索引参数。
	ivfflatParams *IVFFlatIndexParams `desc:"倒排向量索引参数"`

	// Hybrid search scoring weights
	// 混合搜索评分权重。
	// Weight for vector similarity (0.0-1.0)
	// 向量相似度权重，范围 0 到 1。
	vectorWeight float64 `desc:"向量检索权重"`
	// Weight for text relevance (0.0-1.0)
	// 文本相关性权重，范围 0 到 1。
	textWeight float64 `desc:"文本检索权重"`
	// Default: english, if you install zhparser or jieba, you can set it to your configuration
	// 默认使用英文配置，安装 zhparser 或 jieba 后可指定对应配置。
	language string `desc:"全文检索语言配置"`

	// Hybrid search fusion mode
	// 混合搜索融合模式。
	// Fusion mode for hybrid search (weighted or RRF)
	// 选择加权融合或倒数排名融合。
	fusionMode HybridFusionMode `desc:"结果融合方式"`
	// RRF parameters (K and CandidateRatio)
	// 倒数排名融合的常数和候选倍率。
	rrfParams *RRFParams `desc:"倒数排名融合参数"`

	// Sparse (text) score configuration (internal use only, not exposed as public options)
	// 稀疏文本评分配置，仅内部使用，不作为公开选项。
	// PostgreSQL ranking function: ts_rank or ts_rank_cd (default: ts_rank)
	// 排名函数可选 ts_rank 或 ts_rank_cd，默认前者。
	sparseRankFunc string `desc:"稀疏检索排序函数"`
	// PostgreSQL query parsing function: plainto_tsquery, phraseto_tsquery, or websearch_to_tsquery (default: websearch_to_tsquery)
	// 查询解析支持普通文本、短语或网页搜索语法，默认使用 websearch_to_tsquery。
	sparseQueryFunc string `desc:"稀疏检索查询函数"`
	// Normalization constant for sparse score formula x/(x+c), smaller c means more sensitive (default: 0.1)
	// 稀疏分数公式 x/(x+c) 的归一化常数，默认 0.1，越小越敏感。
	sparseNormConstant float64 `desc:"稀疏得分归一化常数"`

	docBuilder DocBuilderFunc `desc:"文档构造函数"`

	// Maximum number of search results
	// 最大搜索结果数。
	maxResults int `desc:"最多返回的结果数"`

	//field
	// idFieldName is the PostgreSQL field name for ID.
	// 数据库标识字段名。
	idFieldName string `desc:"标识字段名"`
	// nameFieldName is the PostgreSQL field name for name/title.
	// 数据库名称或标题字段名。
	nameFieldName string `desc:"名称字段名"`
	// contentFieldName is the PostgreSQL field name for content.
	// 数据库内容字段名。
	contentFieldName string `desc:"正文字段名"`
	// embeddingFieldName is the PostgreSQL field name for embedding.
	// 数据库向量字段名。
	embeddingFieldName string `desc:"嵌入向量字段名"`
	// metadataFieldName is the PostgreSQL field name for metadata.
	// 数据库元数据字段名。
	metadataFieldName string `desc:"元数据字段名"`
	// createdAtFieldName is the PostgreSQL field name for created at timestamp.
	// 数据库创建时间字段名。
	createdAtFieldName string `desc:"创建时间字段名"`
	// updatedAtFieldName is the PostgreSQL field name for updated at timestamp.
	// 数据库更新时间字段名。
	updatedAtFieldName string `desc:"更新时间字段名"`
}

// defaultOptions is the default options for pgvector.
// pgvector 的默认选项。
var defaultOptions = options{
	database:       "cool_agent_go",
	table:          "documents",
	enableTSVector: true,
	indexDimension: 1536,
	sslMode:        "disable",
	// Default: Vector similarity weight 70%
	// 向量相似度默认权重为 70%。
	vectorWeight: 0.7,
	// Default: Text relevance weight 30%
	// 文本相关性默认权重为 30%。
	textWeight: 0.3,
	// Default: more generous ranking than ts_rank_cd
	// 默认排名规则比 ts_rank_cd 更宽松。
	sparseRankFunc: "ts_rank",
	// Default: more flexible than plainto_tsquery
	// 默认解析比 plainto_tsquery 更灵活。
	sparseQueryFunc: "websearch_to_tsquery",
	// Default: normalization constant for text score
	// 文本评分的默认归一化常数。
	sparseNormConstant: 0.1,
	language:           "english",
	maxResults:         defaultMaxResults,
	docBuilder:         defaultDocBuilder,

	// Hybrid fusion defaults
	// 混合融合默认配置。
	// Default: weighted fusion
	// 默认使用加权融合。
	fusionMode: HybridFusionWeighted,
	rrfParams: &RRFParams{
		// Default: RRF constant k=60
		// 倒数排名融合常数默认为 60。
		K: 60,
		// Default: fetch 3x candidates for RRF
		// 倒数排名融合默认取三倍候选。
		CandidateRatio: 3,
	},

	// Vector index defaults (HNSW)
	// 向量索引默认使用 HNSW。
	vectorIndexType: VectorIndexHNSW,
	hnswParams: &HNSWIndexParams{
		M:              defaultHNSWM,
		EfConstruction: defaultHNSWEfConstruction,
	},
	ivfflatParams: &IVFFlatIndexParams{
		Lists: defaultIVFFlatLists,
	},

	idFieldName:        "id",
	nameFieldName:      "name",
	contentFieldName:   "content",
	embeddingFieldName: "embedding",
	metadataFieldName:  "metadata",
	createdAtFieldName: "created_at",
	updatedAtFieldName: "updated_at",
}

// Option is the option for pgvector.
// 配置 pgvector 的选项。
type Option func(*options)

// WithHost sets the PostgreSQL host.
// 设置 PostgreSQL 主机。
func WithHost(host string) Option {
	return func(o *options) {
		o.host = host
	}
}

// WithPort sets the PostgreSQL port.
// 设置 PostgreSQL 端口。
func WithPort(port int) Option {
	return func(o *options) {
		o.port = port
	}
}

// WithUser sets the username for authentication.
// 设置认证用户名。
func WithUser(user string) Option {
	return func(o *options) {
		o.user = user
	}
}

// WithPassword sets the password for authentication.
// 设置认证密码。
func WithPassword(password string) Option {
	return func(o *options) {
		o.password = password
	}
}

// WithDatabase sets the database name.
// 设置数据库名。
func WithDatabase(database string) Option {
	return func(o *options) {
		o.database = database
	}
}

// WithTable sets the table name.
// 设置表名。
func WithTable(table string) Option {
	return func(o *options) {
		o.table = table
	}
}

// WithIndexDimension sets the vector dimension for the index.
// This dimension is used when creating the table schema (vector column definition).
// 设置索引向量维度，建表时用于定义向量列。
func WithIndexDimension(dimension int) Option {
	return func(o *options) {
		o.indexDimension = dimension
	}
}

// WithSSLMode sets the SSL mode for connection.
// 设置连接的 SSL 模式。
func WithSSLMode(sslMode string) Option {
	return func(o *options) {
		o.sslMode = sslMode
	}
}

// WithPGVectorClientDSN sets the DSN for connection.
// 设置数据库连接串。
func WithPGVectorClientDSN(dsn string) Option {
	return func(o *options) {
		o.dsn = dsn
	}
}

// WithEnableTSVector sets the enable text search vector.
// 设置是否启用文本搜索向量。
func WithEnableTSVector(enableTSVector bool) Option {
	return func(o *options) {
		o.enableTSVector = enableTSVector
	}
}

// WithHybridSearchWeights sets the weights for hybrid search scoring.
// vectorWeight: Weight for vector similarity (0.0-1.0)
// textWeight: Weight for text relevance (0.0-1.0)
// Note: weights will be normalized to sum to 1.0
// Note: This option only applies when fusionMode is HybridFusionWeighted
// 设置向量相似度和文本相关性的权重，取值 0 到 1，自动归一化使总和为 1，仅在加权融合模式生效。
func WithHybridSearchWeights(vectorWeight, textWeight float64) Option {
	return func(o *options) {
		// Normalize weights to sum to 1.0
		// 归一化权重使总和为 1。
		total := vectorWeight + textWeight
		if total > 0 {
			o.vectorWeight = vectorWeight / total
			o.textWeight = textWeight / total
		} else {
			// Fallback to defaults if invalid weights
			// 权重无效时恢复默认值。
			o.vectorWeight = 0.7
			o.textWeight = 0.3
		}
	}
}

// WithHybridFusionMode sets the fusion mode for hybrid search.
// Default is HybridFusionWeighted.
// Use HybridFusionRRF for Reciprocal Rank Fusion.
// 设置混合搜索融合方式，默认加权融合，也可选择倒数排名融合。
func WithHybridFusionMode(mode HybridFusionMode) Option {
	return func(o *options) {
		o.fusionMode = mode
	}
}

// WithRRFParams sets the parameters for Reciprocal Rank Fusion.
// Values <= 0 are ignored (defaults are kept).
// Note: This option only applies when fusionMode is HybridFusionRRF.
// 设置倒数排名融合参数，忽略非正值并保留默认配置，仅在该模式生效。
func WithRRFParams(params *RRFParams) Option {
	return func(o *options) {
		if params == nil {
			return
		}
		if params.K > 0 {
			o.rrfParams.K = params.K
		}
		if params.CandidateRatio > 0 {
			o.rrfParams.CandidateRatio = params.CandidateRatio
		}
	}
}

// WithLanguageExtension sets the language extension for the index.
// 设置索引使用的语言扩展。
func WithLanguageExtension(languageExtension string) Option {
	return func(o *options) {
		o.language = languageExtension
	}
}

// WithMaxResults sets the maximum number of search results.
// 设置搜索结果数上限。
func WithMaxResults(maxResults int) Option {
	return func(o *options) {
		if maxResults <= 0 {
			maxResults = defaultMaxResults
		}
		o.maxResults = maxResults
	}
}

// WithIDField sets the PostgreSQL field name for ID.
// 设置 PostgreSQL 标识字段名。
func WithIDField(field string) Option {
	return func(o *options) {
		o.idFieldName = field
	}
}

// WithNameField sets the PostgreSQL field name for name/title.
// 设置 PostgreSQL 名称或标题字段名。
func WithNameField(field string) Option {
	return func(o *options) {
		o.nameFieldName = field
	}
}

// WithContentField sets the PostgreSQL field name for content.
// 设置 PostgreSQL 内容字段名。
func WithContentField(field string) Option {
	return func(o *options) {
		o.contentFieldName = field
	}
}

// WithEmbeddingField sets the PostgreSQL field name for embedding.
// 设置 PostgreSQL 向量字段名。
func WithEmbeddingField(field string) Option {
	return func(o *options) {
		o.embeddingFieldName = field
	}
}

// WithMetadataField sets the PostgreSQL field name for metadata.
// 设置 PostgreSQL 元数据字段名。
func WithMetadataField(field string) Option {
	return func(o *options) {
		o.metadataFieldName = field
	}
}

// WithCreatedAtField sets the PostgreSQL field name for created_at.
// 设置 PostgreSQL 创建时间字段名。
func WithCreatedAtField(field string) Option {
	return func(o *options) {
		o.createdAtFieldName = field
	}
}

// WithUpdatedAtField sets the PostgreSQL field name for updated_at.
// 设置 PostgreSQL 更新时间字段名。
func WithUpdatedAtField(field string) Option {
	return func(o *options) {
		o.updatedAtFieldName = field
	}
}

// WithDocBuilder sets the document builder function.
// 设置文档构建函数。
func WithDocBuilder(builder DocBuilderFunc) Option {
	return func(o *options) {
		o.docBuilder = builder
	}
}

// WithPostgresInstance uses a postgres instance from storage/postgres.
// Note: Direct connection settings (WithHost, WithPort, etc.) have higher priority than WithPostgresInstance.
// If both are specified, direct connection settings will be used.
// 使用存储包中的 PostgreSQL 实例；当前构造函数优先使用命名实例，其次为连接串和主机配置。
func WithPostgresInstance(instanceName string) Option {
	return func(o *options) {
		o.instanceName = instanceName
	}
}

// WithExtraOptions sets extra options for storage/postgres.
// This is mainly used for customized postgres client builders.
// 设置 PostgreSQL 存储额外选项，主要供自定义客户端构建器使用。
func WithExtraOptions(extraOptions ...any) Option {
	return func(o *options) {
		o.extraOptions = append(o.extraOptions, extraOptions...)
	}
}

// WithVectorIndexType sets the type of vector index to use.
// Supported types: VectorIndexHNSW (default), VectorIndexIVFFlat.
// 设置向量索引类型，支持默认的 HNSW 和 IVFFlat。
func WithVectorIndexType(indexType VectorIndexType) Option {
	return func(o *options) {
		o.vectorIndexType = indexType
	}
}

// WithHNSWIndexParams sets HNSW index parameters.
// 设置 HNSW 索引参数。
func WithHNSWIndexParams(params *HNSWIndexParams) Option {
	return func(o *options) {
		if params != nil {
			o.hnswParams = params
		}
	}
}

// WithIVFFlatIndexParams sets IVFFlat index parameters.
// 设置 IVFFlat 索引参数。
func WithIVFFlatIndexParams(params *IVFFlatIndexParams) Option {
	return func(o *options) {
		if params != nil {
			o.ivfflatParams = params
		}
	}
}
