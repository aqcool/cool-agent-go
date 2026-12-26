package tcvector

import (
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
)

// defaultMaxResults is the default maximum number of search results.
// 默认搜索结果数上限。
const defaultMaxResults = 10

// DocBuilderFunc is the document builder function.
// 文档构建函数。
type DocBuilderFunc func(tcDoc tcvectordb.Document) (*document.Document, []float64, error)

// options contains the options for tcvectordb.
// 保存腾讯云向量数据库选项。
type options struct {
	username       string          `desc:"用户名"`
	password       string          `desc:"访问密码"`
	url            string          `desc:"资源地址"`
	database       string          `desc:"数据库名称"`
	collection     string          `desc:"文档集合"`
	indexDimension uint32          `desc:"索引向量维数"`
	replicas       uint32          `desc:"副本数量"`
	sharding       uint32          `desc:"分片配置"`
	enableTSVector bool            `desc:"是否启用全文检索向量"`
	sparseEncoder  TCSparseEncoder `desc:"稀疏向量编码器"`
	instanceName   string          `desc:"实例名称"`
	extraOptions   []any           `desc:"额外配置选项"`

	// Remote embedding configuration.
	// When embeddingModel is set, remote embedding is automatically enabled.
	// 远程向量化配置，指定模型后自动启用。
	// Embedding model name for remote computation
	// 远程计算使用的向量模型名称。
	embeddingModel string `desc:"嵌入模型"`

	// Hybrid search scoring weights.
	// 混合搜索评分权重。
	// Default: Vector similarity weight 70%
	// 向量相似度默认权重为 70%。
	vectorWeight float64 `desc:"向量检索权重"`
	// Default: Text relevance weight 30%
	// 文本相关性默认权重为 30%。
	textWeight float64 `desc:"文本检索权重"`
	// Default: zh, options: zh, en
	// 默认中文，可选中文或英文。
	language string `desc:"全文检索语言配置"`

	// Filter index configuration.
	// 过滤索引配置。
	// Enable filterAll to skip scalar field index creation and validation
	// 开启全字段过滤时跳过标量字段索引的创建和校验。
	filterAll bool `desc:"是否匹配全部记录"`

	//field
	// idFieldName is the tcvectordb field name for ID.
	// 数据库标识字段名。
	idFieldName string `desc:"标识字段名"`
	// nameFieldName is the tcvectordb field name for name/title.
	// 数据库名称或标题字段名。
	nameFieldName string `desc:"名称字段名"`
	// contentFieldName is the tcvectordb field name for content.
	// 数据库内容字段名。
	contentFieldName string `desc:"正文字段名"`
	// embeddingFieldName is the tcvectordb field name for embedding.
	// 数据库向量字段名。
	embeddingFieldName string `desc:"嵌入向量字段名"`
	// metadataFieldName is the tcvectordb field name for metadata.
	// 数据库元数据字段名。
	metadataFieldName string `desc:"元数据字段名"`
	// createdAtFieldName is the tcvectordb field name for created at timestamp.
	// 数据库创建时间字段名。
	createdAtFieldName string `desc:"创建时间字段名"`
	// updatedAtFieldName is the tcvectordb field name for updated at timestamp.
	// 数据库更新时间字段名。
	updatedAtFieldName string `desc:"更新时间字段名"`
	// sparseVectorFieldName is the tcvectordb field name for sparse vector.
	// 数据库稀疏向量字段名。
	sparseVectorFieldName string `desc:"稀疏向量字段名"`

	// filterField is the field name to filter the document.
	// 用于过滤文档的字段名。
	filterFields  []string                 `desc:"用于过滤的字段"`
	filterIndexes []tcvectordb.FilterIndex `desc:"过滤索引配置"`

	docBuilder DocBuilderFunc `desc:"文档构造函数"`

	// maxResults is the maximum number of search results.
	// 搜索结果数上限。
	maxResults int `desc:"最多返回的结果数"`
}

