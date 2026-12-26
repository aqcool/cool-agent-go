package clickhouse

import (
	"fmt"
	"math"
	"regexp"
)

// Default option values.
// 默认选项值。
const (
	// defaultMaxResults is used when SearchQuery.Limit is not set.
	// 未设置查询数量限制时使用的默认上限。
	defaultMaxResults = 10
	// defaultVectorDimension is the default vector dimension.
	// 默认向量维度。
	defaultVectorDimension = 1536
	// defaultMaxUpdateRecords bounds how many records one UpdateByFilter call
	// may rewrite. Every match is buffered before the write, so the bound caps
	// the memory, the statement text, and the argument list of a single INSERT.
	// 限制单次按条件更新的记录数；所有匹配项均须先缓冲，因此同时限制内存、插入语句长度及参数数量。
	defaultMaxUpdateRecords = 1000
)

// Default column names. Callers may override them via the WithIDField,
// WithNameField, WithContentField, WithEmbeddingField, WithMetadataField,
// WithCreatedAtField, and WithUpdatedAtField options.
// 默认列名，可通过各字段对应的选项覆盖。
const (
	defaultIDFieldName        = "id"
	defaultNameFieldName      = "name"
	defaultContentFieldName   = "content"
	defaultEmbeddingFieldName = "embedding"
	defaultMetadataFieldName  = "metadata"
	defaultCreatedAtFieldName = "created_at"
	defaultUpdatedAtFieldName = "updated_at"
)

// Metric selects the vector distance function used by similarity search.
// 选择相似度搜索使用的向量距离函数。
type Metric int

const (
	// MetricCosine uses cosineDistance and maps distance to [0, 1] similarity.
	// 使用余弦距离，映射为 0 到 1 的相似度。
	MetricCosine Metric = iota
	// MetricL2 uses L2Distance and maps distance to (0, 1] similarity.
	// 使用欧氏距离，映射为大于 0 且不超过 1 的相似度。
	MetricL2
	// MetricInnerProduct ranks by dotProduct. The raw product is unbounded in
	// both directions, but search results report it through the same [0, 1]
	// Score contract as the other metrics, via the monotonic mapping in
	// Metric.toScore. Ordering follows the raw product.
	// 按原始点积排序，将双向无界的点积单调映射到统一的 0 到 1 分数范围。
	MetricInnerProduct
)

// distanceFunction returns the ClickHouse distance function name for the metric.
// 返回度量对应的 ClickHouse 距离函数名。
func (m Metric) distanceFunction() string {
	switch m {
	case MetricL2:
		return "L2Distance"
	case MetricInnerProduct:
		return "dotProduct"
	default:
		return "cosineDistance"
	}
}

// toScore converts a raw distance/product value to a higher-is-more-similar
// score in [0, 1], matching the vectorstore.ScoredDocument.Score contract.
//
// SQL still orders by the raw value, so ranking is unaffected by this mapping.
// 将原始距离或内积转为越大越相似的 0 到 1 分数，SQL 仍按原值排序。
func (m Metric) toScore(raw float64) float64 {
	switch m {
	case MetricL2:
		// L2 distance d in [0, +inf); convert to (0, 1] similarity.
		// 将非负欧氏距离转为大于 0 且不超过 1 的相似度。
		return 1.0 / (1.0 + raw)
	case MetricInnerProduct:
		// The dot product is unbounded in both directions, so it is squashed
		// with a logistic curve. The mapping is strictly increasing, which keeps
		// the ordering intact, and sends 0 to 0.5.
		// 点积双向无界，使用严格递增的逻辑函数压缩，保持顺序并将 0 映射为 0.5。
		return 1.0 / (1.0 + math.Exp(-raw))
	default:
		// cosineDistance is in [0, 2]; map to [0, 1] similarity.
		// 将 0 到 2 的余弦距离映射为 0 到 1 的相似度。
		return 1.0 - raw/2
	}
}

// orderByDirection returns the ORDER BY direction for the raw metric value.
// 返回原始度量值的排序方向。
func (m Metric) orderByDirection() string {
	if m == MetricInnerProduct {
		// Larger inner product means more similar.
		// 内积越大越相似。
		return "DESC"
	}
	// Smaller distance means more similar for cosine and L2.
	// 余弦和欧氏距离越小越相似。
	return "ASC"
}

// FilterFieldType describes a filter field type declared in the table schema.
// 描述表结构中声明的过滤字段类型。
type FilterFieldType int32

