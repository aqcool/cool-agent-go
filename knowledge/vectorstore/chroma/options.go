// Package chroma provides a vector store implementation backed by Chroma.
// 提供基于 Chroma 的向量存储。
package chroma

import (
	"fmt"
	"maps"
	"math"
	"strings"
)

const (
	defaultMaxResults       = 10
	defaultIndexDimension   = 1536
	defaultRRFOffset        = 60
	defaultCandidateRatio   = 3
	defaultMinCandidates    = 100
	defaultDenseWeight      = 0.5
	defaultSparseWeight     = 0.5
	defaultMaxUpdateRecords = 100000
	// defaultMaxRequestRecords matches Chroma Cloud's per-request record limit.
	// 与云端单次请求记录上限一致。
	defaultMaxRequestRecords = 300
	// defaultSparseEmbeddingKey is Chroma's example sparse vector metadata field.
	// Chroma 示例中存放稀疏向量的元数据字段。
	defaultSparseEmbeddingKey = "sparse_embedding"
)

var (
	includeRecordFields       = []string{"documents", "metadatas", "embeddings"}
	includeQueryFields        = []string{"documents", "metadatas", "distances"}
	includeMetadataOnlyFields = []string{"metadatas"}
	includeIDOnlyFields       = []string{}
	// includeSearchFields serves filter search, which returns documents and
	// metadata but never uses the stored embeddings.
	// 过滤检索只需文档和元数据，不读取已存向量。
	includeSearchFields = []string{"documents", "metadatas"}
)

const (
	metaName      = "name"
	metaCreatedAt = "created_at"
	metaUpdatedAt = "updated_at"
	metaJSON      = "_json"
)

// reservedMetadataKeys is a list of metadata keys that are reserved for internal use.
// 保留给内部使用的元数据键。
var reservedMetadataKeys = []string{metaName, metaCreatedAt, metaUpdatedAt, metaJSON}

type options struct {
	collection           string            `desc:"文档集合"`
	indexDimension       int               `desc:"索引向量维数"`
	baseURL              string            `desc:"服务基础地址"`
	instanceName         string            `desc:"实例名称"`
	tenant               string            `desc:"租户标识"`
	database             string            `desc:"数据库名称"`
	authToken            string            `desc:"认证令牌"`
	bearerToken          string            `desc:"持有者令牌"`
	headers              map[string]string `desc:"附加请求头"`
	autoCreateCollection bool              `desc:"是否自动创建集合"`
	extraOptions         []any             `desc:"额外配置选项"`
	maxResults           int               `desc:"最多返回的结果数"`
	maxRequestRecords    int               `desc:"单次请求最大记录数"`
	maxUpdateRecords     int               `desc:"单次更新最大记录数"`
	sparseSearch         bool              `desc:"是否启用稀疏检索"`
	sparseSearchKey      string            `desc:"稀疏检索使用的键"`
	hybridDenseWeight    float64           `desc:"混合检索中稠密向量的权重"`
	hybridSparseWeight   float64           `desc:"混合检索中稀疏向量的权重"`
	sparseEmbedder       SparseEmbedder    `desc:"稀疏向量嵌入器"`
}

var defaultOptions = options{
	indexDimension:       defaultIndexDimension,
	maxResults:           defaultMaxResults,
	maxRequestRecords:    defaultMaxRequestRecords,
	maxUpdateRecords:     defaultMaxUpdateRecords,
	autoCreateCollection: true,
	hybridDenseWeight:    defaultDenseWeight,
	hybridSparseWeight:   defaultSparseWeight,
}

// Option configures a VectorStore.
// 配置向量存储。
type Option func(*options)

// WithCollection sets the required Chroma collection name.
// 设置必填的 Chroma 集合名称。
func WithCollection(name string) Option {
	return func(o *options) { o.collection = name }
}

// WithIndexDimension sets the vector dimension, which must match the embedding output.
// 设置向量维度，须与向量化输出一致。
func WithIndexDimension(dim int) Option {
	return func(o *options) { o.indexDimension = dim }
}

// WithBaseURL sets the Chroma HTTP address used when no named instance is selected.
// 设置未选用命名实例时的 Chroma HTTP 地址。
func WithBaseURL(url string) Option {
	return func(o *options) { o.baseURL = url }
}

// WithChromaInstance selects a named client registered with
// storage.RegisterChromaInstance. A named instance takes priority over the
// other connection options, which are ignored.
// 选择已注册的命名客户端，优先于其他连接选项，后者将被忽略。
func WithChromaInstance(name string) Option {
	return func(o *options) { o.instanceName = name }
}

