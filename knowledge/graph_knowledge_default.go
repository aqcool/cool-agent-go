package knowledge

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/graphstore"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
	"github.com/aqcool/cool-agent-go/knowledge/internal/evidence"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/model"
)

const (
	defaultGraphSearchMaxSeeds   = 5         // 未指定有效结果数时，最多检索 5 个种子节点。
	defaultGraphStoreRoutines    = 4         // 写入节点和写入边默认各使用 4 个 goroutine。
	defaultGraphDocumentRoutines = 30        // 生成文档嵌入并写入向量库默认使用 30 个 goroutine。
	defaultGraphNodeContentRunes = 16 * 1024 // 节点内容的截断上限，按 Unicode 码点而非字节计数。
)

// GraphKnowledgeOption configures BuiltinGraphKnowledge.
// GraphKnowledgeOption 用于配置 BuiltinGraphKnowledge。
type GraphKnowledgeOption func(*BuiltinGraphKnowledge)

// GraphIndexOption configures graph indexing behavior.
type GraphIndexOption func(*graphIndexConfig)

// GraphIndexConcurrency configures concurrency for graph knowledge ingestion stages.
// Configure parsing concurrency on the registered parser.
type GraphIndexConcurrency struct {
	// AddNodeRoutines controls graph node insertion routines.
	// AddNodeRoutines 控制并发写入图节点的 goroutine 数量。
	AddNodeRoutines int `desc:"并发写入图节点的 goroutine 数量"`
	// AddEdgeRoutines controls graph edge insertion routines.
	// AddEdgeRoutines 控制并发写入图边的 goroutine 数量。
	AddEdgeRoutines int `desc:"并发写入图边的 goroutine 数量"`
	// EmbeddingRoutines controls graph seed document embedding and vector insertion routines.
	// EmbeddingRoutines 控制生成种子文档嵌入并写入向量存储的 goroutine 数量。
	EmbeddingRoutines int `desc:"生成种子文档嵌入并写入向量存储的 goroutine 数量"`
}

type graphIndexConfig struct {
	extraction       model.Model
	showProgress     bool                  `desc:"是否记录导入进度"`
	progressStepSize int                   `desc:"导入进度的报告间隔"`
	concurrency      GraphIndexConcurrency `desc:"图导入各阶段的并发配置"`
}

// BuiltinGraphKnowledge is the default graph-plus-vector implementation of
// GraphKnowledge.
// BuiltinGraphKnowledge 是 GraphKnowledge 的默认实现，结合图存储与向量存储。
type BuiltinGraphKnowledge struct {
	store       graphstore.Store        `desc:"保存图节点和边的存储后端"`
	vectorStore vectorstore.VectorStore `desc:"存储和检索种子文档向量的后端"`
	embedder    embedder.Embedder       `desc:"为种子文档和检索请求生成向量的嵌入器"`
}

// NewGraphKnowledge creates a new BuiltinGraphKnowledge.
// NewGraphKnowledge 创建一个 BuiltinGraphKnowledge 实例。
func NewGraphKnowledge(opts ...GraphKnowledgeOption) *BuiltinGraphKnowledge {
	gk := &BuiltinGraphKnowledge{}
	for _, opt := range opts {
		opt(gk)
	}
	return gk
}

// WithGraphStore sets the graph store backend.
// WithGraphStore 设置图存储后端。
func WithGraphStore(store graphstore.Store) GraphKnowledgeOption {
	return func(gk *BuiltinGraphKnowledge) {
		gk.store = store
	}
}

// WithGraphVectorStore sets the vector store used for graph seed retrieval.
// WithGraphVectorStore 设置检索图种子节点时使用的向量存储。
func WithGraphVectorStore(store vectorstore.VectorStore) GraphKnowledgeOption {
	return func(gk *BuiltinGraphKnowledge) {
		gk.vectorStore = store
	}
}

// WithGraphEmbedder sets the embedder used for graph seed retrieval.
// WithGraphEmbedder 设置检索图种子节点时使用的嵌入器。
func WithGraphEmbedder(e embedder.Embedder) GraphKnowledgeOption {
	return func(gk *BuiltinGraphKnowledge) {
		gk.embedder = e
	}
}

// WithGraphIndexProgress enables or disables progress logging during graph indexing.
func WithGraphIndexProgress(show bool) GraphIndexOption {
	return func(config *graphIndexConfig) {
		config.showProgress = show
	}
}

// WithGraphIndexProgressStepSize sets the graph indexing progress interval.
func WithGraphIndexProgressStepSize(stepSize int) GraphIndexOption {
	return func(config *graphIndexConfig) {
		config.progressStepSize = stepSize
	}
}