var defaultOptions = options{
	indexDimension:        1536,
	database:              "cool-agent-go",
	collection:            "documents",
	replicas:              0,
	sharding:              1,
	enableTSVector:        true,
	embeddingModel:        "",
	vectorWeight:          0.7,
	textWeight:            0.3,
	language:              "en",
	filterFields:          []string{source.MetaURI, source.MetaSourceName},
	maxResults:            defaultMaxResults,
	idFieldName:           "id",
	nameFieldName:         "name",
	contentFieldName:      "content",
	embeddingFieldName:    "vector",
	metadataFieldName:     "metadata",
	createdAtFieldName:    "created_at",
	updatedAtFieldName:    "updated_at",
	sparseVectorFieldName: "sparse_vector",
	filterIndexes: []tcvectordb.FilterIndex{
		{
			FieldName: source.MetaURI,
			IndexType: tcvectordb.FILTER,
			FieldType: tcvectordb.String,
		},
		{
			FieldName: source.MetaSourceName,
			IndexType: tcvectordb.FILTER,
			FieldType: tcvectordb.String,
		},
	},
}

// Option is the option for tcvectordb.
// 腾讯云向量数据库配置选项。
type Option func(*options)

// WithURL sets the vector database URL.
// 设置向量数据库 URL。
func WithURL(url string) Option {
	return func(o *options) {
		o.url = url
	}
}

