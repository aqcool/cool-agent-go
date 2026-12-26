// Package knowledge provides the default implementation of the Knowledge interface.
// knowledge 包提供 Knowledge 接口的默认实现。
package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/internal/loader"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/reranker/topk"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/panjf2000/ants/v2"
)

// defaultSizeBuckets defines size boundaries (bytes) used for document
// size statistics.
// 文档大小统计的分桶边界，单位为字节。
var defaultSizeBuckets = []int{256, 512, 1024, 2048, 4096, 8192}

// Concurrency tuning defaults.
// 并发参数的默认值。
const (
	// maxDefaultSourceParallel limits how many sources we process in parallel
	// when the caller does not specify an explicit value.
	// 调用方未指定并发数时，限制同时处理的知识源数量。
	maxDefaultSourceParallel = 4
)

// BuiltinKnowledge implements the Knowledge interface with a built-in retriever.
// 通过内置检索器实现知识库接口。
type BuiltinKnowledge struct {
	knowStore     store.Store             `desc:"知识库业务存储"`
	vectorStore   vectorstore.VectorStore `desc:"向量存储"`
	embedder      embedder.Embedder       `desc:"文本嵌入器"`
	retriever     retriever.Retriever     `desc:"文档检索器"`
	queryEnhancer query.Enhancer          `desc:"查询增强器"`
	reranker      reranker.Reranker       `desc:"结果重排器"`
	sources       []source.Source         `desc:"知识源列表"`

	// incremental sync related fields
	// 增量同步所需的字段。
	// cached document info grouped by URI, generated from vectorMetadata
	// 从向量元数据提取并按 URI 分组缓存的文档信息。
	cacheURIInfo map[string][]BuiltinDocumentInfo `desc:"按 URI 缓存的文档信息"`
	// cached document info grouped by source name, generated from vectorMetadata
	// 从向量元数据提取并按源名称分组缓存的文档信息。
	cacheSourceInfo map[string][]BuiltinDocumentInfo `desc:"按知识源缓存的文档信息"`
	// cached vectorstore metadata
	// 缓存的向量存储元数据。
	cacheMetaInfo map[string]BuiltinDocumentInfo `desc:"元数据缓存"`
	// processed doc IDs, used to avoid duplicate processing and cleanup orphan documents
	// 记录已处理的文档标识，用于去重和清理失去来源的文档。
	processedDocIDs sync.Map `desc:"已处理文档的 ID 集合"`
	// processing doc IDs, used to avoid duplicate processing
	// 记录正在处理的文档标识，防止重复处理。
	processingDocIDs sync.Map `desc:"正在处理的文档 ID 集合"`
	// mutex for make consistent of read and write processingDocIDs
	// 保护处理中标识集合的读写一致性。
	processingIDMu sync.Mutex `desc:"保护处理中 ID 的互斥锁"`
	// enable source sync, if true, will keep document in vectorstore be synced with source
	// 启用后，使向量存储中的文档与知识源保持同步。
	enableSourceSync bool `desc:"是否启用源同步"`
	// mutex for make sequence of data operations
	// 按顺序执行数据操作的互斥锁。
	dataOperationMu sync.RWMutex `desc:"串行化数据变更的锁"`
}

// BuiltinDocumentInfo stores the basic information of a document for incremental sync
// 保存增量同步所需的基本文档信息。
type BuiltinDocumentInfo struct {
	DocumentID string         `desc:"文档标识"`
	SourceName string         `desc:"知识源名称"`
	ChunkIndex int            `desc:"分块索引"`
	URI        string         `desc:"资源标识符"`
	AllMeta    map[string]any `desc:"全部元数据"`
}

// convertMetaToDocumentInfo converts a vectorstore document metadata to a DocumentInfo
// 将向量存储中的文档元数据转换为文档信息。
func convertMetaToDocumentInfo(docID string, meta *vectorstore.DocumentMetadata) BuiltinDocumentInfo {
	uri, hasURI := meta.Metadata[source.MetaURI].(string)
	sourceName, hasSource := meta.Metadata[source.MetaSourceName].(string)
	chunkIndex, hasChunkIndex := meta.Metadata[source.MetaChunkIndex]
	if !hasURI {
		log.Debugf("URI not found in metadata, setting to empty string")
		uri = ""
	}
	if !hasSource {
		log.Debugf("source name not found in metadata, setting to empty string")
		sourceName = ""
	}
	if !hasChunkIndex {
		log.Debugf("chunk index not found in metadata, setting to 0")
		chunkIndex = 0
	}
	chunkIndexInt, ok := convertToInt(chunkIndex)
	if !ok {
		log.Debugf("chunk index is not an integer, setting to 0")
		chunkIndexInt = 0
	}
	docInfo := BuiltinDocumentInfo{
		DocumentID: docID,
		SourceName: sourceName,
		ChunkIndex: chunkIndexInt,
		URI:        uri,
		AllMeta:    meta.Metadata,
	}
	return docInfo
}

// New creates a new BuiltinKnowledge instance with the given options.
// 根据给定选项创建内置知识库。
func New(opts ...Option) *BuiltinKnowledge {
	dk := &BuiltinKnowledge{}

	// Apply options.
	// 应用配置选项。
	for _, opt := range opts {
		opt(dk)
	}

	// Create built-in retriever if not provided.
	// 未指定检索器时创建内置检索器。
	if dk.retriever == nil {
		// Use defaults if not specified.
		// 未指定时采用默认值。
		if dk.queryEnhancer == nil {
			dk.queryEnhancer = query.NewPassthroughEnhancer()
		}
		if dk.reranker == nil {
			dk.reranker = topk.New()
		}

		dk.retriever = retriever.New(
			retriever.WithEmbedder(dk.embedder),
			retriever.WithVectorStore(dk.vectorStore),
			retriever.WithQueryEnhancer(dk.queryEnhancer),
			retriever.WithReranker(dk.reranker),
		)
	}
	return dk
}

// KnowStore 返回实例绑定的知识库业务存储。未注入时返回 nil。
func (dk *BuiltinKnowledge) KnowStore() store.Store {
	return dk.knowStore
}

// Sources returns a shallow copy of the configured sources. It is primarily
// used by tool-layer helpers that need source-level context such as repository
// descriptions, without relying on per-chunk metadata.
// 返回已配置知识源列表的浅拷贝，供工具层获取仓库说明等源级上下文，不依赖单个分块的元数据。
func (dk *BuiltinKnowledge) Sources() []source.Source {
	dk.dataOperationMu.RLock()
	defer dk.dataOperationMu.RUnlock()
	return slices.Clone(dk.sources)
}

// ShowDocumentInfo shows the document info from the vector store.
// 查看向量存储中的文档信息。
func (dk *BuiltinKnowledge) ShowDocumentInfo(
	ctx context.Context,
	opts ...ShowDocumentInfoOption,
) ([]BuiltinDocumentInfo, error) {
	dk.dataOperationMu.RLock()
	defer dk.dataOperationMu.RUnlock()

	if dk.vectorStore == nil {
		return nil, fmt.Errorf("vector store not configured")
	}

	config := &showDocumentInfoConfig{}
	for _, opt := range opts {
		opt(config)
	}
	filter := map[string]any{}
	if config.filter != nil {
		filter = config.filter
	}
	if config.sourceName != "" {
		filter[source.MetaSourceName] = config.sourceName
	}
	allMetadata, err := dk.vectorStore.GetMetadata(
		ctx,
		vectorstore.WithGetMetadataFilter(filter),
		vectorstore.WithGetMetadataIDs(config.ids),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get metadata: %w", err)
	}

	docInfos := make([]BuiltinDocumentInfo, 0, len(allMetadata))
	for docID := range allMetadata {
		meta := allMetadata[docID]
		docInfo := convertMetaToDocumentInfo(docID, &meta)
		docInfos = append(docInfos, docInfo)
	}
	return docInfos, nil
}