// WithGraphIndexConcurrency configures graph indexing concurrency. Zero values use the defaults.
func WithGraphIndexConcurrency(concurrency GraphIndexConcurrency) GraphIndexOption {
	return func(config *graphIndexConfig) {
		config.concurrency = concurrency
	}
}

var errNoGraphSeeds = errors.New("no relevant information found")

// Search implements Knowledge by using graph-native retrieval.
// Search 通过图检索实现 Knowledge 的查询接口。
func (gk *BuiltinGraphKnowledge) Search(
	ctx context.Context,
	req *SearchRequest,
) (*SearchResult, error) {
	return gk.search(ctx, req, false)
}

// Only the built-in implementation can reuse the embedding across both seed
// lookups. Wrappers may override Search and must keep their own search behavior.
func searchGraphSeeds(ctx context.Context, g GraphKnowledge, req *SearchRequest) (*SearchResult, error) {
	if builtin, ok := g.(*BuiltinGraphKnowledge); ok {
		return builtin.search(ctx, req, true)
	}
	return g.Search(ctx, req)
}

func (gk *BuiltinGraphKnowledge) search(ctx context.Context, req *SearchRequest, split bool) (*SearchResult, error) {
	if req == nil {
		return nil, errors.New("search request cannot be nil")
	}
	if strings.TrimSpace(req.Query) == "" && !hasSearchFilter(req.SearchFilter) {
		return nil, errors.New("search query cannot be empty")
	}

	seeds, err := gk.retrieveSeedNodes(ctx, req, split)
	if err != nil {
		return nil, err
	}
	if len(seeds) == 0 {
		return nil, errNoGraphSeeds
	}

	docResults := make([]*Result, 0, len(seeds))
	for _, seed := range seeds {
		docResults = append(docResults, &Result{
			Document: &document.Document{
				ID:       seed.node.ID,
				Name:     seed.node.Name,
				Content:  seed.node.Content,
				Metadata: cloneMetadata(seed.node.Metadata),
			},
			Score: seed.score,
		})
	}

	top := docResults[0]
	return &SearchResult{
		Document:  top.Document,
		Score:     top.Score,
		Text:      top.Document.Content,
		Documents: docResults,
	}, nil
}

// WithGraphIndex sends graphs produced by registered parsers to a borrowed
// graph knowledge base during ingestion. Nil disables graph indexing.
// The caller must isolate the graph and seed stores by authorized scope.
// Parser graphs are committed with the chunks before indexing. A block whose
// ID matches a node supplies evidence when the chunker preserves its metadata.
// Retrying a ready item replays its stored graph without reopening the original.
func WithGraphIndex(g *BuiltinGraphKnowledge, opts ...GraphIndexOption) Option {
	config := newGraphIndexConfig(opts...)
	return func(k *BuiltinKnowledge) {
		k.graphIndex = g
		k.graphConfig = config
	}
}

func (k *BuiltinKnowledge) indexGraph(ctx context.Context, data *graph.Data) error {
	return k.graphIndex.index(ctx, data, k.graphConfig)
}

func (gk *BuiltinGraphKnowledge) index(ctx context.Context, data *graph.Data, config *graphIndexConfig) error {
	if data == nil {
		return errors.New("graph data cannot be nil")
	}
	if err := gk.validateIndex(); err != nil {
		return err
	}
	start := time.Now()
	truncateGraphDataContent(data)
	if err := gk.storeGraphData(ctx, data, config); err != nil {
		return err
	}
	indexedSeeds, err := gk.indexGraphDataDocuments(ctx, data, config)
	if err != nil {
		return err
	}
	if config.showProgress {
		log.InfofContext(ctx, "Indexed graph | nodes %d | edges %d | seeds %d | elapsed %s",
			len(data.Nodes), len(data.Edges), indexedSeeds, time.Since(start).Truncate(time.Second))
	}
	return nil
}

func (gk *BuiltinGraphKnowledge) validateIndex() error {
	if gk.store == nil {
		return errors.New("graph store is not configured")
	}
	if gk.vectorStore == nil {
		return errors.New("graph vector store is not configured")
	}
	if gk.embedder == nil {
		return errors.New("graph embedder is not configured")
	}
	return nil
}