// WithUsername sets the username for authentication.
// 设置认证用户名。
func WithUsername(username string) Option {
	return func(o *options) {
		o.username = username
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

// WithCollection sets the collection name.
// 设置集合名称。
func WithCollection(collection string) Option {
	return func(o *options) {
		o.collection = collection
	}
}

// WithIndexDimension sets the vector dimension for the index.
// 设置索引的向量维度。
func WithIndexDimension(dimension uint32) Option {
	return func(o *options) {
		o.indexDimension = dimension
	}
}

// WithReplicas sets the number of replicas.
// 设置副本数。
func WithReplicas(replicas uint32) Option {
	return func(o *options) {
		o.replicas = replicas
	}
}

// WithSharding sets the number of shards.
// 设置分片数。
func WithSharding(sharding uint32) Option {
	return func(o *options) {
		o.sharding = sharding
	}
}

// WithEnableTSVector sets the enableTSVector for the vector database.
// 设置向量数据库是否启用文本搜索向量。
func WithEnableTSVector(enableTSVector bool) Option {
	return func(o *options) {
		o.enableTSVector = enableTSVector
	}
}

// WithHybridSearchWeights sets the weights for hybrid search scoring.
// vectorWeight: Weight for vector similarity (0.0-1.0)
// textWeight: Weight for text relevance (0.0-1.0)
// Note: weights will be normalized to sum to 1.0
// 设置向量相似度和文本相关性权重，取值 0 到 1，自动归一化使总和为 1。
func WithHybridSearchWeights(vectorWeight, textWeight float64) Option {
	return func(o *options) {
		// Normalize weights to sum to 1.0.
		// 归一化权重使总和为 1。
		total := vectorWeight + textWeight
		if total > 0 {
			o.vectorWeight = vectorWeight / total
			o.textWeight = textWeight / total
		} else {
			// Fallback to defaults if invalid weights.
			// 权重无效时回退到默认值。
			o.vectorWeight = 0.7
			o.textWeight = 0.3
		}
	}
}

// WithLanguage sets the language for the vector database.
// 设置向量数据库的语言。
func WithLanguage(language string) Option {
	return func(o *options) {
		o.language = language
	}
}

// WithTCVectorInstance uses a tcvectordb instance from storage.
// Note: WithURL, WithUserName, WithPassword has higher priority than WithTCVectorInstance.
// If both are specified, WithURL, WithUserName, WithPassword will be used.
// 使用存储层已注册的实例；当前构造函数优先使用命名实例，其次为地址和凭据。
func WithTCVectorInstance(name string) Option {
	return func(o *options) {
		o.instanceName = name
	}
}

// WithExtraOptions passes through extra client builder options to storage tcvector.
// It is mainly for customized client builders; the default builder ignores them.
// 向存储层透传额外的客户端构建选项，主要供自定义构建器使用，默认构建器忽略它们。
func WithExtraOptions(extraOptions ...any) Option {
	return func(o *options) {
		o.extraOptions = append(o.extraOptions, extraOptions...)
	}
}

// WithFilterIndexFields creates dedicated indexes for specified metadata fields.
// This is optional and provides better query performance for frequently queried fields.
// Other metadata fields can still be queried via the default JSON index.
//
// It will build additional indexes for the specified filter fields.
// 为常用元数据字段额外创建专用索引以提高查询性能，其他字段仍可通过默认 JSON 索引查询。
func WithFilterIndexFields(fields []string) Option {
	return func(o *options) {
		o.filterFields = append(o.filterFields, fields...)
		for _, field := range fields {
			o.filterIndexes = append(o.filterIndexes, tcvectordb.FilterIndex{
				FieldName: field,
				IndexType: tcvectordb.FILTER,
				FieldType: tcvectordb.String,
			})
		}
	}
}

// WithDocBuilder sets the document builder function.
// 设置文档构建函数。
func WithDocBuilder(builder DocBuilderFunc) Option {
	return func(o *options) {
		o.docBuilder = builder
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

// WithIDField sets the tcvectordb field name for ID.
// 设置数据库标识字段名。
func WithIDField(field string) Option {
	return func(o *options) {
		o.idFieldName = field
	}
}

// WithNameField sets the tcvectordb field name for name/title.
// 设置数据库名称或标题字段名。
func WithNameField(field string) Option {
	return func(o *options) {
		o.nameFieldName = field
	}
}

// WithContentField sets the tcvectordb field name for content.
// 设置数据库内容字段名。
func WithContentField(field string) Option {
	return func(o *options) {
		o.contentFieldName = field
	}
}

// WithEmbeddingField sets the tcvectordb field name for embedding.
// This field value type is []float64
// 设置数据库向量字段名，值为双精度浮点切片。
func WithEmbeddingField(field string) Option {
	return func(o *options) {
		o.embeddingFieldName = field
	}
}

// WithMetadataField sets the tcvectordb field name for metadata.
// 设置数据库元数据字段名。
func WithMetadataField(field string) Option {
	return func(o *options) {
		o.metadataFieldName = field
	}
}

// WithCreatedAtField sets the tcvectordb field name for created_at.
// This field value type is uint64, so the value is converted to time.Time
// 设置创建时间字段名，读取时将无符号 64 位整数转为时间值。
func WithCreatedAtField(field string) Option {
	return func(o *options) {
		o.createdAtFieldName = field
	}
}

// WithUpdatedAtField sets the tcvectordb field name for updated_at.
// This field value type is uint64, so the value is converted to time.Time
// 设置更新时间字段名，读取时将无符号 64 位整数转为时间值。
func WithUpdatedAtField(field string) Option {
	return func(o *options) {
		o.updatedAtFieldName = field
	}
}

// WithSparseVectorField sets the tcvectordb field name for sparse vector.
// 设置稀疏向量字段名。
func WithSparseVectorField(field string) Option {
	return func(o *options) {
		o.sparseVectorFieldName = field
	}
}

// WithTCSparseEncoder sets the sparse encoder for keyword and hybrid search.
// 设置关键词和混合搜索所用的稀疏编码器。
func WithTCSparseEncoder(sparseEncoder TCSparseEncoder) Option {
	return func(o *options) {
		o.sparseEncoder = sparseEncoder
	}
}

// WithRemoteEmbeddingModel sets the embedding model name for remote computation.
// When set, remote embedding is automatically enabled, and text queries will be sent
// directly to tcvectordb for embedding computation.
// Common models: bge-base-zh, bge-large-zh, m3e-base, text2vec-large-chinese, etc.
// Set to empty string to disable remote embedding.
// 设置远程向量模型名称后自动启用远程计算，查询文本直接发送到服务端；常用模型见上，设为空串可关闭。
func WithRemoteEmbeddingModel(model string) Option {
	return func(o *options) {
		o.embeddingModel = model
	}
}

// WithFilterAll enables filterAll mode for filter index configuration.
// When enabled, all scalar fields can be used for filtering without creating indexes,
// which skips index creation and validation for scalar fields.
// This is useful when you want to filter on many fields without the overhead of maintaining indexes.
// 启用全字段过滤，跳过标量字段索引创建和校验，适合需过滤大量字段又不希望维护独立索引的场景。
func WithFilterAll(enable bool) Option {
	return func(o *options) {
		o.filterAll = enable
	}
}