const (
	// FilterFieldString maps to the ClickHouse String type.
	// 对应 ClickHouse 字符串类型。
	FilterFieldString FilterFieldType = 0
	// FilterFieldInt64 maps to the ClickHouse Int64 type.
	// 对应 ClickHouse 有符号 64 位整数类型。
	FilterFieldInt64 FilterFieldType = 1
	// FilterFieldFloat64 maps to the ClickHouse Float64 type.
	// 对应 ClickHouse 双精度浮点类型。
	FilterFieldFloat64 FilterFieldType = 2
)

// clickhouseType returns the ClickHouse column type for the filter field type.
//
// The column is Nullable so that a document without the field can be stored as
// NULL and distinguished from one that explicitly set the zero value.
// 返回过滤字段对应的可空列类型，用 NULL 区分缺失字段和显式零值。
func (t FilterFieldType) clickhouseType() string {
	switch t {
	case FilterFieldInt64:
		return "Nullable(Int64)"
	case FilterFieldFloat64:
		return "Nullable(Float64)"
	default:
		return "Nullable(String)"
	}
}

// FilterFieldSpec declares a field that may be used in a WHERE filter. Each
// field is materialized as a dedicated column in the ClickHouse table so it can
// be filtered efficiently.
// 声明可用于 WHERE 过滤的字段，每个字段物化为独立列以提高过滤效率。
type FilterFieldSpec struct {
	// Name is the metadata key and the column name.
	// 同时作为元数据键和列名。
	Name string `desc:"名称"`
	// Type determines the ClickHouse column type.
	// 决定 ClickHouse 列类型。
	Type FilterFieldType `desc:"类型"`
}

// options contains all configurable vector store settings.
// 保存向量存储全部可配置项。
type options struct {
	// Table configuration.
	// 表配置。
	// Required table name.
	// 必填表名。
	tableName string `desc:"数据表名"`
	// Must match the embedding dimension.
	// 必须匹配向量化输出维度。
	vectorDimension int `desc:"向量维数"`
	// Vector distance metric.
	// 向量距离度量。
	metric Metric `desc:"距离度量"`

	// Column names. Callers may override the default*FieldName values.
	// 列名，可覆盖各字段默认值。
	idFieldName        string `desc:"标识字段名"`
	nameFieldName      string `desc:"名称字段名"`
	contentFieldName   string `desc:"正文字段名"`
	embeddingFieldName string `desc:"嵌入向量字段名"`
	metadataFieldName  string `desc:"元数据字段名"`
	createdAtFieldName string `desc:"创建时间字段名"`
	updatedAtFieldName string `desc:"更新时间字段名"`

	// filterFields lists fields explicitly declared as filterable. Each field
	// is materialized as a dedicated typed column.
	// 显式声明的可过滤字段，各自物化为独立类型列。
	filterFields []FilterFieldSpec `desc:"用于过滤的字段"`

	// autoCreateTable creates a missing table when true. Disable it when the
	// table is provisioned externally.
	// 启用时创建缺失的表，外部建表时可关闭。
	autoCreateTable bool `desc:"是否自动建表"`

	// syncMutations makes delete mutations wait for completion before the
	// call returns, so a following read observes the deletion.
	// 等待删除变更完成后再返回，使后续读取能观察到删除结果。
	syncMutations bool `desc:"是否等待变更执行完成"`

	// Named instance registered through storage.RegisterClickHouseInstance.
	// 通过存储包注册的命名实例。
	instanceName string `desc:"实例名称"`

	// Connection settings. dsn has higher priority than instanceName.
	// 连接设置，DSN 优先于实例名。
	dsn          string `desc:"数据库连接字符串"`
	extraOptions []any  `desc:"额外配置选项"`

	// Operation behavior.
	// 操作行为配置。
	// Default Search limit.
	// 默认搜索数量上限。
	maxResults int `desc:"最多返回的结果数"`

	// maxUpdateRecords bounds a single UpdateByFilter rewrite. Zero or a negative
	// value removes the bound, which lets a wide filter grow without limit.
	// 限制一次按条件重写的记录数；非正值取消限制，宽泛条件可能导致资源使用无限增长。
	maxUpdateRecords int `desc:"单次更新最大记录数"`
}

// defaultOptions contains values applied before With* options.
// 应用函数式选项前使用的默认配置。
var defaultOptions = options{
	vectorDimension:    defaultVectorDimension,
	metric:             MetricCosine,
	idFieldName:        defaultIDFieldName,
	nameFieldName:      defaultNameFieldName,
	contentFieldName:   defaultContentFieldName,
	embeddingFieldName: defaultEmbeddingFieldName,
	metadataFieldName:  defaultMetadataFieldName,
	createdAtFieldName: defaultCreatedAtFieldName,
	updatedAtFieldName: defaultUpdatedAtFieldName,
	maxResults:         defaultMaxResults,
	maxUpdateRecords:   defaultMaxUpdateRecords,
	autoCreateTable:    true,
	syncMutations:      true,
}

