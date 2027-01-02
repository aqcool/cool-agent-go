// Package knowledge provides the default implementation of the Knowledge interface.
// knowledge 包提供 Knowledge 接口的默认实现。
package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/reranker/topk"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/aqcool/cool-agent-go/log"
)

// BuiltinKnowledge implements the Knowledge interface with a built-in retriever.
// 通过内置检索器实现知识库接口。
type BuiltinKnowledge struct {
	hooks          hookList
	gen            generationOptions
	knowStore      store.Store             `desc:"知识库业务存储"`
	vectorStore    vectorstore.VectorStore `desc:"向量存储"`
	embedder       embedder.Embedder       `desc:"文本嵌入器"`
	retriever      retriever.Retriever     `desc:"文档检索器"`
	queryEnhancer  query.Enhancer          `desc:"查询增强器"`
	reranker       reranker.Reranker       `desc:"结果重排器"`
	searchScope    *store.Scope
	registry       sourceRegistry
	worker         worker.Worker
	openOriginal   func(context.Context, store.Scope, string) (extractor.Input, error)
	selectParser   func(context.Context, store.Scope, store.Item) (string, error)
	cleanReplaced  bool
	cleanArtifacts func(context.Context, store.Scope, int64, map[string]string) error
	chunker        chunking.Strategy
	batchSize      int
	graphIndex     *BuiltinGraphKnowledge
	graphConfig    *graphIndexConfig
	hybrid         bool
	searchGraph    GraphKnowledge
}

// ErrNoResults is returned by BuiltinKnowledge.Search when no documents match.
// Callers can distinguish an empty search from a failed retrieval with errors.Is.
var ErrNoResults = errors.New("no relevant documents found")

// New creates a new BuiltinKnowledge instance with the given options.
// 根据给定选项创建内置知识库。
func New(opts ...Option) *BuiltinKnowledge {
	dk := &BuiltinKnowledge{}
	dk.gen.gate = make(chan struct{}, 1)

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

// Worker returns the borrowed task submitter, or nil when none is configured.
func (dk *BuiltinKnowledge) Worker() worker.Worker {
	return dk.worker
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

// Search implements the Knowledge interface.
// It uses the built-in retriever for the complete RAG pipeline with context awareness.
// 通过内置检索器实现支持上下文的完整 RAG 检索流程。
func (dk *BuiltinKnowledge) Search(ctx context.Context, req *SearchRequest) (_ *SearchResult, err error) {
	if len(dk.hooks) == 0 {
		return dk.search(ctx, req)
	}
	e := HookEvent{Stage: "search"}
	if dk.searchScope != nil {
		e.Scope = *dk.searchScope
	}
	defer func() { dk.hooks.report(ctx, e, err) }()
	if req == nil {
		return nil, fmt.Errorf("search request cannot be nil")
	}
	request := *req
	if err := dk.hooks.beforeSearch(ctx, &e, &request); err != nil {
		return nil, err
	}
	dk.hooks.progress(ctx, &e, "search")
	result, err := dk.search(ctx, &request)
	if err != nil {
		return nil, err
	}
	if err := dk.hooks.afterSearch(ctx, &e, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (dk *BuiltinKnowledge) search(ctx context.Context, req *SearchRequest) (*SearchResult, error) {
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
	if searchMode == retriever.SearchModeGraph && dk.searchScope == nil {
		return nil, errors.New("graph evidence search requires a search scope")
	}
	if searchMode != retriever.SearchModeGraph && req.Query == "" && hasSearchFilter(req.SearchFilter) {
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

	r := dk.retriever
	if scope := dk.searchScope; scope != nil {
		if scope.KnowledgeID <= 0 || isNil(dk.knowStore) {
			return nil, fmt.Errorf("scoped search requires a knowledge store and a positive knowledge ID")
		}
		scoped := &retriever.Scoped{
			Vector: r, Store: dk.knowStore, Scope: *scope,
			AnswerStrategy: dk.gen.faq.AnswerStrategy, RejectFAQ: dk.gen.faq.Hooks.Reject,
			Hybrid: dk.hybrid, Reranker: dk.reranker,
		}
		if !isNil(dk.searchGraph) {
			scoped.Graph = dk.graphEvidence
		}
		r = scoped
	} else if dk.hybrid {
		return nil, fmt.Errorf("hybrid search requires a search scope")
	}
	result, err := r.Retrieve(ctx, retrieverReq)
	if err != nil {
		return nil, fmt.Errorf("retrieval failed: %w", err)
	}
	hits := result.Documents
	if len(hits) == 0 {
		return nil, ErrNoResults
	}

	// Return the best result.
	// 返回最匹配的结果。
	bestDoc := hits[0]
	content := bestDoc.Document.Content
	documents := make([]*Result, 0, len(hits))
	for _, doc := range hits {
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

func isNil(value any) bool {
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	}
	return false
}

// convertToInt converts any to int, handling JSON unmarshaling type conversion
// 将任意值转换为整数，兼容 JSON 反序列化后的数值类型。
func convertToInt(value any) (int, bool) {
	if isNil(value) {
		return 0, false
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