// WithTenant sets the Chroma tenant. Empty uses the server default; with
// WithAPIKey it is resolved from the Cloud identity when the identity reports
// a tenant. It is ignored with WithChromaInstance.
// 设置租户，空值使用服务端默认值；提供密钥时可从云端身份获取，命名实例忽略此项。
func WithTenant(tenant string) Option {
	return func(o *options) { o.tenant = tenant }
}

// WithDatabase sets the Chroma database. Empty uses the server default; with
// WithAPIKey a database-scoped key resolves it from the Cloud identity, which
// requires exactly one database. It is ignored with WithChromaInstance.
// 设置数据库，空值使用服务端默认值；数据库级密钥可从云端身份解析唯一数据库，命名实例忽略此项。
func WithDatabase(database string) Option {
	return func(o *options) { o.database = database }
}

// WithAPIKey sets the Chroma Cloud API key sent as X-Chroma-Token. When the
// tenant or database is empty it is resolved from /auth/identity, so a
// database-scoped key makes both options optional; an identity that reports no
// database or several databases is an error. Ignored with WithChromaInstance.
// 设置通过 X-Chroma-Token 发送的密钥；缺少租户或数据库时查询身份接口，数据库级密钥可省略两项，解析数据库时没有或有多个均报错，命名实例忽略此项。
func WithAPIKey(apiKey string) Option {
	return func(o *options) { o.authToken = strings.TrimSpace(apiKey) }
}

// WithBearerToken sets an Authorization bearer token for an authentication
// gateway. It is ignored with WithChromaInstance.
// 设置认证网关使用的 Bearer 令牌，命名实例忽略此项。
func WithBearerToken(token string) Option {
	return func(o *options) { o.bearerToken = strings.TrimSpace(token) }
}

// WithHeaders merges HTTP headers sent on every request. Custom authentication
// headers conflict with WithAPIKey and WithBearerToken and require tenant and
// database.
// 合并每次请求发送的请求头；自定义认证头与密钥及 Bearer 令牌选项冲突，且须指定租户和数据库。
func WithHeaders(headers map[string]string) Option {
	copied := maps.Clone(headers)
	return func(o *options) {
		if len(copied) == 0 {
			return
		}
		if o.headers == nil {
			o.headers = make(map[string]string, len(copied))
		}
		for k, v := range copied {
			o.headers[k] = v
		}
	}
}

// WithAutoCreateCollection controls whether New creates a missing collection.
// It defaults to true and, with WithSparseSearch, also adds the sparse index.
// 控制初始化时是否创建缺失集合，默认开启；启用稀疏搜索时还会添加稀疏索引。
func WithAutoCreateCollection(enable bool) Option {
	return func(o *options) { o.autoCreateCollection = enable }
}

// WithMaxResults sets the default Search limit.
// 设置默认搜索结果上限。
func WithMaxResults(n int) Option {
	return func(o *options) { o.maxResults = n }
}

// WithMaxRequestRecords caps records per Chroma call. Get operations page
// beyond it; Vector Query and /search are capped because they have no cursor.
// 限制每次请求记录数，读取可分页，向量查询和搜索无游标只能截断。
func WithMaxRequestRecords(n int) Option {
	return func(o *options) { o.maxRequestRecords = n }
}

// WithMaxUpdateRecords caps how many records one UpdateByFilter call may match.
// The match set is fixed before writes begin.
// 限制单次按条件更新的匹配数，写入前固定匹配集合。
func WithMaxUpdateRecords(n int) Option {
	return func(o *options) { o.maxUpdateRecords = n }
}

// WithSparseSearch enables keyword and hybrid search. The server must implement
// Chroma's /search API. The embedder is optional: omitting it uses the built-in
// CloudSpladeEmbedder and requires WithAPIKey. When auto-create is enabled, New
// creates the sparse index on a new collection; existing collections must
// already have one.
// 启用关键词和混合搜索，服务端须支持搜索接口。省略向量化器时使用内置云端 SPLADE 并须提供密钥；自动新建集合时创建稀疏索引，已有集合须事先具备索引。
func WithSparseSearch(embedder ...SparseEmbedder) Option {
	return func(o *options) {
		o.sparseSearch = true
		for _, e := range embedder {
			if e != nil {
				o.sparseEmbedder = e
				break
			}
		}
	}
}