func newGraphIndexConfig(opts ...GraphIndexOption) *graphIndexConfig {
	config := &graphIndexConfig{}
	for _, opt := range opts {
		opt(config)
	}
	if config.concurrency.AddNodeRoutines == 0 {
		config.concurrency.AddNodeRoutines = defaultGraphStoreRoutines
	}
	if config.concurrency.AddEdgeRoutines == 0 {
		config.concurrency.AddEdgeRoutines = defaultGraphStoreRoutines
	}
	if config.concurrency.EmbeddingRoutines == 0 {
		config.concurrency.EmbeddingRoutines = defaultGraphDocumentRoutines
	}
	if config.progressStepSize <= 0 {
		config.progressStepSize = 100
	}
	return config
}

func (gk *BuiltinGraphKnowledge) storeGraphData(ctx context.Context, data *graph.Data, config *graphIndexConfig) error {
	if len(data.Nodes) > 0 {
		if config.showProgress {
			log.InfofContext(ctx, "Adding %d graph node(s)", len(data.Nodes))
		}
		if err := gk.addGraphNodes(ctx, data.Nodes, config); err != nil {
			return fmt.Errorf("add graph nodes: %w", err)
		}
	}
	if len(data.Edges) > 0 {
		if config.showProgress {
			log.InfofContext(ctx, "Adding %d graph edge(s)", len(data.Edges))
		}
		if err := gk.addGraphEdges(ctx, data.Edges, config); err != nil {
			return fmt.Errorf("add graph edges: %w", err)
		}
	}
	return nil
}

func (gk *BuiltinGraphKnowledge) indexGraphDataDocuments(
	ctx context.Context,
	data *graph.Data,
	config *graphIndexConfig,
) (int, error) {
	docs := graphDataDocuments(data)
	if config.showProgress {
		log.InfofContext(ctx, "Indexing %d graph seed document(s)", len(docs))
	}
	if err := gk.addGraphDocuments(ctx, docs, config); err != nil {
		return 0, err
	}
	return len(docs), nil
}

func (gk *BuiltinGraphKnowledge) addGraphNodes(ctx context.Context, nodes []*graph.Node, config *graphIndexConfig) error {
	concurrency := config.concurrency.AddNodeRoutines
	if concurrency <= 1 && !config.showProgress {
		return gk.store.AddNodes(ctx, nodes)
	}
	return runGraphBatches(ctx, len(nodes), config.progressStepSize, concurrency, func(start, end int) error {
		return gk.store.AddNodes(ctx, nodes[start:end])
	}, func(processed int) {
		if config.showProgress {
			log.InfofContext(ctx, "Added %d/%d graph node(s)", processed, len(nodes))
		}
	})
}

func (gk *BuiltinGraphKnowledge) addGraphEdges(ctx context.Context, edges []*graph.Edge, config *graphIndexConfig) error {
	concurrency := config.concurrency.AddEdgeRoutines
	if concurrency <= 1 && !config.showProgress {
		return gk.store.AddEdges(ctx, edges)
	}
	return runGraphBatches(ctx, len(edges), config.progressStepSize, concurrency, func(start, end int) error {
		return gk.store.AddEdges(ctx, edges[start:end])
	}, func(processed int) {
		if config.showProgress {
			log.InfofContext(ctx, "Added %d/%d graph edge(s)", processed, len(edges))
		}
	})
}