// AddSource adds a source to the knowledge base.
// 向知识库添加知识源。
func (dk *BuiltinKnowledge) AddSource(ctx context.Context, src source.Source, opts ...LoadOption) error {
	dk.dataOperationMu.Lock()
	defer dk.dataOperationMu.Unlock()

	if src == nil {
		return fmt.Errorf("source cannot be nil")
	}

	// check if source already exists
	// 检查知识源是否已存在。
	for _, dkSrc := range dk.sources {
		if src.Name() == dkSrc.Name() {
			return fmt.Errorf("source with name %s already exists", src.Name())
		}
	}
	if dk.enableSourceSync {
		if err := dk.refreshSourceDocInfo(ctx, src.Name()); err != nil {
			return fmt.Errorf("failed to update vector store metadata: %w", err)
		}
	}
	config := dk.buildLoadConfig(1, opts...)
	if err := dk.loadSourceInternal(ctx, []source.Source{src}, config); err != nil {
		return fmt.Errorf("failed to load source: %w", err)
	}
	if dk.enableSourceSync {
		if err := dk.refreshSourceDocInfo(ctx, src.Name()); err != nil {
			return fmt.Errorf("failed to update vector store metadata: %w", err)
		}
	}
	dk.sources = append(dk.sources, src)
	return nil
}

// ReloadSource reloads the source to the knowledge base.
// 重新将指定源导入知识库。
func (dk *BuiltinKnowledge) ReloadSource(ctx context.Context, src source.Source, opts ...LoadOption) error {
	dk.dataOperationMu.Lock()
	defer dk.dataOperationMu.Unlock()

	if src == nil {
		return fmt.Errorf("source cannot be nil")
	}

	// Find the source by name
	// 按名称查找知识源。
	sourceName := src.Name()
	var oldSource source.Source

	// find and remove old source from sources list
	// 从源列表中找到并移除旧源。
	for i, existingSource := range dk.sources {
		if existingSource.Name() == sourceName {
			oldSource = existingSource
			dk.sources = append(dk.sources[:i], dk.sources[i+1:]...)
			break
		}
	}
	if oldSource == nil {
		return fmt.Errorf("source with name %s not found", sourceName)
	}

	config := dk.buildLoadConfig(1, opts...)
	if dk.enableSourceSync {
		err := dk.syncReloadSource(ctx, src, sourceName, config)
		if err != nil {
			return err
		}
	} else {
		err := dk.reloadSource(ctx, src, sourceName, config)
		if err != nil {
			return err
		}
	}

	// Add the new source to the sources list
	// 将新源加入列表。
	dk.sources = append(dk.sources, src)
	return nil
}

// syncReloadSource reloads a source using incremental sync strategy
// 通过增量同步重新导入知识源。
func (dk *BuiltinKnowledge) syncReloadSource(
	ctx context.Context,
	oldSource source.Source,
	sourceName string,
	config *loadConfig,
) error {
	log.InfofContext(ctx, "Reloading source %s with incremental sync", sourceName)

	// refresh DocumentInfo by source name
	// 按源名称刷新文档信息。
	if err := dk.refreshSourceDocInfo(ctx, sourceName); err != nil {
		return fmt.Errorf("failed to update vector store metadata: %w", err)
	}
	// mark source unprocessed
	// 将该源标记为尚未处理。
	dk.markSourceUnprocessed(sourceName)

	// Load source with incremental sync
	// 以增量方式导入知识源。
	if err := dk.loadSourceInternal(ctx, []source.Source{oldSource}, config); err != nil {
		return fmt.Errorf("failed to reload source %s: %w", sourceName, err)
	}

	// Cleanup orphan documents
	// 清理已经失去来源的文档。
	if err := dk.cleanupOrphanDocuments(ctx); err != nil {
		log.WarnfContext(ctx,
			"Failed to cleanup orphan documents after reloading source %s: %v", sourceName, err)
	}

	// refresh DocumentInfo to load latest document info
	// 刷新缓存以取得最新文档信息。
	if err := dk.refreshSourceDocInfo(ctx, sourceName); err != nil {
		return fmt.Errorf("failed to update vector store metadata: %w", err)
	}

	log.InfofContext(ctx, "Successfully reloaded source %s with sync", sourceName)
	return nil
}

// reloadSource reloads a source using direct delete and reload strategy
// 先删除原有文档，再重新导入知识源。
func (dk *BuiltinKnowledge) reloadSource(
	ctx context.Context,
	targetSource source.Source,
	sourceName string,
	config *loadConfig,
) error {
	log.InfofContext(ctx, "Reloading source %s with direct delete and add", sourceName)

	filter := map[string]any{
		source.MetaSourceName: sourceName,
	}
	// Delete existing documents
	// 删除已有文档。
	if err := dk.vectorStore.DeleteByFilter(ctx, vectorstore.WithDeleteFilter(filter)); err != nil {
		return fmt.Errorf("failed to delete existing documents for source %s: %w", sourceName, err)
	}

	// Load source
	// 导入知识源。
	if err := dk.loadSourceInternal(ctx, []source.Source{targetSource}, config); err != nil {
		return fmt.Errorf("failed to reload source %s: %w", sourceName, err)
	}

	log.InfofContext(ctx, "Successfully reloaded source %s directly", sourceName)
	return nil
}

// loadSourceInternal loads sources with proper concurrency handling
// 按并发配置导入各知识源。
func (dk *BuiltinKnowledge) loadSourceInternal(ctx context.Context, sources []source.Source, config *loadConfig) error {
	dk.processingDocIDs = sync.Map{}
	defer func() {
		// reset processingDocIDs after loading sources
		// 导入结束后重置处理中的文档标识集合。
		dk.processingDocIDs = sync.Map{}
	}()

	plan := dk.resolveBatchPlan(ctx, config)
	if config.srcParallelism > 1 || config.docParallelism > 1 {
		_, err := dk.loadConcurrent(ctx, config, plan, sources)
		return err
	}
	_, err := dk.loadSequential(ctx, config, plan, sources)
	return err
}

// RemoveSource removes a source from the knowledge base by name.
// 按名称从知识库移除知识源。
func (dk *BuiltinKnowledge) RemoveSource(ctx context.Context, sourceName string) error {
	dk.dataOperationMu.Lock()
	defer dk.dataOperationMu.Unlock()

	// Find and remove source from sources list
	// 在源列表中找到并移除目标源。
	var targetSource source.Source
	var sourceIndex int = -1
	for i, src := range dk.sources {
		if src.Name() == sourceName {
			targetSource = src
			sourceIndex = i
			break
		}
	}
	if targetSource == nil {
		return fmt.Errorf("source with name %s not found", sourceName)
	}

	// Create filter for source documents
	// 创建筛选该源文档的条件。
	filter := map[string]any{
		source.MetaSourceName: sourceName,
	}

	// Delete documents from vector store by source name filter
	// 按源名称从向量存储删除文档。
	if err := dk.vectorStore.DeleteByFilter(ctx, vectorstore.WithDeleteFilter(filter)); err != nil {
		return fmt.Errorf("failed to delete documents from vector store: %w", err)
	}

	if dk.enableSourceSync {
		dk.markSourceUnprocessed(sourceName)
		if err := dk.refreshSourceDocInfo(ctx, sourceName); err != nil {
			return fmt.Errorf("failed to update vector store metadata: %w", err)
		}
	}
	dk.sources = append(dk.sources[:sourceIndex], dk.sources[sourceIndex+1:]...)
	return nil
}

