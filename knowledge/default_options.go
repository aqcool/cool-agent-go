package knowledge

import (
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

// Option represents a functional option for configuring BuiltinKnowledge.
// Option 是配置 BuiltinKnowledge 的函数式选项。
type Option func(*BuiltinKnowledge)

// WithKnowStore 注入共享的知识库业务存储，连接由调用方管理。该选项不改变检索后端。
func WithKnowStore(s store.Store) Option {
	return func(k *BuiltinKnowledge) { k.knowStore = s }
}

// WithWorker binds a caller-owned task submitter. A nil value clears it.
// The caller registers and starts consumers separately.
func WithWorker(w worker.Worker) Option {
	if isNil(w) {
		w = nil
	}
	return func(k *BuiltinKnowledge) { k.worker = w }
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

// WithEmbeddingBatchSize limits each batch of chunks from one item. A value
// below two or an embedder without batch support uses single requests.
func WithEmbeddingBatchSize(n int) Option {
	return func(k *BuiltinKnowledge) { k.batchSize = n }
}
