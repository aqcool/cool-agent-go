package milvus

import (
	"fmt"
	"time"

	"github.com/milvus-io/milvus/client/v2/column"
	"github.com/milvus-io/milvus/client/v2/entity"
	client "github.com/milvus-io/milvus/client/v2/milvusclient"
	"google.golang.org/grpc"

	"github.com/aqcool/cool-agent-go/knowledge/document"
)

const (
	// Default collection name
	// 默认集合名称。
	defaultCollectionName = "cool_agent_documents"
	// Default vector dimension
	// 默认向量维度。
	defaultVectorDimension = 1536
	// Batch processing constants
	// 批处理常量。
	metadataBatchSize = 5000
	// Field names
	// 字段名称。
	idFieldName        = "id"
	nameFieldName      = "name"
	contentFieldName   = "content"
	vectorFieldName    = "vector"
	metadataFieldName  = "metadata"
	createdAtFieldName = "created_at"
	updatedAtFieldName = "updated_at"
)

// DocBuilderFunc is the document builder function.
// 文档构建函数。
type DocBuilderFunc func(tcDoc []column.Column) (*document.Document, []float64, error)

// Option represents a functional option for configuring the Milvus vector store.
// 配置 Milvus 向量存储的函数式选项。
type Option func(*options)

// options holds the configuration for the Milvus vector store.
// 保存 Milvus 向量存储配置。
type options struct {
	// Collection configuration
	// 集合配置。
	collectionName string `desc:"集合名称"`
	dimension      int    `desc:"向量维数"`

	// Connection configuration
	// 连接配置。
	address  string            `desc:"服务地址"`
	username string            `desc:"用户名"`
	password string            `desc:"访问密码"`
	dbName   string            `desc:"数据库名称"`
	apiKey   string            `desc:"服务访问密钥"`
	dialOpts []grpc.DialOption `desc:"建立连接的选项"`

	// Field names
	// 字段名称。
	idField            string   `desc:"标识字段"`
	nameField          string   `desc:"名称字段"`
	contentField       string   `desc:"正文字段"`
	contentSparseField string   `desc:"正文稀疏向量字段"`
	vectorField        string   `desc:"向量字段"`
	metadataField      string   `desc:"元数据字段"`
	createdAtField     string   `desc:"创建时间字段"`
	updatedAtField     string   `desc:"更新时间字段"`
	allFields          []string `desc:"全部字段"`

	// Search configuration
	// 搜索配置。
	maxResults         int               `desc:"最多返回的结果数"`
	enableHNSW         bool              `desc:"是否启用 HNSW 索引"`
	hnswM              int               `desc:"图索引的连接数参数"`
	hnswEfConstruction int               `desc:"构建图索引时的候选集大小"`
	metricType         entity.MetricType `desc:"距离度量类型"`

	// docBuilder is the function to build document
	// 构建文档的函数。
	docBuilder DocBuilderFunc `desc:"文档构造函数"`

	// reranker
	// 重排器。
	reranker client.Reranker `desc:"结果重排器"`
}

// defaultOptions returns the default configuration.
// 返回默认配置。
var defaultOptions = options{
	collectionName:     defaultCollectionName,
	dimension:          defaultVectorDimension,
	dialOpts:           []grpc.DialOption{grpc.WithTimeout(5 * time.Second)},
	maxResults:         10,
	enableHNSW:         true,
	hnswM:              16,
	hnswEfConstruction: 128,
	metricType:         entity.IP,
	idField:            idFieldName,
	nameField:          nameFieldName,
	contentField:       contentFieldName,
	contentSparseField: fmt.Sprintf("%s_sparse", contentFieldName),
	vectorField:        vectorFieldName,
	metadataField:      metadataFieldName,
	createdAtField:     createdAtFieldName,
	updatedAtField:     updatedAtFieldName,
}

// WithCollectionName sets the collection name.
// 设置集合名称。
func WithCollectionName(name string) Option {
	return func(o *options) {
		o.collectionName = name
	}
}

// WithDimension sets the vector dimension.
// 设置向量维度。
func WithDimension(dim int) Option {
	return func(o *options) {
		o.dimension = dim
	}
}

// WithAddress sets the Milvus server address.
// 设置 Milvus 服务地址。
func WithAddress(address string) Option {
	return func(o *options) {
		o.address = address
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

// WithDBName sets the database name.
// 设置数据库名称。
func WithDBName(dbName string) Option {
	return func(o *options) {
		o.dbName = dbName
	}
}

// WithAPIKey sets the API key for authentication.
// 设置认证所用的 API 密钥。
func WithAPIKey(apiKey string) Option {
	return func(o *options) {
		o.apiKey = apiKey
	}
}

// WithDialOptions sets the gRPC dial options.
// 设置 gRPC 连接选项。
func WithDialOptions(opts ...grpc.DialOption) Option {
	return func(o *options) {
		o.dialOpts = opts
	}
}

// WithMaxResults sets the maximum number of search results.
// 设置搜索结果数上限。
func WithMaxResults(max int) Option {
	return func(o *options) {
		o.maxResults = max
	}
}

// WithHNSWParams sets HNSW index parameters.
// 设置 HNSW 索引参数。
func WithHNSWParams(m, efConstruction int) Option {
	return func(o *options) {
		o.enableHNSW = true
		o.hnswM = m
		o.hnswEfConstruction = efConstruction
	}
}

// WithMetricType sets the metric type for vector similarity search.
// Supported types: entity.IP (inner product), entity.L2 (Euclidean distance), entity.COSINE.
// Default is entity.IP which returns higher scores for more similar vectors.
// 设置向量搜索度量，支持内积、欧氏距离和余弦相似度；默认使用内积，越相似得分越高。
func WithMetricType(metricType entity.MetricType) Option {
	return func(o *options) {
		o.metricType = metricType
	}
}

// WithIDField sets the ID field name.
// 设置标识字段名。
func WithIDField(field string) Option {
	return func(o *options) {
		o.idField = field
	}
}

// WithNameField sets the name field name.
// 设置名称字段名。
func WithNameField(field string) Option {
	return func(o *options) {
		o.nameField = field
	}
}

// WithContentField sets the content field name.
// 设置内容字段名。
func WithContentField(field string) Option {
	return func(o *options) {
		o.contentField = field
	}
}

// WithVectorField sets the vector field name.
// 设置向量字段名。
func WithVectorField(field string) Option {
	return func(o *options) {
		o.vectorField = field
	}
}

// WithMetadataField sets the metadata field name.
// 设置元数据字段名。
func WithMetadataField(field string) Option {
	return func(o *options) {
		o.metadataField = field
	}
}

// WithCreatedAtField sets the createdAt field name.
// 设置创建时间字段名。
func WithCreatedAtField(field string) Option {
	return func(o *options) {
		o.createdAtField = field
	}
}

// WithUpdatedAtField sets the updatedAt field name.
// 设置更新时间字段名。
func WithUpdatedAtField(field string) Option {
	return func(o *options) {
		o.updatedAtField = field
	}
}

// WithReranker sets the reranker.
// 设置重排器。
func WithReranker(reranker client.Reranker) Option {
	return func(o *options) {
		o.reranker = reranker
	}
}

// WithDocBuilder sets the doc builder.
// 设置文档构建器。
func WithDocBuilder(builder DocBuilderFunc) Option {
	return func(o *options) {
		o.docBuilder = builder
	}
}
