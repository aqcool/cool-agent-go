// Package elasticsearch contains option definitions for the Elasticsearch vector store.
// 定义 Elasticsearch 向量存储选项。
package elasticsearch

import (
	"encoding/json"
	"net/http"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/storage/elasticsearch"
)

const (
	// defaultIndexName is the default index name for documents.
	// 文档的默认索引名。
	defaultIndexName = "cool_agent_documents"
	// defaultScoreThreshold is the default minimum similarity score.
	// 默认最低相似度分数。
	defaultScoreThreshold = 0.7
	// defaultVectorDimension is the default dimension for embedding vectors.
	// 嵌入向量的默认维度。
	defaultVectorDimension = 1536
	// defaultMaxResults is the default maximum number of search results.
	// 默认搜索结果数上限。
	defaultMaxResults = 10
)

// DocBuilderFunc is a function that builds a document from hit source.
// 根据命中项的原始数据构建文档的函数。
type DocBuilderFunc func(hitSource json.RawMessage) (*document.Document, []float64, error)

// options holds Elasticsearch vectorstore configuration.
// 保存 Elasticsearch 向量存储配置。
type options struct {
	// addresses is a list of Elasticsearch node addresses.
	// Elasticsearch 节点地址列表。
	addresses []string `desc:"服务地址列表"`
	// username for authentication.
	// 认证用户名。
	username string `desc:"用户名"`
	// password for authentication.
	// 认证密码。
	password string `desc:"访问密码"`
	// apiKey for API key authentication.
	// 用于密钥认证的 API 密钥。
	apiKey string `desc:"服务访问密钥"`
	// certificateFingerprint for certificate-based authentication.
	// 用于证书认证的证书指纹。
	certificateFingerprint string `desc:"证书指纹"`
	// compressRequestBody enables request compression.
	// 启用请求体压缩。
	compressRequestBody bool `desc:"是否压缩请求体"`
	// enableMetrics enables metrics collection.
	// 启用指标收集。
	enableMetrics bool `desc:"是否启用指标采集"`
	// enableDebugLogger enables debug logging.
	// 启用调试日志。
	enableDebugLogger bool `desc:"是否启用调试日志"`
	// retryOnStatus specifies HTTP status codes to retry on.
	// 指定触发重试的 HTTP 状态码。
	retryOnStatus []int `desc:"触发重试的响应状态码"`
	// maxRetries is the maximum number of retries.
	// 最大重试次数。
	maxRetries int `desc:"最大重试次数"`
	// indexName is the name of the Elasticsearch index.
	// Elasticsearch 索引名称。
	indexName string `desc:"索引名称"`
	// scoreThreshold is the minimum similarity score threshold.
	// 最低相似度分数阈值。
	scoreThreshold float64 `desc:"得分阈值"`
	// maxResults is the maximum number of search results.
	// 搜索结果数上限。
	maxResults int `desc:"最多返回的结果数"`
	// vectorDimension is the dimension of embedding vectors.
	// 嵌入向量维度。
	vectorDimension int `desc:"向量维数"`
	// enableTSVector enables text search vector capabilities.
	// 启用文本搜索向量功能。
	enableTSVector bool `desc:"是否启用全文检索向量"`
	// version is the Elasticsearch version to use (v7, v8, v9).
	// 使用的 Elasticsearch 版本，可选 v7、v8 或 v9。
	version elasticsearch.ESVersion `desc:"版本号"`
	// idFieldName is the Elasticsearch field name for ID.
	// 标识字段名。
	idFieldName string `desc:"标识字段名"`
	// nameFieldName is the Elasticsearch field name for name/title.
	// 名称或标题字段名。
	nameFieldName string `desc:"名称字段名"`
	// contentFieldName is the Elasticsearch field name for content.
	// 内容字段名。
	contentFieldName string `desc:"正文字段名"`
	// embeddingFieldName is the Elasticsearch field name for embedding.
	// 向量字段名。
	embeddingFieldName string `desc:"嵌入向量字段名"`
	// metadataFieldName is the Elasticsearch field name for metadata.
	// 元数据字段名。
	metadataFieldName string `desc:"元数据字段名"`
	// createdAtFieldName is the Elasticsearch field name for createdAt.
	// 创建时间字段名。
	createdAtFieldName string `desc:"创建时间字段名"`
	// updatedAtFieldName is the Elasticsearch field name for updatedAt.
	// 更新时间字段名。
	updatedAtFieldName string `desc:"更新时间字段名"`
	// extraOptions allows passing builder-specific extras to the storage client.
	// 向存储客户端传递构建器专用的额外选项。
	extraOptions []any `desc:"额外配置选项"`
	// docBuilder is the function to build document from hit source.
	// 从命中项原始数据构建文档的函数。
	docBuilder DocBuilderFunc `desc:"文档构造函数"`
}

// defaultOptions returns default configuration.
// 返回默认配置。
var defaultOptions = options{
	addresses:           []string{"http://localhost:9200"},
	maxRetries:          3,
	compressRequestBody: true,
	enableMetrics:       false,
	enableDebugLogger:   false,
	retryOnStatus: []int{http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusTooManyRequests},
	indexName:       defaultIndexName,
	scoreThreshold:  defaultScoreThreshold,
	maxResults:      defaultMaxResults,
	vectorDimension: defaultVectorDimension,
	enableTSVector:  true,
	// Default to latest version.
	// 默认使用最新版本。
	version:            elasticsearch.ESVersionV9,
	idFieldName:        "id",
	nameFieldName:      "name",
	contentFieldName:   "content",
	embeddingFieldName: "embedding",
	metadataFieldName:  "metadata",
	createdAtFieldName: "created_at",
	updatedAtFieldName: "updated_at",
}