// Load loads one or more source
// 导入一个或多个知识源。
func (dk *BuiltinKnowledge) Load(ctx context.Context, opts ...LoadOption) error {
	dk.dataOperationMu.Lock()
	defer dk.dataOperationMu.Unlock()

	if dk.vectorStore == nil {
		return fmt.Errorf("vector store not configured")
	}
	config := dk.buildLoadConfig(len(dk.sources), opts...)

	if config.recreate {
		if err := dk.loadWithRecreate(ctx, config); err != nil {
			return fmt.Errorf("failed to load with recreate: %w", err)
		}
		return nil
	}

	if err := dk.load(ctx, config); err != nil {
		return fmt.Errorf("failed to load with sync: %w", err)
	}
	return nil
}

func (dk *BuiltinKnowledge) loadWithRecreate(ctx context.Context, config *loadConfig) error {
	// clear vector store data
	// 清空向量存储中的数据。
	count, err := dk.vectorStore.Count(ctx)
	if err != nil {
		return fmt.Errorf("failed to count documents in vector store: %w", err)
	}

	log.InfofContext(ctx, "Recreating vector store, deleting %d documents", count)
	if err := dk.vectorStore.DeleteByFilter(ctx, vectorstore.WithDeleteAll(true)); err != nil {
		return fmt.Errorf("failed to flush vector store: %w", err)
	}

	if dk.enableSourceSync {
		dk.clearVectorStoreMetadata()
	}

	if err := dk.loadSourceInternal(ctx, dk.sources, config); err != nil {
		return fmt.Errorf("failed to load source: %w", err)
	}

	if dk.enableSourceSync {
		if err := dk.refreshAllDocInfo(ctx); err != nil {
			return fmt.Errorf("failed to prepare incremental sync: %w", err)
		}
	}
	return nil
}

func (dk *BuiltinKnowledge) load(ctx context.Context, config *loadConfig) error {
	if dk.enableSourceSync {
		dk.processedDocIDs = sync.Map{}
		if err := dk.refreshAllDocInfo(ctx); err != nil {
			return fmt.Errorf("failed to prepare incremental sync: %w", err)
		}
	}

	if err := dk.loadSourceInternal(ctx, dk.sources, config); err != nil {
		return fmt.Errorf("failed to load source: %w", err)
	}

	if dk.enableSourceSync {
		if err := dk.cleanupOrphanDocuments(ctx); err != nil {
			return fmt.Errorf("failed to cleanup orphan documents: %w", err)
		}
		if err := dk.refreshAllDocInfo(ctx); err != nil {
			return fmt.Errorf("failed to update vector store metadata: %w", err)
		}
	}
	return nil
}

// loadSourcesSequential loads sources sequentially
// 依次导入各知识源。
func (dk *BuiltinKnowledge) loadSequential(
	ctx context.Context,
	config *loadConfig,
	plan batchPlan,
	sources []source.Source) ([]string, error) {
	// Timing variables.
	// 记录各阶段的时间。
	startTime := time.Now()

	// Initialise statistics helpers.
	// 初始化统计工具。
	sizeBuckets := defaultSizeBuckets

	totalSources := len(sources)
	log.InfofContext(ctx, "Starting knowledge base loading with %d sources", totalSources)

	sourceNames := make([]string, 0, totalSources)
	for _, s := range sources {
		sourceNames = append(sourceNames, s.Name())
	}

	var allAddedIDs []string
	var processedDocs int
	reporter := newLoadReporter(config, sourceNames, startTime, sizeBuckets, func() int { return processedDocs })
	defer reporter.Close()

	for i, src := range sources {
		sourceName := src.Name()
		sourceType := src.Type()
		log.InfofContext(ctx, "Loading source %d/%d: %s (type: %s)",
			i+1, totalSources, sourceName, sourceType)

		docs, err := src.ReadDocuments(ctx)
		if err != nil {
			log.ErrorfContext(ctx, "Failed to read documents from source %s: %v",
				sourceName, err)
			reporter.Error(ctx, LoadProgressEvent{SourceName: sourceName}, err)
			return nil, fmt.Errorf("failed to read documents from source %s: %w", sourceName, err)
		}

		log.InfofContext(ctx, "Fetched %d document(s) from source %s", len(docs), sourceName)

		// Per-source statistics.
		// 按知识源统计。
		srcStats := loader.NewStats(sizeBuckets)
		for _, d := range docs {
			sz := len(d.Content)
			srcStats.Add(sz, sizeBuckets)
			reporter.RecordStat(sz)
		}

		if config.showStats {
			log.InfofContext(ctx, "Statistics for source %s:", sourceName)
			srcStats.Log(sizeBuckets)
		}

		log.InfofContext(ctx, "Start embedding & storing documents from source %s...", sourceName)

		// srcStartTime tracks only the embed+store phase, so that Elapsed and ETA
		// in progress events and logs reflect actual indexing throughput rather than
		// including the (often slow) ReadDocuments I/O time.
		// 只计算生成嵌入和写入存储的时间，避免读文档的 I/O 耗时影响进度日志中的耗时及剩余时间估算。
		srcStartTime := time.Now()

		// step is 1 unless embedding batching is active, in which case each
		// iteration embeds and stores a whole batch.
		// 默认每次处理一篇；开启批量嵌入后，每次为整批文档生成并存储向量。
		step := plan.size
		for start := 0; start < len(docs); start += step {
			end := min(start+step, len(docs))
			batch := docs[start:end]

			stored, err := dk.processBatch(ctx, plan, batch, src)
			if err != nil {
				log.ErrorfContext(ctx, "Failed to add document from source %s: %v",
					sourceName, err)
				// A batch keeps the writes it completed before the failure, so
				// they count towards the load total, and the event counts them
				// rather than reporting the batch start.
				// 即使批次失败，先前成功的写入仍会保留。总数及进度事件应计入这些文档，而不是停在批次起点。
				processedDocs += stored
				reporter.Error(ctx, LoadProgressEvent{
					SourceName:      sourceName,
					SourceProcessed: start + stored,
					SourceTotal:     len(docs),
					SourceElapsed:   time.Since(srcStartTime),
				}, err)
				return nil, fmt.Errorf("failed to add document from source %s: %w", sourceName, err)
			}

			for _, doc := range batch {
				allAddedIDs = append(allAddedIDs, doc.ID)
				processedDocs++
			}

			srcProcessed := end
			totalSrc := len(docs)
			etaSrc := calcETA(srcStartTime, srcProcessed, totalSrc)
			elapsedSrc := time.Since(srcStartTime)
			reporter.Progress(ctx, start, LoadProgressEvent{
				SourceName:      sourceName,
				SourceProcessed: srcProcessed,
				SourceTotal:     totalSrc,
				SourceElapsed:   elapsedSrc,
				SourceETA:       etaSrc,
			})
		}
		log.InfofContext(ctx, "Successfully loaded source %s", sourceName)
	}

	elapsedTotal := time.Since(startTime)
	log.InfofContext(ctx, "Knowledge base loading completed in %s (%d sources)",
		elapsedTotal, totalSources)

	reporter.Done(ctx)
	return allAddedIDs, nil
}