func runGraphBatches(
	ctx context.Context,
	total int,
	batchSize int,
	concurrency int,
	process func(start, end int) error,
	report func(processed int),
) error {
	if total == 0 {
		return nil
	}
	if batchSize <= 0 {
		batchSize = total
	}
	if concurrency <= 1 {
		for start := 0; start < total; start += batchSize {
			end := start + batchSize
			if end > total {
				end = total
			}
			if err := process(start, end); err != nil {
				return err
			}
			report(end)
		}
		return nil
	}

	type batch struct {
		start int `desc:"批次起始索引，包含该位置"`
		end   int `desc:"批次结束索引，不包含该位置"`
	}
	jobs := make(chan batch)
	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	var processed int64
	if maxWorkers := (total + batchSize - 1) / batchSize; concurrency > maxWorkers {
		concurrency = maxWorkers
	}
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				if err := process(job.start, job.end); err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				current := int(atomic.AddInt64(&processed, int64(job.end-job.start)))
				report(current)
			}
		}()
	}
	for start := 0; start < total; start += batchSize {
		end := start + batchSize
		if end > total {
			end = total
		}
		select {
		case err := <-errCh:
			close(jobs)
			wg.Wait()
			return err
		case jobs <- batch{start: start, end: end}:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}

// Traverse runs graph traversal against the configured graph store.
// Traverse 使用已配置的图存储遍历图。
func (gk *BuiltinGraphKnowledge) Traverse(
	ctx context.Context,
	query *graph.TraverseQuery,
) (*graph.TraverseResult, error) {
	if gk.store == nil {
		return nil, errors.New("graph store is not configured")
	}
	return gk.store.Traverse(ctx, query)
}

// FindPaths runs graph path search against the configured graph store.
// FindPaths 使用已配置的图存储查找路径。
func (gk *BuiltinGraphKnowledge) FindPaths(
	ctx context.Context,
	query *graph.PathQuery,
) (*graph.PathResult, error) {
	if gk.store == nil {
		return nil, errors.New("graph store is not configured")
	}
	return gk.store.FindPaths(ctx, query)
}

func (gk *BuiltinGraphKnowledge) retrieveSeedNodes(
	ctx context.Context,
	req *SearchRequest,
	split bool,
) ([]*graphSeed, error) {
	if gk.vectorStore == nil {
		return nil, errors.New("graph vector store is not configured")
	}
	maxSeeds := resolvePositiveInt(req.MaxResults, defaultGraphSearchMaxSeeds)

	query := strings.TrimSpace(req.Query)
	var embedding []float64
	if query != "" {
		if gk.embedder == nil {
			return nil, errors.New("graph embedder is not configured")
		}
		var err error
		embedding, err = gk.embedder.GetEmbedding(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("generate graph search embedding: %w", err)
		}
	}
	searchMode := vectorstore.SearchMode(req.SearchMode)
	if query == "" && hasSearchFilter(req.SearchFilter) {
		searchMode = vectorstore.SearchModeFilter
	}

	q := vectorstore.SearchQuery{
		Query:      query,
		Vector:     embedding,
		Limit:      maxSeeds,
		MinScore:   req.MinScore,
		Filter:     convertSearchFilter(req.SearchFilter),
		SearchMode: searchMode,
	}
	if split {
		lookup := func(kind string) ([]*graphSeed, error) {
			request := q
			meta := maps.Clone(q.Filter.Metadata)
			meta[evidence.Kind] = kind
			request.Filter = &vectorstore.SearchFilter{Metadata: meta}
			return gk.searchSeeds(ctx, &request)
		}
		entities, err := lookup(evidence.Entity)
		if err != nil {
			return nil, err
		}
		relations, err := lookup(evidence.Relation)
		if err != nil {
			return nil, err
		}
		if len(entities)+len(relations) > 0 {
			return append(entities, relations...), nil
		}
		// Existing indexes may only contain untyped per-chunk facts.
	}
	return gk.searchSeeds(ctx, &q)
}

func (gk *BuiltinGraphKnowledge) searchSeeds(ctx context.Context, q *vectorstore.SearchQuery) ([]*graphSeed, error) {
	result, err := gk.vectorStore.Search(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("search graph seeds: %w", err)
	}
	if result == nil {
		return nil, nil
	}
	seeds := make([]*graphSeed, 0, len(result.Results))
	seen := make(map[string]struct{}, len(result.Results))
	for _, scored := range result.Results {
		if scored == nil || scored.Document == nil {
			continue
		}
		node := graphNodeFromDocument(scored.Document)
		if node == nil || node.ID == "" {
			continue
		}
		if _, ok := seen[node.ID]; ok {
			continue
		}
		seen[node.ID] = struct{}{}
		seeds = append(seeds, &graphSeed{
			node:  node,
			score: scored.Score,
		})
	}
	return seeds, nil
}

type graphSeed struct {
	node  *graph.Node `desc:"向量检索命中的种子节点"`
	score float64     `desc:"种子节点的检索得分"`
}

func convertSearchFilter(filter *SearchFilter) *vectorstore.SearchFilter {
	if filter == nil {
		return nil
	}
	return &vectorstore.SearchFilter{
		IDs:             filter.DocumentIDs,
		Metadata:        filter.Metadata,
		FilterCondition: filter.FilterCondition,
	}
}

func graphNodeFromDocument(doc *document.Document) *graph.Node {
	if doc == nil || doc.ID == "" {
		return nil
	}
	id := doc.ID
	name := doc.Name
	if name == "" {
		name = id
	}
	return &graph.Node{
		ID:       id,
		Name:     name,
		Content:  doc.Content,
		Metadata: cloneMetadata(doc.Metadata),
	}
}

func (gk *BuiltinGraphKnowledge) addGraphDocuments(
	ctx context.Context,
	docs []*document.Document,
	config *graphIndexConfig,
) error {
	concurrency := config.concurrency.EmbeddingRoutines
	if concurrency <= 1 || len(docs) <= 1 {
		for i, doc := range docs {
			if err := gk.addGraphDocument(ctx, doc); err != nil {
				return err
			}
			gk.reportGraphDocumentProgress(ctx, config, i+1, len(docs))
		}
		return nil
	}
	if concurrency > len(docs) {
		concurrency = len(docs)
	}

	jobs := make(chan *document.Document)
	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	var processed int64
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for doc := range jobs {
				if err := gk.addGraphDocument(ctx, doc); err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				current := int(atomic.AddInt64(&processed, 1))
				gk.reportGraphDocumentProgress(ctx, config, current, len(docs))
			}
		}()
	}
	for _, doc := range docs {
		select {
		case err := <-errCh:
			close(jobs)
			wg.Wait()
			return err
		case jobs <- doc:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}

func (gk *BuiltinGraphKnowledge) reportGraphDocumentProgress(ctx context.Context, config *graphIndexConfig, processed, total int) {
	if !config.showProgress {
		return
	}
	if processed%config.progressStepSize != 0 && processed != total {
		return
	}
	log.InfofContext(ctx, "Indexed %d/%d graph seed document(s)", processed, total)
}

func (gk *BuiltinGraphKnowledge) addGraphDocument(ctx context.Context, doc *document.Document) error {
	if doc == nil {
		return nil
	}
	if doc.ID == "" {
		return errors.New("graph document id cannot be empty")
	}
	embeddingText := graphSeedEmbeddingText(doc)
	embedding, err := gk.embedder.GetEmbedding(ctx, embeddingText)
	if err != nil {
		return fmt.Errorf("generate graph seed embedding: %w", err)
	}
	if err := gk.vectorStore.Add(ctx, doc, embedding); err != nil {
		return fmt.Errorf("add graph seed document: %w", err)
	}
	return nil
}

func graphSeedEmbeddingText(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	if doc.EmbeddingText != "" {
		return doc.EmbeddingText
	}
	if doc.Metadata == nil {
		return truncateGraphSeedContent(doc.Content)
	}

	var builder strings.Builder
	appendGraphSeedField(&builder, "id", doc.ID)
	appendGraphSeedField(&builder, "type", graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"type"))
	name := doc.Name
	if name == "" {
		name = graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"name")
	}
	appendGraphSeedField(&builder, "name", name)
	appendGraphSeedField(&builder, "full_name", graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"full_name"))
	appendGraphSeedField(&builder, "package", graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"package"))
	appendGraphSeedField(&builder, "file_path", graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"file_path"))
	appendGraphSeedField(&builder, "signature", graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"signature"))
	appendGraphSeedField(&builder, "comment", graphSeedMetadataString(doc.Metadata, codeast.TrpcAstMetaPrefix+"comment"))

	content := truncateGraphSeedContent(doc.Content)
	if content != "" {
		if builder.Len() > 0 {
			builder.WriteByte('\n')
		}
		builder.WriteString("code:\n")
		builder.WriteString(content)
	}
	if builder.Len() == 0 {
		return doc.Content
	}
	return builder.String()
}

