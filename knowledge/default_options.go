package knowledge

import (
	"context"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// Option represents a functional option for configuring BuiltinKnowledge.
// Option 是配置 BuiltinKnowledge 的函数式选项。
type Option func(*BuiltinKnowledge)

// WithKnowStore 注入共享的知识库业务存储，连接由调用方管理。该选项不改变检索后端。
func WithKnowStore(s store.Store) Option {
	return func(k *BuiltinKnowledge) { k.knowStore = s }
}

// WithVectorStore sets the vector store for similarity search.
// WithVectorStore 设置相似度检索使用的向量存储。
func WithVectorStore(vs vectorstore.VectorStore) Option {
	return func(dk *BuiltinKnowledge) {
		dk.vectorStore = vs
	}
}

// WithEmbedder sets the embedder for generating document embeddings.
// WithEmbedder 设置生成文档嵌入向量的嵌入器。
func WithEmbedder(e embedder.Embedder) Option {
	return func(dk *BuiltinKnowledge) {
		dk.embedder = e
	}
}

// WithEnableSourceSync sets the enable source sync.
// WithEnableSourceSync 控制是否启用知识源同步。
func WithEnableSourceSync(enable bool) Option {
	return func(dk *BuiltinKnowledge) {
		dk.enableSourceSync = enable
	}
}

// WithQueryEnhancer sets a custom query enhancer (optional).
// WithQueryEnhancer 设置可选的自定义查询增强器。
func WithQueryEnhancer(qe query.Enhancer) Option {
	return func(dk *BuiltinKnowledge) {
		dk.queryEnhancer = qe
	}
}

// WithReranker sets a custom reranker (optional).
// WithReranker 设置可选的自定义重排器。
func WithReranker(r reranker.Reranker) Option {
	return func(dk *BuiltinKnowledge) {
		dk.reranker = r
	}
}

// WithRetriever sets a custom retriever (optional).
// WithRetriever 设置可选的自定义检索器。
func WithRetriever(r retriever.Retriever) Option {
	return func(dk *BuiltinKnowledge) {
		dk.retriever = r
	}
}

// WithSources sets the knowledge sources.
// WithSources 设置知识源。
func WithSources(sources []source.Source) Option {
	return func(dk *BuiltinKnowledge) {
		dk.sources = sources
	}
}

// LoadProgressEvent carries structured progress information emitted during Load.
// It is delivered to the callback registered via WithLoadProgressCallback.
//
// For concurrent loading the callback may be invoked from multiple goroutines
// concurrently; the order of events across different sources is not guaranteed.
// Callers must synchronise any shared state accessed inside the callback.
//
// An event is always in exactly one of three states:
//
//	Done=false, Err=nil  — normal progress update for a source.
//	Done=false, Err≠nil  — a source encountered an error.
//	Done=true,  Err=nil  — the entire Load operation finished successfully.
//
// The combination Done=true with Err≠nil never occurs.
// LoadProgressEvent 携带 Load 产生的结构化进度，由 WithLoadProgressCallback 注册的回调接收。并发导入时，多个 goroutine 可能同时调用回调，不保证不同源的事件顺序；调用方必须同步回调访问的共享状态。事件只有三种状态：Done=false 且 Err=nil 表示正常进度；Done=false 且 Err 非空表示某个源失败；Done=true 且 Err=nil 表示整个导入成功。Done=true 与 Err 非空不会同时出现。
type LoadProgressEvent struct {
	// SourceNames lists all source names involved in the current Load call.
	// The slice is determined once at the start of Load and is the same for
	// every event, regardless of which source triggered it.
	// SourceNames 列出本次 Load 涉及的所有源，开始时确定，每个事件共享同一份列表。
	SourceNames []string `desc:"本次导入涉及的全部知识源名称"`
	// SourceName is the name of the source being loaded.
	// SourceName 是正在导入的源名称。
	SourceName string `desc:"当前事件所属的知识源名称"`
	// SourceProcessed is the number of documents processed so far within this source.
	// SourceProcessed 是此源已处理的文档数。
	SourceProcessed int `desc:"当前源已处理的文档数"`
	// SourceTotal is the total number of documents in this source.
	// SourceTotal 是此源的文档总数。
	SourceTotal int `desc:"当前源的文档总数"`
	// SourceElapsed is the time elapsed since the source started loading.
	// SourceElapsed 是此源开始导入以来的耗时。
	SourceElapsed time.Duration `desc:"当前源已耗时长"`
	// SourceETA is the estimated time remaining for this source.
	// It may be zero when the estimate is not available (e.g. at the very start).
	// SourceETA 是此源的预计剩余时间；无法估算时（例如刚开始）可能为零。
	SourceETA time.Duration `desc:"当前源预计剩余时间"`
	// Total is the cumulative number of documents processed across all
	// sources so far. It increases monotonically throughout the entire Load call.
	// Total 是所有源累计处理的文档数，在整次 Load 中单调递增。
	Total int `desc:"所有源累计已处理的文档数"`
	// TotalElapsed is the wall-clock time elapsed since the Load call started.
	// TotalElapsed 是整次 Load 开始以来的实际耗时。
	TotalElapsed time.Duration `desc:"本次导入经过的实际时长"`
	// Done is true when the entire Load operation has finished successfully.
	// When Done is true, all sources have been fully processed and the event
	// serves as a final notification. Err will be nil in this case.
	// Done 表示整个 Load 已成功完成。为 true 时所有源均已处理完毕，此事件是最终通知，Err 为 nil。
	Done bool `desc:"是否已成功完成整次导入"`
	// Err is non-nil when a source encounters an error during loading.
	// SourceName indicates which source failed. The Load call itself will
	// still return the error; this field allows the callback to update its
	// display immediately (e.g. mark the source as failed).
	// Err 表示导入过程中某个源遇到的错误，SourceName 标识失败的源。Load 仍会返回错误，该字段可让回调立即更新状态。
	Err error `desc:"当前源导入遇到的错误"`
}

// LoadProgressCallback is the callback signature for load progress events.
// ctx is the same context passed to Load.
// LoadProgressCallback 是导入进度回调的签名；ctx 与传给 Load 的上下文相同。
type LoadProgressCallback func(ctx context.Context, event LoadProgressEvent)

// loadConfig holds the configuration for load behavior.
// loadConfig 保存导入配置。
type loadConfig struct {
	showProgress       bool                 `desc:"是否记录进度日志"`
	progressStepSize   int                  `desc:"每个源达到报告边界所处理的文档数"`
	showStats          bool                 `desc:"是否记录导入统计日志"`
	srcParallelism     int                  `desc:"并行导入的知识源数量上限"`
	docParallelism     int                  `desc:"每个源并发处理的文档数或批次数上限"`
	embeddingBatchSize int                  `desc:"单次嵌入请求包含的最大文档数"`
	recreate           bool                 `desc:"是否在导入前清空并重建向量存储"`
	progressCallback   LoadProgressCallback `desc:"接收结构化导入进度的回调"`
}

// LoadOption represents a functional option for configuring load behavior.
// LoadOption 是配置导入行为的函数式选项。
type LoadOption func(*loadConfig)

// WithShowProgress enables or disables progress logging during load.
// WithShowProgress 控制导入时是否记录进度日志。
func WithShowProgress(show bool) LoadOption {
	return func(lc *loadConfig) {
		lc.showProgress = show
	}
}

// WithProgressStepSize sets the granularity of progress updates: a source
// reports an update every stepSize documents and when it completes. A value
// <= 0 reports every update.
//
// When embedding batching is active (see WithEmbeddingBatchSize) a single
// update can advance the count by a whole batch. A batch that crosses one or
// more boundaries then triggers at most one update, carrying the number of
// documents actually processed rather than a multiple of stepSize, so an
// update is not dropped for landing between boundaries.
// WithProgressStepSize 设置进度报告粒度：每个源每处理 stepSize 篇文档以及完成时报告进度；值小于或等于零时报告每次更新。批量嵌入一次可能推进整批文档；即使跨过多个报告边界，也最多发送一次更新，报告实际已处理数，而不是 stepSize 的倍数。
func WithProgressStepSize(stepSize int) LoadOption {
	return func(lc *loadConfig) {
		lc.progressStepSize = stepSize
	}
}

// WithShowStats enables or disables statistics logging during load.
// By default statistics are shown.
// WithShowStats 控制导入时是否记录统计信息，默认开启。
func WithShowStats(show bool) LoadOption {
	return func(lc *loadConfig) {
		lc.showStats = show
	}
}

// WithSourceConcurrency configures how many sources can be loaded in parallel.
// A value = 1 means sequential processing.
// The default is min(4, len(sources)) when value is not specified (=0).
// WithSourceConcurrency 设置并行导入的源数量。值为 1 时按顺序处理，为 0 时默认取 4 与源数量中的较小值。
func WithSourceConcurrency(n int) LoadOption {
	return func(lc *loadConfig) {
		lc.srcParallelism = n
	}
}

// WithDocConcurrency configures how many documents per source can be processed
// concurrently.
// A value = 1 means sequential processing.
// The default is runtime.NumCPU() when value is not specified (=0).
//
// When embedding batching is active (see WithEmbeddingBatchSize), the unit of
// work is a batch rather than a single document, so this value bounds the
// number of concurrent batches and up to n*batchSize documents may be in
// flight at once.
// WithDocConcurrency 设置每个源内并发处理的文档数。值为 1 时顺序处理，值为 0 时默认取 runtime.NumCPU()。启用批量嵌入时，以批次为并发单位，最多可同时处理 n×batchSize 篇文档。
func WithDocConcurrency(n int) LoadOption {
	return func(lc *loadConfig) {
		lc.docParallelism = n
	}
}

// WithEmbeddingBatchSize sets the maximum number of documents whose embeddings
// are requested in a single call to a BatchEmbedder, reducing the number of
// embedding requests for a source of N documents from N to ceil(N/n).
//
// A batch never spans sources, because each source is loaded as an
// independent unit of work. Loading sources of N1..Nk documents therefore
// issues the sum of ceil(Ni/n) requests, which is ceil(N/n) for a single
// source and stays at k requests for k sources of one document each.
//
// Batching is off by default. Values <= 1 keep the per-document request path.
// It also stays off, without an error, when the configured embedder does not
// implement embedder.BatchEmbedder, when no embedder is configured (remote
// embedding vector stores), or when source sync is enabled via
// WithEnableSourceSync; in those cases loading behaves exactly as before.
//
// A batch is embedded and validated as a whole before any vector is written,
// so an invalid response stores no documents from that batch. A failed batch
// is not retried as individual requests, although an embedder may retry the
// batch as a whole exactly as it may retry a per-document request, so the
// counts above are the requests loading issues rather than the attempts that
// reach the provider. The caller is responsible for choosing a value within
// the provider's per-request input, token, and payload limits.
//
// This option controls embedding request grouping only; it is independent of
// WithSourceConcurrency and WithDocConcurrency.
// WithEmbeddingBatchSize 设置单次 BatchEmbedder 请求包含的最大文档数。文档数为 N 的单个源需要 ceil(N/n) 次请求；批次不得跨源，多源的请求数为各源分别向上取整后相加。默认关闭；取值不大于 1、嵌入器不支持批处理、未配置嵌入器或已开启源同步时，仍使用原导入路径，不报错。整批生成并验证通过后才写入向量，响应无效时整批不写入；失败时不会拆成单篇重试，但嵌入器可以重试整批，因此上述数量指逻辑请求数而非服务端实际收到的尝试次数。批大小应符合供应商的输入数、令牌和载荷限制。此选项只控制分组，不控制源或文档的并发数。
func WithEmbeddingBatchSize(n int) LoadOption {
	return func(lc *loadConfig) {
		lc.embeddingBatchSize = n
	}
}

// WithRecreate recreates the vector store before loading documents, be careful to use this option.
// ATTENTION! This option will delete all documents from the vector store and recreate it.
// WithRecreate 在导入前重建向量存储。注意：会删除向量存储中的全部文档。
func WithRecreate(recreate bool) LoadOption {
	return func(lc *loadConfig) {
		lc.recreate = recreate
	}
}

// WithLoadProgressCallback registers a callback that is invoked at each progress
// boundary during Load, following the same step-size granularity as
// WithProgressStepSize (default: every 10 documents per source).
//
// The callback receives a LoadProgressEvent with structured fields (SourceName,
// Processed, Total, Elapsed, ETA) and can be used to drive UIs, metrics, or
// any other observability integration without parsing log output.
//
// When used together with WithShowProgress(true) (the default), both the log
// output and the callback are emitted; they are fully independent.
//
// For concurrent loading (WithSourceConcurrency > 1 or WithDocConcurrency > 1)
// the callback may be invoked from multiple goroutines concurrently. The order
// of events across different sources is not guaranteed. Callers must synchronise
// any shared state accessed inside the callback.
// WithLoadProgressCallback 注册 Load 的结构化进度回调，按 WithProgressStepSize 的粒度触发，默认每个源每处理 10 篇文档报告一次。可将事件用于界面、指标或其他观测集成，无需解析日志。回调与进度日志互相独立，可以同时启用。并发导入时，多个 goroutine 可能同时触发回调，不保证跨源顺序；调用方须同步访问共享状态。
func WithLoadProgressCallback(cb LoadProgressCallback) LoadOption {
	return func(lc *loadConfig) {
		lc.progressCallback = cb
	}
}

type showDocumentInfoConfig struct {
	ids        []string       `desc:"要查询的文档 ID"`
	filter     map[string]any `desc:"筛选文档信息的条件"`
	sourceName string         `desc:"限定文档所属的知识源名称"`
}

// ShowDocumentInfoOption represents a functional option for configuring show document info behavior.
// ShowDocumentInfoOption 是配置文档信息查询的函数式选项。
type ShowDocumentInfoOption func(*showDocumentInfoConfig)

// WithShowDocumentInfoIDs sets the document ids to show.
// WithShowDocumentInfoIDs 指定要查询的文档 ID。
func WithShowDocumentInfoIDs(ids []string) ShowDocumentInfoOption {
	return func(s *showDocumentInfoConfig) {
		s.ids = ids
	}
}

// WithShowDocumentInfoFilter sets the filter for the document info.
// WithShowDocumentInfoFilter 设置文档信息的过滤条件。
func WithShowDocumentInfoFilter(filter map[string]any) ShowDocumentInfoOption {
	return func(s *showDocumentInfoConfig) {
		s.filter = filter
	}
}

// WithShowDocumentInfoSourceName sets the source name for the document info.
// WithShowDocumentInfoSourceName 按知识源名称筛选文档信息。
func WithShowDocumentInfoSourceName(sourceName string) ShowDocumentInfoOption {
	return func(s *showDocumentInfoConfig) {
		s.sourceName = sourceName
	}
}