// loadSourcesConcurrent loads sources concurrently
// 并发导入知识源。
func (dk *BuiltinKnowledge) loadConcurrent(
	ctx context.Context,
	config *loadConfig,
	plan batchPlan,
	sources []source.Source) ([]string, error) {
	// Create worker pool for source processing
	// 创建处理知识源的工作池。
	srcPool, err := ants.NewPool(config.srcParallelism)
	if err != nil {
		return nil, fmt.Errorf("failed to create source worker pool: %w", err)
	}
	defer srcPool.Release()

	// Create worker pool for document processing
	// 创建处理文档的工作池。
	docPool, err := ants.NewPool(config.docParallelism)
	if err != nil {
		return nil, fmt.Errorf("failed to create document worker pool: %w", err)
	}
	defer docPool.Release()

	var wg sync.WaitGroup
	var allAddedIDs []string
	var mu sync.Mutex
	errCh := make(chan error, len(sources))
	var globalProcessed atomic.Int64
	loadStartTime := time.Now()
	sizeBuckets := defaultSizeBuckets

	sourceNames := make([]string, 0, len(sources))
	for _, s := range sources {
		sourceNames = append(sourceNames, s.Name())
	}

	reporter := newLoadReporter(config, sourceNames, loadStartTime, sizeBuckets,
		func() int { return int(globalProcessed.Load()) })
	defer reporter.Close()

	for i, src := range sources {
		wg.Add(1)
		// Capture loop variables for the closure to avoid race conditions
		// 为闭包捕获本轮循环变量，避免数据竞争。
		srcIdx := i
		source := src
		err := srcPool.Submit(func() {
			defer wg.Done()
			sourceName := source.Name()
			sourceType := source.Type()
			log.InfofContext(ctx, "Loading source %d/%d: %s (type: %s)",
				srcIdx+1, len(sources), sourceName, sourceType)
			docs, err := source.ReadDocuments(ctx)
			if err != nil {
				reporter.Error(ctx, LoadProgressEvent{SourceName: sourceName}, err)
				errCh <- fmt.Errorf("failed to read documents from source %s: %w", sourceName, err)
				return
			}
			log.InfofContext(ctx, "Fetched %d document(s) from source %s", len(docs), sourceName)
			processed, err := dk.processDocuments(ctx, docs, docPool, source, plan, &globalProcessed, reporter)
			if err != nil {
				reporter.Error(ctx, LoadProgressEvent{
					SourceName:      sourceName,
					SourceProcessed: processed,
					SourceTotal:     len(docs),
				}, err)
				errCh <- fmt.Errorf("failed to process documents for source %s: %w", sourceName, err)
				return
			}
			log.InfofContext(ctx, "Successfully loaded source %s", sourceName)

			// Collect document IDs
			// 收集文档标识。
			mu.Lock()
			for _, doc := range docs {
				allAddedIDs = append(allAddedIDs, doc.ID)
			}
			mu.Unlock()
		})
		if err != nil {
			wg.Done()
			errCh <- fmt.Errorf("failed to submit source processing task: %w", err)
		}
	}

	wg.Wait()
	close(errCh)

	// Check for any errors
	// 检查是否出现错误。
	for err := range errCh {
		if err != nil {
			return nil, err
		}
	}

	reporter.Done(ctx)

	return allAddedIDs, nil
}

// processDocuments embeds and stores all documents from a single source using
// document-level parallelism. When embedding batching is active the unit of
// work is a batch of up to plan.size documents rather than a single document.
// It returns the number of documents successfully processed and the first
// error encountered, if any.
// 并行生成并保存单个知识源的文档向量。开启批处理时每项工作最多包含 plan.size 篇文档，否则一次处理一篇。返回成功数量和遇到的首个错误。
func (dk *BuiltinKnowledge) processDocuments(
	ctx context.Context,
	docs []*document.Document,
	pool *ants.Pool,
	src source.Source,
	plan batchPlan,
	globalProcessed *atomic.Int64,
	reporter *loadReporter,
) (int, error) {
	var wgDoc sync.WaitGroup
	errCh := make(chan error, len(docs))
	var completedCount atomic.Int64
	startTime := time.Now()

	failPrefix := "add document"
	if plan.batching() {
		failPrefix = "add document batch"
	}

	processTask := func(batch []*document.Document) func() {
		return func() {
			defer wgDoc.Done()
			stored, err := dk.processBatch(ctx, plan, batch, src)
			if err != nil {
				// A batch keeps the writes it completed before the failure, so
				// they count towards the source and global totals, and towards
				// the statistics, before the event is reported. Leaving them
				// out of the statistics would report documents as processed
				// that the summary does not describe, and would suppress the
				// summary entirely when the first batch fails part-way.
				// 报告事件前，将失败批次中已写入的文档计入源内统计、全局计数和汇总。否则统计会与进度不符，首批部分失败时甚至不会输出汇总。
				for _, doc := range batch[:stored] {
					reporter.RecordStat(len(doc.Content))
				}
				processed := int(completedCount.Add(int64(stored)))
				globalProcessed.Add(int64(stored))
				reporter.Error(ctx, LoadProgressEvent{
					SourceName:      src.Name(),
					SourceProcessed: processed,
					SourceTotal:     len(docs),
					SourceElapsed:   time.Since(startTime),
				}, err)
				errCh <- fmt.Errorf("%s: %w", failPrefix, err)
				return
			}

			completed := int(completedCount.Add(int64(len(batch))))
			total := len(docs)
			globalProcessed.Add(int64(len(batch)))
			for _, doc := range batch {
				reporter.RecordStat(len(doc.Content))
			}

			elapsed := time.Since(startTime)
			var eta time.Duration
			if completed > 0 {
				eta = time.Duration(float64(elapsed) / float64(completed) * float64(total-completed))
			}
			reporter.Progress(ctx, completed-len(batch), LoadProgressEvent{
				SourceName:      src.Name(),
				SourceProcessed: completed,
				SourceTotal:     total,
				SourceElapsed:   elapsed,
				SourceETA:       eta,
			})
		}
	}

	// step is 1 unless embedding batching is active, in which case each pool
	// task embeds and stores a whole batch.
	// 默认每个任务处理一篇；启用批量嵌入时，每个任务生成并写入整批向量。
	step := plan.size
	for start := 0; start < len(docs); start += step {
		// Stop submitting further batches once the caller cancels. The
		// per-document path keeps its previous behaviour of submitting every
		// task regardless of cancellation.
		// 调用方取消后停止提交后续批次；逐篇路径保持原行为，不论是否取消都提交全部任务。
		if plan.batching() {
			if err := ctx.Err(); err != nil {
				errCh <- err
				break
			}
		}
		end := min(start+step, len(docs))
		wgDoc.Add(1)
		task := processTask(docs[start:end])
		if pool != nil {
			if err := pool.Submit(task); err != nil {
				wgDoc.Done()
				errCh <- fmt.Errorf("submit doc task: %w", err)
			}
		} else {
			task()
		}
	}

	wgDoc.Wait()
	close(errCh)

	processed := int(completedCount.Load())
	// Check for any errors
	// 检查是否出现错误。
	for err := range errCh {
		if err != nil {
			return processed, err
		}
	}
	return processed, nil
}

