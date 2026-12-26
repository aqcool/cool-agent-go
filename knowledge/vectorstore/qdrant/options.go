package qdrant

import (
	"time"

	"github.com/qdrant/go-client/qdrant"

	"github.com/aqcool/cool-agent-go/log"
	qdrantstorage "github.com/aqcool/cool-agent-go/storage/qdrant"
)

const (
	defaultCollectionName  = "cool_agent_documents"
	defaultDimension       = 1536
	defaultHNSWM           = 16
	defaultHNSWEfConstruct = 128
	defaultMaxResults      = 10
	defaultMaxRetries      = 3
	defaultBaseRetryDelay  = 100 * time.Millisecond
	defaultMaxRetryDelay   = 5 * time.Second

	// BM25 model for server-side sparse vector inference
	// 服务端稀疏向量推理所用的 BM25 模型。
	defaultBM25Model = "Qdrant/bm25"

	// Hybrid search prefetch settings
	// 混合搜索预取设置。
	// Multiply limit by this for prefetch
	// 结果上限乘以此系数得到预取量。
	defaultPrefetchMultiplier = 2
	// Minimum prefetch to ensure quality fusion
	// 为保证融合质量设置最小预取量。
	minPrefetchLimit = 20
	// Cap prefetch to avoid excessive memory usage
	// 限制预取量以避免过多内存占用。
	maxPrefetchLimit = 1000

	// Batch size for pagination operations
	// 分页操作的批量大小。
	defaultBatchSize = 100
)

// Payload field names for stored documents.
// 存储文档的载荷字段名。
const (
	fieldID        = "original_id"
	fieldName      = "name"
	fieldContent   = "content"
	fieldMetadata  = "metadata"
	fieldCreatedAt = "created_at"
	fieldUpdatedAt = "updated_at"
)

// Vector names for named vectors configuration
// 命名向量配置所用的向量名。
const (
	// Dense vector from embeddings
	// 由向量化模型生成的稠密向量。
	vectorNameDense = "dense"
	// Sparse vector for BM25
	// BM25 使用的稀疏向量。
	vectorNameSparse = "sparse"
)

// Distance represents the distance metric used for vector similarity search.
// 表示向量相似度搜索的距离度量。
type Distance = qdrant.Distance

const (
	// DistanceCosine measures the cosine of the angle between two vectors.
	// 计算两个向量夹角的余弦值。
	DistanceCosine = qdrant.Distance_Cosine

	// DistanceEuclid measures the straight-line distance between two points.
	// 计算两点间的直线距离。
	DistanceEuclid = qdrant.Distance_Euclid

	// DistanceDot computes the dot product between two vectors.
	// 计算两向量的点积。
	DistanceDot = qdrant.Distance_Dot

	// DistanceManhattan measures the sum of absolute differences (L1 norm).
	// 计算各维差值的绝对值之和，即一范数。
	DistanceManhattan = qdrant.Distance_Manhattan
)

type options struct {
	client             qdrantstorage.Client             `desc:"服务客户端"`
	clientBuilderOpts  []qdrantstorage.ClientBuilderOpt `desc:"客户端构造选项"`
	collectionName     string                           `desc:"集合名称"`
	dimension          int                              `desc:"向量维数"`
	distance           Distance                         `desc:"距离度量"`
	onDiskVectors      bool                             `desc:"是否将向量存储在磁盘"`
	onDiskPayload      bool                             `desc:"是否将载荷存储在磁盘"`
	hnswM              int                              `desc:"图索引的连接数参数"`
	hnswEfConstruct    int                              `desc:"构建图索引时的候选集大小"`
	maxResults         int                              `desc:"最多返回的结果数"`
	maxRetries         int                              `desc:"最大重试次数"`
	baseRetryDelay     time.Duration                    `desc:"基础重试间隔"`
	maxRetryDelay      time.Duration                    `desc:"最大重试间隔"`
	bm25Enabled        bool                             `desc:"是否启用 BM25 检索"`
	prefetchMultiplier int                              `desc:"候选项预取倍数"`
	logger             log.Logger                       `desc:"日志记录器"`
}

var defaultOptions = options{
	collectionName:     defaultCollectionName,
	dimension:          defaultDimension,
	distance:           DistanceCosine,
	hnswM:              defaultHNSWM,
	hnswEfConstruct:    defaultHNSWEfConstruct,
	maxResults:         defaultMaxResults,
	maxRetries:         defaultMaxRetries,
	baseRetryDelay:     defaultBaseRetryDelay,
	maxRetryDelay:      defaultMaxRetryDelay,
	prefetchMultiplier: defaultPrefetchMultiplier,
}

// Option is a functional option for configuring the VectorStore.
// 配置向量存储的函数式选项。
type Option func(*options)

// WithHost sets the Qdrant server host.
// 设置 Qdrant 服务主机。
func WithHost(host string) Option {
	return func(o *options) {
		o.clientBuilderOpts = append(o.clientBuilderOpts, qdrantstorage.WithHost(host))
	}
}

// WithPort sets the Qdrant server gRPC port.
// 设置 Qdrant 服务的 gRPC 端口。
func WithPort(port int) Option {
	return func(o *options) {
		o.clientBuilderOpts = append(o.clientBuilderOpts, qdrantstorage.WithPort(port))
	}
}