// Option configures a VectorStore.
// 配置向量存储。
type Option func(*options)

// WithTableName sets the required ClickHouse table name.
// 设置必填的 ClickHouse 表名。
func WithTableName(name string) Option { return func(o *options) { o.tableName = name } }

// WithVectorDimension sets the vector dimension, which must match the embedding output.
// 设置向量维度，须匹配向量化输出。
func WithVectorDimension(dim int) Option { return func(o *options) { o.vectorDimension = dim } }

// WithMetric sets the vector distance metric.
// 设置向量距离度量。
func WithMetric(m Metric) Option { return func(o *options) { o.metric = m } }

// WithFilterFields registers fields allowed in WHERE filters. The fields are
// materialized as dedicated typed columns and copied by name from
// document.Metadata during Add and Update.
// 注册允许用于 WHERE 的字段，新增和更新时按名称从文档元数据复制到独立类型列。
func WithFilterFields(specs ...FilterFieldSpec) Option {
	return func(o *options) { o.filterFields = append(o.filterFields, specs...) }
}

// WithAutoCreateTable controls whether New creates a missing table. It defaults
// to true. When false, New skips table creation and does not probe for the
// table; the caller is responsible for provisioning the table before use.
// 默认自动创建缺失的表；关闭后既不建表也不探测表是否存在，调用方须提前建表。
func WithAutoCreateTable(enable bool) Option {
	return func(o *options) { o.autoCreateTable = enable }
}

// WithMaxUpdateRecords caps how many records one UpdateByFilter call may match.
// It defaults to 1000. A call whose filter matches more records fails before any
// write instead of buffering them all.
//
// The bound exists because this store rewrites every match as one multi-row
// INSERT: the matched records are held in memory until that statement runs, and
// they also determine its text length and argument count.
//
// Pass zero or a negative value to remove the bound. Do that only when the
// caller already controls how wide the filter can be.
// 限制单次按条件更新的匹配数，默认 1000，超限时写入前失败。所有记录在一次批量插入前驻留内存，数量也影响语句长度和参数数目；仅在调用方已控制匹配范围时才用非正值取消限制。
func WithMaxUpdateRecords(n int) Option { return func(o *options) { o.maxUpdateRecords = n } }

// WithSynchronousMutations controls whether delete mutations wait for
// completion before Delete, DeleteByFilter, and DeleteAll return. It defaults
// to true so a read issued right after a delete observes the deletion.
//
// Disable it only when the caller accepts that a deleted document can remain
// visible for a short time, for example to keep bulk deletions off the critical
// path. A failed asynchronous mutation cannot be reported through the returned
// error.
// 默认所有删除均等待变更完成，保证紧随其后的读取看到删除结果。仅在可接受短期可见时关闭，例如异步批量删除；异步失败无法通过本次返回值报告。
func WithSynchronousMutations(enable bool) Option {
	return func(o *options) { o.syncMutations = enable }
}

// WithInstanceName selects a named client registered with
// storage.RegisterClickHouseInstance.
// 选择已注册的 ClickHouse 命名客户端。
func WithInstanceName(name string) Option { return func(o *options) { o.instanceName = name } }

// WithDSN sets the ClickHouse connection DSN directly. It has higher priority
// than WithInstanceName.
// 直接设置连接 DSN，优先于命名实例。
func WithDSN(dsn string) Option { return func(o *options) { o.dsn = dsn } }

// WithExtraOptions passes extra options through to the ClickHouse client
// builder from cool-agent-go/storage/clickhouse. They are appended to the
// options resolved from WithDSN or WithInstanceName and are meant for builders
// registered through storage.SetClientBuilder that accept their own values.
//
// The values are opaque here: they are forwarded verbatim and are not
// validated, so a builder that does not recognize one may fail at connect
// time. Callers that only need a preconfigured client can pass these options
// once when registering a named instance and select it with WithInstanceName.
// 将额外选项追加到连接串或实例配置后，原样透传给自定义客户端构建器；此处不校验，未知选项可能导致连接失败。固定配置也可在注册命名实例时一次传入。
func WithExtraOptions(opts ...any) Option {
	return func(o *options) { o.extraOptions = append(o.extraOptions, opts...) }
}