// buildLoadConfig creates a load configuration with defaults and applies the given options.
// 用默认值创建导入配置，再应用传入选项。
func (dk *BuiltinKnowledge) buildLoadConfig(sourceCount int, opts ...LoadOption) *loadConfig {
	// Apply load options with defaults.
	// 在默认配置上应用导入选项。
	config := &loadConfig{
		showProgress:     true,
		progressStepSize: 10,
		showStats:        true,
	}
	for _, opt := range opts {
		opt(config)
	}
	if config.srcParallelism == 0 {
		if sourceCount < maxDefaultSourceParallel {
			config.srcParallelism = sourceCount
		} else {
			config.srcParallelism = maxDefaultSourceParallel
		}
	}
	if config.docParallelism == 0 {
		config.docParallelism = runtime.NumCPU()
	}
	return config
}

// addDocumentWithSync adds a document to the knowledge base with incremental sync support.
// 按增量同步规则向知识库添加文档。
func (dk *BuiltinKnowledge) addDocumentWithSync(
	ctx context.Context,
	doc *document.Document,
	src source.Source,
) error {
	if !dk.enableSourceSync {
		return dk.addDocument(ctx, doc)
	}
	// check document metadata
	// 检查文档元数据。
	defer func() {
		dk.processingDocIDs.Delete(doc.ID)
	}()
	if err := dk.resetDocumentID(doc, src); err != nil {
		return fmt.Errorf("failed to check document metadata: %w", err)
	}
	// check if document should be processed
	// 判断是否需要处理文档。
	shouldProcess, err := dk.shouldProcessDocument(doc)
	if err != nil {
		return fmt.Errorf("failed to check if document should be processed: %w", err)
	}

	// if document should not be processed, skip
	// 无需处理时跳过。
	if !shouldProcess {
		return nil
	}

	// add document
	// 添加文档。
	if err := dk.addDocument(ctx, doc); err != nil {
		return fmt.Errorf("failed to add document: %w", err)
	}
	dk.processedDocIDs.Store(doc.ID, struct{}{})
	return nil
}

// addDocument adds a document to the knowledge base (internal method).
// 向知识库添加文档的内部方法。
func (dk *BuiltinKnowledge) addDocument(ctx context.Context, doc *document.Document) error {
	if dk.vectorStore == nil {
		return fmt.Errorf("vector store is not configured")
	}

	var embedding []float64
	if dk.embedder != nil {
		var err error
		embeddingText := buildEmbeddingText(doc)
		embedding, err = dk.embedder.GetEmbedding(ctx, embeddingText)
		if err != nil {
			return fmt.Errorf("failed to generate embedding: %w", err)
		}
	} else {
		// When embedder is not set, pass empty slice for remote embedding
		// 未配置嵌入器时传入空切片，由远端生成向量。
		embedding = []float64{}
	}

	if err := dk.vectorStore.Add(ctx, doc, embedding); err != nil {
		return fmt.Errorf("failed to store embedding: %w", err)
	}
	return nil
}

// batchPlan describes how a single Load call groups documents into embedding
// requests. A size of 1 selects the per-document path and leaves embedder
// nil.
//
// A plan must be built by resolveBatchPlan, which guarantees a size of at
// least 1. The load loops advance by size documents per iteration and would
// not terminate for a zero value.
// 描述一次导入中如何将文档分组请求嵌入。大小为 1 时逐篇处理，批量嵌入器为 nil。必须由 resolveBatchPlan 构造以确保步长至少为 1，避免导入循环无法前进。
type batchPlan struct {
	embedder embedder.BatchEmbedder `desc:"文本嵌入器"`
	size     int                    `desc:"每批向量化的文本数量"`

	// dimensionWarning guards the declared dimension warning. The mismatch it
	// reports comes from the embedder and model of one load, so every batch of
	// that load would otherwise repeat the same warning.
	// 保证一次导入只报告一次维数不匹配；否则同一嵌入器和模型的所有批次都会重复告警。
	dimensionWarning *sync.Once `desc:"向量维数告警状态"`
}

// batching reports whether the plan groups several documents into a single
// embedding request. A plan that does not batch carries no embedder and runs
// the per-document path.
// 判断是否将多篇文档合并为单次嵌入请求。未启用时不持有批量嵌入器，按单篇处理。
func (p batchPlan) batching() bool {
	return p.size > 1
}

// warnDeclaredDimension logs at most one warning per load when the vectors of
// a batch do not have the dimension the embedder declares.
//
// The mismatch is accepted rather than rejected: an embedder may report a
// configured default that the selected model does not honour, and the
// per-document path stores those vectors today.
// 若实际维数与声明不同，每次导入至多告警一次而不拒绝写入。模型未必采用配置的默认维数，逐篇路径也接受此类向量。
func (p batchPlan) warnDeclaredDimension(ctx context.Context, dimensions, declared int) {
	if declared <= 0 || dimensions == declared || p.dimensionWarning == nil {
		return
	}
	p.dimensionWarning.Do(func() {
		log.WarnfContext(ctx,
			"Embedding batch dimension %d differs from the dimension %d declared by the embedder",
			dimensions, declared)
	})
}

// resolveBatchPlan builds the plan a single load follows, applying the
// requested embedding batch size only when this knowledge base supports it.
// Batching requires an embedder implementing embedder.BatchEmbedder, and is
// limited to loads without source sync because the incremental bookkeeping
// resets IDs and decides skips per document. Any unmet prerequisite falls back
// to the unchanged per-document path and is logged so an ineffective
// configuration is visible.
// 为本次导入选择批处理方案。只有嵌入器支持批处理且未启用源同步时才应用批大小，因为增量同步按文档重置标识并决定是否跳过。条件不满足时记录原因并按单篇处理。
func (dk *BuiltinKnowledge) resolveBatchPlan(ctx context.Context, config *loadConfig) batchPlan {
	if config.embeddingBatchSize <= 1 {
		return batchPlan{size: 1}
	}
	if dk.embedder == nil {
		log.InfofContext(ctx,
			"Embedding batch size %d ignored: no embedder is configured",
			config.embeddingBatchSize)
		return batchPlan{size: 1}
	}
	batchEmbedder, ok := dk.embedder.(embedder.BatchEmbedder)
	if !ok {
		log.InfofContext(ctx,
			"Embedding batch size %d ignored: embedder does not implement BatchEmbedder",
			config.embeddingBatchSize)
		return batchPlan{size: 1}
	}
	if dk.enableSourceSync {
		log.InfofContext(ctx,
			"Embedding batch size %d ignored: batching is not supported when source sync is enabled",
			config.embeddingBatchSize)
		return batchPlan{size: 1}
	}
	return batchPlan{
		embedder:         batchEmbedder,
		size:             config.embeddingBatchSize,
		dimensionWarning: &sync.Once{},
	}
}

