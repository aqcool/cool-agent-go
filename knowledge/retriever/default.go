package retriever

import (
	"context"
	"errors"

	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
)

// DefaultRetriever implements the complete RAG pipeline.
// 实现完整的检索增强生成流程。
type DefaultRetriever struct {
	embedder      embedder.Embedder       `desc:"文本嵌入器"`
	vectorStore   vectorstore.VectorStore `desc:"向量存储"`
	queryEnhancer query.Enhancer          `desc:"查询增强器"`
	reranker      reranker.Reranker       `desc:"结果重排器"`
}

// Option represents a functional option for configuring DefaultRetriever.
// 配置默认检索器的函数式选项。
type Option func(*DefaultRetriever)

// WithEmbedder sets the embedder for the retriever.
// 设置检索器使用的向量化器。
func WithEmbedder(e embedder.Embedder) Option {
	return func(dr *DefaultRetriever) {
		dr.embedder = e
	}
}

// WithVectorStore sets the vector store for the retriever.
// 设置检索器使用的向量存储。
func WithVectorStore(vs vectorstore.VectorStore) Option {
	return func(dr *DefaultRetriever) {
		dr.vectorStore = vs
	}
}

// WithQueryEnhancer sets the query enhancer for the retriever.
// 设置查询增强器。
func WithQueryEnhancer(qe query.Enhancer) Option {
	return func(dr *DefaultRetriever) {
		dr.queryEnhancer = qe
	}
}

// WithReranker sets the reranker for the retriever.
// 设置重排器。
func WithReranker(r reranker.Reranker) Option {
	return func(dr *DefaultRetriever) {
		dr.reranker = r
	}
}

// New creates a new default retriever with the given options.
// 按选项创建默认检索器。
func New(opts ...Option) *DefaultRetriever {
	dr := &DefaultRetriever{}

	for _, opt := range opts {
		opt(dr)
	}

	return dr
}

// Retrieve implements the Retriever interface by executing the complete RAG pipeline.
// It returns an error before processing the query if no vector store is configured.
// 执行完整的检索增强生成流程，实现检索器接口。
func (dr *DefaultRetriever) Retrieve(ctx context.Context, q *Query) (*Result, error) {
	hits, finalQuery, err := dr.candidates(ctx, q)
	if err != nil {
		return nil, err
	}
	return rerank(ctx, dr.reranker, q, finalQuery, hits)
}

func (dr *DefaultRetriever) candidates(ctx context.Context, q *Query) ([]*RelevantDocument, string, error) {
	if dr.vectorStore == nil {
		return nil, "", errors.New("vector store not configured")
	}

	// Step 1: Enhance query (if enhancer is available).
	// 第一步：有增强器时增强查询。
	finalQuery := q.Text
	if dr.queryEnhancer != nil && shouldEnhanceQuery(q) {
		// Create query request with full context.
		// No conversion needed as both use the same type from query package
		// 使用完整上下文构造查询请求，双方共用查询包中的类型，无需转换。
		queryReq := &query.Request{
			Query:     q.Text,
			History:   q.History,
			UserID:    q.UserID,
			SessionID: q.SessionID,
		}
		enhanced, err := dr.queryEnhancer.EnhanceQuery(ctx, queryReq)
		if err != nil {
			return nil, "", err
		}
		finalQuery = enhanced.Enhanced
		if finalQuery != q.Text {
			log.DebugfContext(ctx, "query enhanced: %q -> %q", q.Text, finalQuery)
		}
	}

	// Step 2: Generate embedding.
	// 第二步：生成向量。
	var embedding []float64
	if dr.embedder != nil && finalQuery != "" {
		var err error
		embedding, err = dr.embedder.GetEmbedding(ctx, finalQuery)
		if err != nil {
			return nil, "", err
		}
	}

	// Step 3: Search vector store.
	// 第三步：搜索向量存储。
	searchResults, err := dr.vectorStore.Search(ctx, &vectorstore.SearchQuery{
		Query:      finalQuery,
		Vector:     embedding,
		Limit:      q.Limit,
		MinScore:   q.MinScore,
		Filter:     convertQueryFilter(q.Filter),
		SearchMode: q.SearchMode,
	})
	if err != nil {
		return nil, "", err
	}

	hits := make([]*RelevantDocument, len(searchResults.Results))
	for i, doc := range searchResults.Results {
		hits[i] = &RelevantDocument{Document: doc.Document, Score: doc.Score}
	}
	return hits, finalQuery, nil
}

func rerank(ctx context.Context, ranker reranker.Reranker, q *Query, finalQuery string, hits []*RelevantDocument) (*Result, error) {
	if ranker == nil {
		return &Result{Documents: hits}, nil
	}
	input := make([]*reranker.Result, len(hits))
	for i, hit := range hits {
		input[i] = (*reranker.Result)(hit)
	}
	rerankerResults, err := ranker.Rerank(ctx, &reranker.Query{
		Text: q.Text, FinalQuery: finalQuery,
		History: q.History, UserID: q.UserID, SessionID: q.SessionID,
	}, input)
	if err != nil {
		return nil, err
	}
	finalResults := make([]*RelevantDocument, len(rerankerResults))
	for i, result := range rerankerResults {
		finalResults[i] = &RelevantDocument{
			Document: result.Document,
			Score:    result.Score,
		}
	}

	return &Result{
		Documents: finalResults,
	}, nil
}

// Close implements the Retriever interface.
// 实现检索器的关闭方法。
func (dr *DefaultRetriever) Close() error {
	// Close components if they support closing.
	// 关闭支持关闭操作的组件。
	return nil
}

func shouldEnhanceQuery(q *Query) bool {
	return !(q.Text == "" && q.SearchMode == vectorstore.SearchModeFilter)
}

// convertQueryFilter converts retriever.QueryFilter to vectorstore.SearchFilter.
// 在查询层与检索层之间转换过滤条件。
func convertQueryFilter(qf *QueryFilter) *vectorstore.SearchFilter {
	if qf == nil {
		return nil
	}

	return &vectorstore.SearchFilter{
		IDs:             qf.DocumentIDs,
		Metadata:        qf.Metadata,
		FilterCondition: qf.FilterCondition,
	}
}