// WithAPIKey sets the API key for Qdrant Cloud authentication.
// 设置云端认证所用的 API 密钥。
func WithAPIKey(apiKey string) Option {
	return func(o *options) {
		o.clientBuilderOpts = append(o.clientBuilderOpts, qdrantstorage.WithAPIKey(apiKey))
	}
}

// WithTLS enables TLS for secure connections (required for Qdrant Cloud).
// 启用 TLS 安全连接，云端服务必需。
func WithTLS(enabled bool) Option {
	return func(o *options) {
		o.clientBuilderOpts = append(o.clientBuilderOpts, qdrantstorage.WithTLS(enabled))
	}
}

// WithCollectionName sets the collection name.
// 设置集合名称。
func WithCollectionName(name string) Option {
	return func(o *options) {
		if name != "" {
			o.collectionName = name
		}
	}
}

// WithDimension sets the vector dimension. Must be positive.
// 设置向量维度，必须为正。
func WithDimension(dim int) Option {
	return func(o *options) {
		if dim > 0 {
			o.dimension = dim
		}
	}
}

// WithDistance sets the distance metric for similarity search.
// 设置相似度搜索使用的距离度量。
func WithDistance(d Distance) Option {
	return func(o *options) { o.distance = d }
}

// WithHNSWConfig sets HNSW index parameters.
// 设置 HNSW 索引参数。
func WithHNSWConfig(m, efConstruct int) Option {
	return func(o *options) {
		if m > 0 {
			o.hnswM = m
		}
		if efConstruct > 0 {
			o.hnswEfConstruct = efConstruct
		}
	}
}

// WithOnDiskVectors enables on-disk vector storage for large datasets.
// 为大型数据集启用向量磁盘存储。
func WithOnDiskVectors(enabled bool) Option {
	return func(o *options) { o.onDiskVectors = enabled }
}

// WithOnDiskPayload enables on-disk payload storage.
// 启用载荷磁盘存储。
func WithOnDiskPayload(enabled bool) Option {
	return func(o *options) { o.onDiskPayload = enabled }
}

// WithMaxResults sets the default maximum number of search results.
// 设置默认搜索结果数上限。
func WithMaxResults(max int) Option {
	return func(o *options) {
		if max > 0 {
			o.maxResults = max
		}
	}
}

// WithMaxRetries sets the maximum retry attempts for transient errors.
// 设置瞬时错误的最大重试次数。
func WithMaxRetries(retries int) Option {
	return func(o *options) {
		if retries >= 0 {
			o.maxRetries = retries
		}
	}
}

// WithBaseRetryDelay sets the initial delay before the first retry.
// 设置首次重试前的等待时间。
func WithBaseRetryDelay(delay time.Duration) Option {
	return func(o *options) {
		if delay > 0 {
			o.baseRetryDelay = delay
		}
	}
}

// WithMaxRetryDelay sets the maximum delay between retries.
// 设置最大重试间隔。
func WithMaxRetryDelay(delay time.Duration) Option {
	return func(o *options) {
		if delay > 0 {
			o.maxRetryDelay = delay
		}
	}
}

// WithClient sets a pre-created Qdrant client.
// When provided, connection options (WithHost, WithPort, WithAPIKey, WithTLS) are ignored.
// The caller retains ownership and must close the client separately.
// 传入已有客户端时忽略主机、端口、密钥和 TLS 选项；客户端仍归调用方所有，须自行关闭。
func WithClient(client qdrantstorage.Client) Option {
	return func(o *options) {
		o.client = client
	}
}

// WithBM25 enables BM25 sparse vectors for keyword and hybrid search.
// This creates a sparse vector index using Qdrant's native BM25 implementation
// with server-side inference using the "Qdrant/bm25" model.
//
// When enabled:
//   - Collection will have both dense and sparse vector configurations
//   - Documents are indexed with both embedding vectors and BM25 sparse vectors
//   - SearchModeKeyword uses BM25 sparse vector search
//   - SearchModeHybrid combines dense vector + BM25 with RRF fusion
//
// Note: Requires Qdrant Cloud or Qdrant with inference enabled.
// 启用 BM25 稀疏向量，要求云端或支持推理的 Qdrant 服务。集合及文档同时使用稠密向量和服务端模型生成的稀疏向量；关键词搜索使用 BM25，混合搜索通过倒数排名融合两个分支。
func WithBM25(enabled bool) Option {
	return func(o *options) {
		o.bm25Enabled = enabled
	}
}

// WithPrefetchMultiplier sets the multiplier for hybrid search prefetch limit.
// In hybrid search, each sub-query (dense + BM25) prefetches limit × multiplier
// results before RRF fusion. Higher values improve fusion quality at the cost
// of increased latency and memory usage. Default is 2.
// 设置混合检索预取倍率，默认 2；各分支在融合前预取结果上限乘以倍率的候选，增大可改善融合质量但提高延迟和内存占用。
func WithPrefetchMultiplier(multiplier int) Option {
	return func(o *options) {
		if multiplier > 0 {
			o.prefetchMultiplier = multiplier
		}
	}
}

// WithLogger sets the logger for operational messages.
// Used for logging warnings such as hybrid search fallback when BM25 is not enabled.
// 设置操作日志记录器，用于记录未启用 BM25 时混合搜索回退等警告。
func WithLogger(logger log.Logger) Option {
	return func(o *options) {
		o.logger = logger
	}
}