func appendGraphSeedField(builder *strings.Builder, key, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	if builder.Len() > 0 {
		builder.WriteByte('\n')
	}
	builder.WriteString(key)
	builder.WriteString(": ")
	builder.WriteString(value)
}

func graphSeedMetadataString(metadata map[string]any, key string) string {
	if metadata == nil {
		return ""
	}
	value, ok := metadata[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func truncateGraphSeedContent(content string) string {
	if defaultGraphNodeContentRunes <= 0 {
		return ""
	}
	count := 0
	for index := range content {
		if count == defaultGraphNodeContentRunes {
			return content[:index] + "\n...<truncated>"
		}
		count++
	}
	return content
}

func truncateGraphDataContent(data *graph.Data) {
	if data == nil {
		return
	}
	for _, node := range data.Nodes {
		if node == nil {
			continue
		}
		node.Content = truncateGraphSeedContent(node.Content)
	}
}

func graphDataDocuments(data *graph.Data) []*document.Document {
	if data == nil {
		return nil
	}
	docs := make([]*document.Document, 0, len(data.Nodes))
	for _, node := range data.Nodes {
		if node == nil || node.ID == "" || node.Metadata[evidence.Kind] == evidence.Source {
			continue
		}
		metadata := cloneMetadata(node.Metadata)
		docs = append(docs, &document.Document{
			ID:       node.ID,
			Name:     node.Name,
			Content:  node.Content,
			Metadata: metadata,
		})
	}
	return docs
}

func resolvePositiveInt(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func cloneMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	cloned := make(map[string]any, len(metadata))
	for k, v := range metadata {
		cloned[k] = v
	}
	return cloned
}