// processBatch ingests one unit of work and reports how many of its documents
// reached the vector store. When batching is inactive the batch holds exactly
// one document and the unchanged per-document path runs, including source sync
// bookkeeping.
//
// An error can come with a positive count, because a batch writes its
// documents one at a time and keeps the writes that already succeeded. Callers
// use the count so that progress reported for a failed unit of work matches
// what is persisted.
// 导入一个工作单元并返回实际写入的文档数。未启用批处理时按原逻辑逐篇处理，包括增量同步。写入逐篇进行，失败时可能已有部分写入成功，进度应以返回的实际数量为准。
func (dk *BuiltinKnowledge) processBatch(
	ctx context.Context,
	plan batchPlan,
	batch []*document.Document,
	src source.Source,
) (int, error) {
	if !plan.batching() {
		if err := dk.addDocumentWithSync(ctx, batch[0], src); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return dk.embedAndStoreBatch(ctx, plan, batch)
}

// embedAndStoreBatch embeds every document of the batch with a single provider
// request, validates the complete response, and only then writes the vectors
// to the store. It reports how many documents reached the store.
//
// A rejected request or response stores no document of the batch. A store
// failure part-way through keeps the documents already written and returns
// their count with the error, matching the non-transactional semantics of the
// per-document path.
// 一次请求生成整批向量，完整校验后才写入。请求或响应无效时整批不写；写入途中失败则保留已成功写入的文档，同时返回成功数量和错误，与逐篇处理的非事务语义一致。
func (dk *BuiltinKnowledge) embedAndStoreBatch(
	ctx context.Context,
	plan batchPlan,
	docs []*document.Document,
) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if dk.vectorStore == nil {
		return 0, fmt.Errorf("vector store is not configured")
	}
	texts := make([]string, len(docs))
	for i, doc := range docs {
		if doc == nil {
			return 0, fmt.Errorf("document at index %d is nil", i)
		}
		texts[i] = buildEmbeddingText(doc)
	}
	embeddings, err := plan.embedder.GetEmbeddings(ctx, texts)
	if err != nil {
		return 0, fmt.Errorf("failed to generate embedding batch: %w", err)
	}
	if err := validateEmbeddingBatch(embeddings, len(docs)); err != nil {
		return 0, err
	}
	// Validation established that every vector shares one dimension.
	// 已验证整批向量的维数一致。
	plan.warnDeclaredDimension(ctx, len(embeddings[0]), plan.embedder.GetDimensions())
	stored := 0
	for i, doc := range docs {
		if err := ctx.Err(); err != nil {
			return stored, err
		}
		if err := dk.vectorStore.Add(ctx, doc, embeddings[i]); err != nil {
			return stored, fmt.Errorf("failed to store embedding for document %s: %w", doc.ID, err)
		}
		stored++
	}
	return stored, nil
}

// validateEmbeddingBatch verifies a batch response before any vector store
// write, so that a malformed response cannot bind a vector to the wrong
// document or persist part of an invalid batch.
//
// A vector count differing from the request, an empty vector, a vector whose
// dimension differs from the rest of the batch, and non-finite components are
// rejected. A batch whose dimension differs from the one the embedder declares
// is accepted; see batchPlan.warnDeclaredDimension.
// 写入前验证整批响应，防止向量与文档错配或无效批次部分落库。拒绝数量错误、空向量、批内维数不一致及非有限分量；与声明维数不符只告警。
func validateEmbeddingBatch(embeddings [][]float64, expected int) error {
	if len(embeddings) != expected {
		return fmt.Errorf("embedding batch count mismatch: expected %d, got %d", expected, len(embeddings))
	}
	dimensions := 0
	for i, vector := range embeddings {
		if len(vector) == 0 {
			return fmt.Errorf("embedding batch contains an empty vector at index %d", i)
		}
		if i == 0 {
			dimensions = len(vector)
		} else if len(vector) != dimensions {
			return fmt.Errorf("embedding batch dimension mismatch at index %d: expected %d, got %d",
				i, dimensions, len(vector))
		}
		for j, value := range vector {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return fmt.Errorf("embedding batch contains a non-finite value at index %d position %d", i, j)
			}
		}
	}
	return nil
}

// buildEmbeddingText constructs the text used for embedding by prepending
// metadata context (file name, chunk index, header path) to the document content.
// This enriches the embedding vector with structural information, improving
// retrieval accuracy without altering the stored content.
//
// If the document has a custom EmbeddingText set (e.g., by proto reader),
// that will be used directly.
// 将文件名、分块索引及标题路径前置到正文，用结构信息改善检索而不修改存储的内容。如果读取器已指定 EmbeddingText，则直接使用。
func buildEmbeddingText(doc *document.Document) string {
	// Use custom embedding text if provided by the reader.
	// This allows specialized readers (like proto) to provide structured
	// metadata JSON for embedding instead of raw content.
	// 优先使用读取器指定的嵌入文本，例如 proto 读取器提供的结构化元数据 JSON，而非原始内容。
	if doc.EmbeddingText != "" {
		return doc.EmbeddingText
	}

	if doc.Metadata == nil {
		return doc.Content
	}

	var prefix strings.Builder

	// Append file name if available.
	// 有文件名时将其追加到文本。
	if fileName, ok := doc.Metadata[source.MetaFileName].(string); ok && fileName != "" {
		prefix.WriteString("file: ")
		prefix.WriteString(fileName)
	}

	// Append chunk index if available (handles both int and float64 from JSON round-trip).
	// 有分块索引时追加，兼容 int 和经 JSON 往返转换后的 float64。
	if chunkIndex, ok := convertToInt(doc.Metadata[source.MetaChunkIndex]); ok && chunkIndex > 0 {
		if prefix.Len() > 0 {
			prefix.WriteString(" | ")
		}
		prefix.WriteString("chunk: ")
		prefix.WriteString(strconv.Itoa(chunkIndex))
	}

	// Append header path if available.
	// 有标题路径时追加。
	if headerPath, ok := doc.Metadata[source.MetaMarkdownHeaderPath].(string); ok && headerPath != "" {
		if prefix.Len() > 0 {
			prefix.WriteString(" | ")
		}
		prefix.WriteString("section: ")
		prefix.WriteString(headerPath)
	}

	if prefix.Len() == 0 {
		return doc.Content
	}

	return prefix.String() + "\n" + doc.Content
}

func (dk *BuiltinKnowledge) resetDocumentID(doc *document.Document, src source.Source) error {
	if doc.Metadata == nil {
		return fmt.Errorf("document metadata is nil")
	}

	doc.Metadata[source.MetaSourceName] = src.Name()

	_, ok := doc.Metadata[source.MetaURI]
	if !ok {
		return fmt.Errorf("document missing URI metadata")
	}

	chunkIndex, ok := doc.Metadata[source.MetaChunkIndex]
	if !ok {
		return fmt.Errorf("document missing chunk index metadata")
	}

	chunkIndexInt, ok := convertToInt(chunkIndex)
	if !ok {
		return fmt.Errorf("chunk index is not an integer")
	}

	uri, ok := doc.Metadata[source.MetaURI].(string)
	if !ok {
		return fmt.Errorf("document missing URI metadata")
	}

	// generate document ID by source name, uri, content, chunk index and source metadata
	// we cal hash with metadata that user set
	// 根据源名称、URI、正文、分块索引及用户设置的源元数据计算哈希，生成文档标识。
	doc.ID = generateDocumentID(src.Name(), uri, doc.Content, chunkIndexInt, src.GetMetadata())
	return nil
}