// Option represents a functional option for configuring VectorStore.
// 配置向量存储的函数式选项。
type Option func(*options)

// WithAddresses sets the Elasticsearch node addresses.
// 设置 Elasticsearch 节点地址。
func WithAddresses(addresses []string) Option {
	return func(o *options) {
		o.addresses = addresses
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

// WithAPIKey sets the API key for authentication.
// 设置认证所用的 API 密钥。
func WithAPIKey(apiKey string) Option {
	return func(o *options) {
		o.apiKey = apiKey
	}
}

// WithCertificateFingerprint sets the certificate fingerprint.
// 设置证书指纹。
func WithCertificateFingerprint(fingerprint string) Option {
	return func(o *options) {
		o.certificateFingerprint = fingerprint
	}
}

// WithCompressRequestBody enables request compression.
// 启用请求压缩。
func WithCompressRequestBody(compress bool) Option {
	return func(o *options) {
		o.compressRequestBody = compress
	}
}

// WithEnableMetrics enables metrics collection.
// 启用指标收集。
func WithEnableMetrics(enable bool) Option {
	return func(o *options) {
		o.enableMetrics = enable
	}
}

// WithEnableDebugLogger enables debug logging.
// 启用调试日志。
func WithEnableDebugLogger(enable bool) Option {
	return func(o *options) {
		o.enableDebugLogger = enable
	}
}

// WithRetryOnStatus sets HTTP status codes to retry on.
// 设置触发重试的 HTTP 状态码。
func WithRetryOnStatus(statusCodes []int) Option {
	return func(o *options) {
		o.retryOnStatus = statusCodes
	}
}

// WithMaxRetries sets the maximum number of retries.
// 设置最大重试次数。
func WithMaxRetries(maxRetries int) Option {
	return func(o *options) {
		o.maxRetries = maxRetries
	}
}

// WithIndexName sets the Elasticsearch index name.
// 设置 Elasticsearch 索引名。
func WithIndexName(indexName string) Option {
	return func(o *options) {
		if indexName == "" {
			indexName = defaultIndexName
		}
		o.indexName = indexName
	}
}

// WithScoreThreshold sets the minimum similarity score threshold.
// 设置最低相似度阈值。
func WithScoreThreshold(threshold float64) Option {
	return func(o *options) {
		o.scoreThreshold = threshold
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

// WithVectorDimension sets the dimension of embedding vectors.
// 设置嵌入向量维度。
func WithVectorDimension(dimension int) Option {
	return func(o *options) {
		if dimension <= 0 {
			dimension = defaultVectorDimension
		}
		o.vectorDimension = dimension
	}
}

// WithEnableTSVector enables text search vector capabilities.
// 启用文本搜索向量功能。
func WithEnableTSVector(enable bool) Option {
	return func(o *options) {
		o.enableTSVector = enable
	}
}

// WithVersion sets the Elasticsearch version to use (v7, v8, v9).
// 设置使用的 Elasticsearch 版本，可选 v7、v8 或 v9。
func WithVersion(version string) Option {
	return func(o *options) {
		o.version = elasticsearch.ESVersion(version)
	}
}

// WithIDField sets the Elasticsearch field name for ID.
// 设置标识字段名。
func WithIDField(field string) Option {
	return func(o *options) {
		o.idFieldName = field
	}
}

// WithNameField sets the Elasticsearch field name for name/title.
// 设置名称或标题字段名。
func WithNameField(field string) Option {
	return func(o *options) {
		o.nameFieldName = field
	}
}

// WithContentField sets the Elasticsearch field name for content.
// 设置内容字段名。
func WithContentField(field string) Option {
	return func(o *options) {
		o.contentFieldName = field
	}
}

// WithEmbeddingField sets the Elasticsearch field name for embedding.
// 设置向量字段名。
func WithEmbeddingField(field string) Option {
	return func(o *options) {
		o.embeddingFieldName = field
	}
}

// WithMetadataField sets the Elasticsearch field name for metadata.
// 设置元数据字段名。
func WithMetadataField(field string) Option {
	return func(o *options) {
		o.metadataFieldName = field
	}
}

// WithCreatedAtField sets the Elasticsearch field name for createdAt.
// 设置创建时间字段名。
func WithCreatedAtField(field string) Option {
	return func(o *options) {
		o.createdAtFieldName = field
	}
}

// WithUpdatedAtField sets the Elasticsearch field name for updatedAt.
// 设置更新时间字段名。
func WithUpdatedAtField(field string) Option {
	return func(o *options) {
		o.updatedAtFieldName = field
	}
}

// WithExtraOptions sets extra builder-specific options for the storage client.
// 设置存储客户端构建器专用的额外选项。
func WithExtraOptions(extraOptions ...any) Option {
	return func(o *options) {
		o.extraOptions = append(o.extraOptions, extraOptions...)
	}
}

// WithDocBuilder sets the document builder function.
// 设置文档构建函数。
func WithDocBuilder(builder DocBuilderFunc) Option {
	return func(o *options) {
		o.docBuilder = builder
	}
}