// WithMaxResults sets the default Search limit.
// 设置默认搜索结果上限。
func WithMaxResults(n int) Option { return func(o *options) { o.maxResults = n } }

// Field-name overrides are intended for compatibility with existing tables.
// 覆盖字段名用于兼容已有表。

// WithIDField overrides the id column name.
// 覆盖标识列名。
func WithIDField(s string) Option { return func(o *options) { o.idFieldName = s } }

// WithNameField overrides the name column name.
// 覆盖名称列名。
func WithNameField(s string) Option { return func(o *options) { o.nameFieldName = s } }

// WithContentField overrides the content column name.
// 覆盖内容列名。
func WithContentField(s string) Option { return func(o *options) { o.contentFieldName = s } }

// WithEmbeddingField overrides the embedding column name.
// 覆盖向量列名。
func WithEmbeddingField(s string) Option { return func(o *options) { o.embeddingFieldName = s } }

// WithMetadataField overrides the metadata column name.
// 覆盖元数据列名。
func WithMetadataField(s string) Option { return func(o *options) { o.metadataFieldName = s } }

// WithCreatedAtField overrides the created_at column name.
// 覆盖创建时间列名。
func WithCreatedAtField(s string) Option {
	return func(o *options) { o.createdAtFieldName = s }
}

// WithUpdatedAtField overrides the updated_at column name.
// 覆盖更新时间列名。
func WithUpdatedAtField(s string) Option {
	return func(o *options) { o.updatedAtFieldName = s }
}

// safeIdentifier restricts field/column names to a conservative ASCII identifier subset.
// 字段名和列名只允许保守的 ASCII 标识符子集。
var safeIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// validateOptions validates construction-time settings before they reach runtime operations.
// 在构造阶段校验配置，避免运行时才发现问题。
func validateOptions(o *options) error {
	if o.tableName == "" {
		return errTableNameRequired
	}
	if !safeIdentifier.MatchString(o.tableName) {
		return fmt.Errorf("clickhouse: table name %q is not a valid identifier", o.tableName)
	}
	if o.vectorDimension <= 0 {
		return fmt.Errorf("clickhouse: vectorDimension must be > 0, got %d", o.vectorDimension)
	}
	if o.maxResults <= 0 {
		return fmt.Errorf("clickhouse: maxResults must be > 0, got %d", o.maxResults)
	}
	// Reject unknown metrics instead of silently falling back to cosine, which
	// would rank results by a metric the caller did not ask for.
	// 拒绝未知度量，避免静默使用调用方未指定的余弦距离排序。
	switch o.metric {
	case MetricCosine, MetricL2, MetricInnerProduct:
	default:
		return fmt.Errorf("clickhouse: metric %d is not a supported metric", o.metric)
	}

	// Validate built-in column names.
	// 校验内置列名。
	builtin := map[string]string{
		"id":         o.idFieldName,
		"name":       o.nameFieldName,
		"content":    o.contentFieldName,
		"embedding":  o.embeddingFieldName,
		"metadata":   o.metadataFieldName,
		"created_at": o.createdAtFieldName,
		"updated_at": o.updatedAtFieldName,
	}
	seen := make(map[string]string, len(builtin)+len(o.filterFields))
	for label, name := range builtin {
		if name == "" {
			return fmt.Errorf("clickhouse: %s field name must not be empty", label)
		}
		if !safeIdentifier.MatchString(name) {
			return fmt.Errorf("clickhouse: %s field name %q is not a valid identifier", label, name)
		}
		if other, dup := seen[name]; dup {
			return fmt.Errorf("clickhouse: built-in field name %q is used by both %s and %s; they must differ",
				name, other, label)
		}
		seen[name] = label
	}

	// Validate filterFields.
	// 校验过滤字段。
	for i, spec := range o.filterFields {
		if spec.Name == "" {
			return fmt.Errorf("clickhouse: filterFields[%d].Name must not be empty", i)
		}
		if !safeIdentifier.MatchString(spec.Name) {
			return fmt.Errorf("clickhouse: filterFields[%d].Name %q is not a valid identifier", i, spec.Name)
		}
		if other, dup := seen[spec.Name]; dup {
			return fmt.Errorf("clickhouse: filterFields[%d].Name %q conflicts with %s; choose a different name",
				i, spec.Name, other)
		}
		seen[spec.Name] = "filter field"
		switch spec.Type {
		case FilterFieldString, FilterFieldInt64, FilterFieldFloat64:
		default:
			return fmt.Errorf("clickhouse: filterFields[%d].Type %d is not a supported FilterFieldType for %q",
				i, spec.Type, spec.Name)
		}
	}
	return nil
}