// refreshSourceDocInfo refreshes metadata by source name
// 按源名称刷新元数据。
func (dk *BuiltinKnowledge) refreshSourceDocInfo(ctx context.Context, sourceName string) error {
	if dk.cacheMetaInfo == nil {
		dk.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
	}
	if dk.cacheSourceInfo == nil {
		dk.cacheSourceInfo = make(map[string][]BuiltinDocumentInfo)
	}
	if dk.cacheURIInfo == nil {
		dk.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
	}

	// get latest metadata by source name
	// 按源名称获取最新元数据。
	filter := map[string]any{
		source.MetaSourceName: sourceName,
	}
	metas, err := dk.vectorStore.GetMetadata(ctx, vectorstore.WithGetMetadataFilter(filter))
	if err != nil {
		return fmt.Errorf("failed to get metadata for source %s: %w", sourceName, err)
	}

	// remove old metadata with target source name
	// 移除目标源旧的元数据。
	toDeleteDocIDs := make([]string, 0)
	for docID, meta := range dk.cacheMetaInfo {
		if meta.SourceName == sourceName {
			toDeleteDocIDs = append(toDeleteDocIDs, docID)
		}
	}
	for _, docID := range toDeleteDocIDs {
		delete(dk.cacheMetaInfo, docID)
	}

	// add new metadata
	// 加入新的元数据。
	for docID := range metas {
		meta := metas[docID]
		dk.cacheMetaInfo[docID] = convertMetaToDocumentInfo(docID, &meta)
	}

	dk.rebuildDocumentInfo()
	return nil
}

// prepareIncrementalSync prepare incremental sync
// 准备增量同步。
func (dk *BuiltinKnowledge) refreshAllDocInfo(ctx context.Context) error {
	dk.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
	// get all existing documents metadata and cache it
	// 读取并缓存所有已有文档的元数据。
	allMeta, err := dk.vectorStore.GetMetadata(ctx)
	if err != nil {
		return fmt.Errorf("failed to get existing metadata: %w", err)
	}

	// cache metadata
	// 缓存元数据。
	for docID := range allMeta {
		meta := allMeta[docID]
		docInfo := convertMetaToDocumentInfo(docID, &meta)
		dk.cacheMetaInfo[docID] = docInfo
	}
	dk.rebuildDocumentInfo()
	log.InfofContext(ctx, "Found %d existing documents in vector store", len(allMeta))
	return nil
}

func (dk *BuiltinKnowledge) rebuildDocumentInfo() {
	if dk.cacheMetaInfo == nil {
		return
	}
	dk.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
	dk.cacheSourceInfo = make(map[string][]BuiltinDocumentInfo)
	for _, meta := range dk.cacheMetaInfo {
		dk.cacheURIInfo[meta.URI] = append(dk.cacheURIInfo[meta.URI], meta)
		dk.cacheSourceInfo[meta.SourceName] = append(dk.cacheSourceInfo[meta.SourceName], meta)
	}
}

func (dk *BuiltinKnowledge) markSourceUnprocessed(sourceName string) {
	for docID, meta := range dk.cacheMetaInfo {
		if meta.SourceName == sourceName {
			dk.processedDocIDs.Delete(docID)
		}
	}
}

// shouldProcessDocument checks if the document should be processed (incremental sync logic)
// 根据增量同步规则判断是否需要处理文档。
func (dk *BuiltinKnowledge) shouldProcessDocument(doc *document.Document) (bool, error) {
	dk.processingIDMu.Lock()
	defer dk.processingIDMu.Unlock()

	docID := doc.ID

	uri, ok := doc.Metadata[source.MetaURI].(string)
	if !ok {
		return false, fmt.Errorf("document missing or invalid URI metadata")
	}

	sourceName, ok := doc.Metadata[source.MetaSourceName].(string)
	if !ok {
		return false, fmt.Errorf("document missing or invalid source name metadata")
	}
	// check if document has been processed in current sync
	// 检查本轮同步是否已处理该文档。
	if _, exists := dk.processedDocIDs.Load(docID); exists {
		// already processed, skip
		// 已处理则跳过。
		return false, nil
	}
	// check if document has been processing in current sync
	// 检查本轮是否正在处理该文档。
	if _, exists := dk.processingDocIDs.Load(docID); exists {
		// processing, skip
		// 正在处理则跳过。
		return false, nil
	}

	// get existing documents by URI
	// 按 URI 查询已有文档。
	existingDocs, exists := dk.cacheURIInfo[uri]
	if !exists {
		// new file, process it, mark as processing
		// 新文件需要处理，将其标为处理中。
		log.Debugf("New file detected: %s:%s", sourceName, uri)
		dk.processingDocIDs.Store(docID, struct{}{})
		return true, nil
	}

	// check if document ID exists in existing documents
	// 检查已有文档中是否存在该标识。
	for _, existingDoc := range existingDocs {
		if existingDoc.DocumentID == docID {
			// document ID exists and unchanged, skip processing, mark as processed
			// 标识已存在且内容未变，跳过并标为已处理。
			log.Debugf("Document unchanged: %s", docID)
			dk.processedDocIDs.Store(docID, struct{}{})
			return false, nil
		}
	}

	// document ID does not exist in existing documents, file has changed, mark as processing
	// 标识不存在，表示文件已变更，标为处理中。
	log.Debugf("File changed detected: %s, will update documents", uri)
	dk.processingDocIDs.Store(docID, struct{}{})
	return true, nil
}

// cleanupOrphanDocuments cleanup orphan documents
// 清理失去来源的文档。
func (dk *BuiltinKnowledge) cleanupOrphanDocuments(ctx context.Context) error {
	log.InfofContext(ctx, "Starting orphan document cleanup...")

	toDeleteDocIDs := make([]string, 0)
	// find all documents that are not processed
	// 找出本轮未处理的所有文档。
	for docID := range dk.cacheMetaInfo {
		if _, exists := dk.processedDocIDs.Load(docID); !exists {
			toDeleteDocIDs = append(toDeleteDocIDs, docID)
		}
	}

	if len(toDeleteDocIDs) == 0 {
		log.InfofContext(ctx, "No orphan documents to cleanup")
		return nil
	}

	log.InfofContext(ctx, "Cleaning up %d orphan/outdated documents", len(toDeleteDocIDs))
	if err := dk.vectorStore.DeleteByFilter(ctx, vectorstore.WithDeleteDocumentIDs(toDeleteDocIDs)); err != nil {
		return fmt.Errorf("failed to delete orphan documents: %w", err)
	}

	log.InfofContext(ctx, "Successfully deleted %d documents", len(toDeleteDocIDs))
	return nil
}

// clearVectorStoreMetadata clear vector store metadata cache
// 清空向量存储的元数据缓存。
func (dk *BuiltinKnowledge) clearVectorStoreMetadata() {
	dk.cacheURIInfo = make(map[string][]BuiltinDocumentInfo)
	dk.cacheSourceInfo = make(map[string][]BuiltinDocumentInfo)
	dk.cacheMetaInfo = make(map[string]BuiltinDocumentInfo)
	dk.processedDocIDs = sync.Map{}
	dk.processingDocIDs = sync.Map{}
	log.Infof("Cleared all incremental sync cache")
}