// WithSparseSearchKey sets the metadata key used for sparse vectors. It
// defaults to "sparse_embedding" and only applies with WithSparseSearch.
// 设置稀疏向量元数据键，默认 sparse_embedding，仅启用稀疏搜索时生效。
func WithSparseSearchKey(key string) Option {
	return func(o *options) { o.sparseSearchKey = strings.TrimSpace(key) }
}

// WithHybridSearchWeights sets the dense and sparse RRF weights. New rejects
// negative, non-finite, or both-zero values and normalizes valid weights to 1.
// 设置稠密和稀疏排名融合权重，拒绝负数、非有限数或同时为零，合法权重归一化至和为 1。
func WithHybridSearchWeights(denseWeight, sparseWeight float64) Option {
	return func(o *options) {
		o.hybridDenseWeight = denseWeight
		o.hybridSparseWeight = sparseWeight
	}
}

// WithExtraOptions passes opaque values to a custom ClientBuilder. The default
// HTTP builder ignores them.
// 向自定义客户端构建器透传额外值，默认 HTTP 构建器忽略它们。
func WithExtraOptions(opts ...any) Option {
	return func(o *options) {
		o.extraOptions = append(o.extraOptions, opts...)
	}
}

func validateOptions(o *options) error {
	if o.collection == "" {
		return errCollectionRequired
	}
	if o.indexDimension <= 0 {
		return fmt.Errorf("chroma: indexDimension must be > 0, got %d", o.indexDimension)
	}
	if o.maxResults <= 0 {
		return fmt.Errorf("chroma: maxResults must be > 0, got %d", o.maxResults)
	}
	if o.maxRequestRecords <= 0 {
		return fmt.Errorf("chroma: max request records must be > 0, got %d", o.maxRequestRecords)
	}
	if o.maxUpdateRecords <= 0 {
		return fmt.Errorf("chroma: max update records must be > 0, got %d", o.maxUpdateRecords)
	}
	if o.sparseSearch {
		if o.sparseEmbedder == nil {
			if o.authToken == "" {
				return fmt.Errorf(
					"chroma: sparse search without an embedder uses the built-in Cloud SPLADE embedder and requires WithAPIKey, or pass an explicit SparseEmbedder to WithSparseSearch",
				)
			}
			embedder, err := NewCloudSpladeEmbedder(o.authToken)
			if err != nil {
				return err
			}
			o.sparseEmbedder = embedder
		}
		if o.sparseSearchKey == "" {
			o.sparseSearchKey = defaultSparseEmbeddingKey
		}
		if strings.HasPrefix(o.sparseSearchKey, "#") ||
			strings.HasPrefix(o.sparseSearchKey, "$") ||
			isReservedKey(o.sparseSearchKey) {
			return fmt.Errorf("chroma: sparse search key %q is reserved", o.sparseSearchKey)
		}
	}
	if o.hybridDenseWeight < 0 || o.hybridSparseWeight < 0 ||
		math.IsNaN(o.hybridDenseWeight) || math.IsNaN(o.hybridSparseWeight) ||
		math.IsInf(o.hybridDenseWeight, 0) || math.IsInf(o.hybridSparseWeight, 0) ||
		o.hybridDenseWeight+o.hybridSparseWeight <= 0 {
		return fmt.Errorf("chroma: hybrid weights must be finite, non-negative, and not both zero")
	}
	total := o.hybridDenseWeight + o.hybridSparseWeight
	o.hybridDenseWeight /= total
	o.hybridSparseWeight /= total
	if o.instanceName == "" {
		if err := validateAuthentication(o); err != nil {
			return err
		}
	}
	return nil
}

func validateAuthentication(o *options) error {
	if o.authToken != "" && o.bearerToken != "" {
		return fmt.Errorf("chroma: API key and bearer token are mutually exclusive")
	}
	var hasAuthorization, hasChromaToken bool
	for name := range o.headers {
		hasAuthorization = hasAuthorization || strings.EqualFold(name, "Authorization")
		hasChromaToken = hasChromaToken || strings.EqualFold(name, "X-Chroma-Token")
	}
	if hasAuthorization && hasChromaToken {
		return fmt.Errorf("chroma: custom authorization and x-chroma-token headers are mutually exclusive")
	}
	if (hasAuthorization || hasChromaToken) &&
		(o.authToken != "" || o.bearerToken != "") {
		return fmt.Errorf("chroma: custom authentication header conflicts with configured authentication")
	}
	if (hasAuthorization || hasChromaToken) && (o.tenant == "" || o.database == "") {
		return fmt.Errorf("chroma: tenant and database are required with custom authentication headers")
	}
	return nil
}