// Search implements the Knowledge interface.
// It uses the built-in retriever for the complete RAG pipeline with context awareness.
// 通过内置检索器实现支持上下文的完整 RAG 检索流程。
func (dk *BuiltinKnowledge) Search(ctx context.Context, req *SearchRequest) (*SearchResult, error) {
	// search don't need to lock, it will not modify or read incremental sync cache
	// 检索不访问增量同步缓存，因此无需加锁。
	if req == nil {
		return nil, fmt.Errorf("search request cannot be nil")
	}
	if dk.retriever == nil {
		return nil, fmt.Errorf("retriever not configured")
	}

	minScore := req.MinScore
	if minScore < 0 {
		minScore = 0.0
	}

	searchMode := req.SearchMode
	if req.Query == "" && hasSearchFilter(req.SearchFilter) {
		log.DebugfContext(ctx, "knowledge search: empty query with filter, switching search mode to filter")
		searchMode = vectorstore.SearchModeFilter
	}

	// Use built-in retriever for RAG pipeline with full context.
	// The retriever will handle query enhancement if configured.
	// 将完整上下文交给内置检索器；若配置了查询增强，也由检索器执行。
	retrieverReq := &retriever.Query{
		Text: req.Query,
		// Same type now, no conversion needed
		// 类型已相同，无需转换。
		History:    req.History,
		UserID:     req.UserID,
		SessionID:  req.SessionID,
		Filter:     convertQueryFilter(req.SearchFilter),
		Limit:      req.MaxResults,
		MinScore:   minScore,
		SearchMode: searchMode,
	}

	result, err := dk.retriever.Retrieve(ctx, retrieverReq)
	if err != nil {
		return nil, fmt.Errorf("retrieval failed: %w", err)
	}

	if len(result.Documents) == 0 {
		return nil, fmt.Errorf("no relevant documents found")
	}

	// Return the best result.
	// 返回最匹配的结果。
	bestDoc := result.Documents[0]
	content := bestDoc.Document.Content
	documents := make([]*Result, 0, len(result.Documents))
	for _, doc := range result.Documents {
		documents = append(documents, &Result{
			Document: doc.Document,
			Score:    doc.Score,
		})
	}

	return &SearchResult{
		Document:  bestDoc.Document,
		Score:     bestDoc.Score,
		Text:      content,
		Documents: documents,
	}, nil
}

func hasSearchFilter(filter *SearchFilter) bool {
	if filter == nil {
		return false
	}
	return len(filter.DocumentIDs) > 0 || len(filter.Metadata) > 0 || filter.FilterCondition != nil
}

// Close closes the knowledge base and releases resources.
// 关闭知识库并释放资源。
func (dk *BuiltinKnowledge) Close() error {
	dk.dataOperationMu.Lock()
	defer dk.dataOperationMu.Unlock()

	// Close components if they support closing.
	// 关闭支持关闭操作的组件。
	if dk.retriever != nil {
		if err := dk.retriever.Close(); err != nil {
			return fmt.Errorf("failed to close retriever: %w", err)
		}
	}
	if dk.vectorStore != nil {
		if err := dk.vectorStore.Close(); err != nil {
			return fmt.Errorf("failed to close vector store: %w", err)
		}
	}
	return nil
}

// convertQueryFilter converts retriever.QueryFilter to vectorstore.SearchFilter.
// 在查询层与检索层之间转换过滤条件。
func convertQueryFilter(qf *SearchFilter) *retriever.QueryFilter {
	if qf == nil {
		return nil
	}

	return &retriever.QueryFilter{
		DocumentIDs:     qf.DocumentIDs,
		Metadata:        qf.Metadata,
		FilterCondition: qf.FilterCondition,
	}
}

// calcETA estimates the remaining time based on throughput so far.
// 根据当前吞吐量估算剩余时间。
func calcETA(start time.Time, processed, total int) time.Duration {
	if processed == 0 || total == 0 {
		return 0
	}
	elapsed := time.Since(start)
	expected := time.Duration(float64(elapsed) /
		float64(processed) * float64(total))
	if expected < elapsed {
		return 0
	}
	return expected - elapsed
}

// convertToInt converts any to int, handling JSON unmarshaling type conversion
// 将任意值转换为整数，兼容 JSON 反序列化后的数值类型。
func convertToInt(value any) (int, bool) {
	if value == nil {
		return 0, false
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if rv.IsNil() {
			return 0, false
		}
	}
	switch v := value.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	case float32:
		return int(v), true
	case string:
		if v == "" || v == "<nil>" {
			return 0, false
		}
		s, err := strconv.Atoi(v)
		if err != nil {
			log.Infof("convertToInt string to int error: %v", err)
			return 0, false
		}
		return s, true
	case json.Number:
		s, err := v.Int64()
		if err != nil {
			log.Infof("convertToInt json.Number to int error: %v", err)
			return 0, false
		}
		return int(s), true
	default:
		str := fmt.Sprintf("%v", v)
		s, err := strconv.Atoi(str)
		if err != nil {
			log.Infof("convertToInt default to int error: %v", err)
			return 0, false
		}
		return s, true
	}
}

// generateDocumentID generates a unique document ID based on source name, URI, content, chunk index and source metadata.
// Uses SHA256 hash to ensure uniqueness and avoid collisions.
// 根据源名称、URI、内容、分块索引和源元数据计算 SHA-256 哈希，生成文档标识并降低冲突概率。
func generateDocumentID(sourceName, uri, content string, chunkIndex int, sourceMetadata map[string]any) string {
	hasher := sha256.New()

	// Write source name
	// 写入源名称。
	hasher.Write([]byte(sourceName))
	hasher.Write([]byte(":"))

	// Write URI
	// 写入资源标识符。
	hasher.Write([]byte(uri))
	hasher.Write([]byte(":"))

	// Write content
	// 写入正文。
	hasher.Write([]byte(content))
	hasher.Write([]byte(":"))

	// Write chunk index
	// 写入分块索引。
	hasher.Write([]byte(fmt.Sprintf("%d", chunkIndex)))
	hasher.Write([]byte(":"))

	// Write source metadata (use deterministic serialization)
	// 按确定的顺序序列化并写入源元数据。
	if sourceMetadata != nil {
		serializedMetadata := serializeMetadata(sourceMetadata)
		hasher.Write([]byte(serializedMetadata))
		hasher.Write([]byte(":"))
	}

	return fmt.Sprintf("%x", hasher.Sum(nil))
}

// serializeMetadata recursively serializes a value in a deterministic way
// 按确定的顺序递归序列化给定值。
func serializeMetadata(value any) string {
	var builder strings.Builder
	serializeMetadataToBuilder(value, &builder)
	return builder.String()
}

// serializeMetadataToBuilder recursively serializes a value to a strings.Builder
// 将值递归序列化到字符串构造器。
func serializeMetadataToBuilder(value any, builder *strings.Builder) {
	switch v := value.(type) {
	case map[string]any:
		// Handle nested map - sort keys and recursively serialize
		// 对嵌套映射的键排序，再递归序列化。
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		builder.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				builder.WriteByte(',')
			}
			builder.WriteString(k)
			builder.WriteByte(':')
			serializeMetadataToBuilder(v[k], builder)
		}
		builder.WriteByte('}')
	case []any:
		// Handle slice - serialize each element in order
		// 按原顺序序列化切片中的各元素。
		builder.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				builder.WriteByte(',')
			}
			serializeMetadataToBuilder(item, builder)
		}
		builder.WriteByte(']')
	case map[any]any:
		// Handle map with any keys - convert to string keys first
		// 任意类型的映射键先转为字符串。
		stringMap := make(map[string]any, len(v))
		for k, val := range v {
			stringMap[fmt.Sprintf("%v", k)] = val
		}
		serializeMetadataToBuilder(stringMap, builder)
	default:
		// Handle primitive types - use json.Marshal to avoid pointer issues
		// 基本类型使用 JSON 序列化，避免直接格式化指针。
		if data, err := json.Marshal(v); err == nil {
			builder.Write(data)
		} else {
			// Fallback to fmt.Sprintf if json.Marshal fails
			// JSON 序列化失败时退回到 fmt.Sprintf。
			builder.WriteString(fmt.Sprintf("%v", v))
		}
	}
}
