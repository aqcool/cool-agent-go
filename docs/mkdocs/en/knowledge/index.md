# Knowledge Documentation

![Knowledge Chunking Viewer](../../assets/img/knowledge/chunk-viewer.png)

## Quick Start

Use [source handlers](source.md) and parsers registered on the instance. Submit a typed input with `kb.Add`. Run `kb.HandleTask` on Asynq or Hatchet. Search after the consumer has indexed the item. Without a worker, submission fails.

**Breaking change.** The synchronous loader, document source lists, automatic synchronization and load callbacks have been removed. Use [Store](management.md) to manage items. For a runnable example with PostgreSQL and Redis, see [basic](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/basic) and its [setup](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge#environment).

## Knowledge processing tasks

`Add` checks the scope and input, submits one task and returns its backend ID. It fails without a worker. The consumer calls `HandleTask` to process each material in order within that task. Separate processes can use separate instances with matching source keys and input types. Before upgrading Store, apply `knowledge/store/postgres/migrations/004_parser_key.sql` for PostgreSQL or ParadeDB, or its MySQL counterpart.

Supply the store, Feishu handler, parser and a scope-authorizing `openOriginal(ctx, scope, uri)` returning `(extractor.Input, error)`. Knowledge closes closable readers after parsing and saves `layout.json` when `Input.SaveAsset` is set. Each nonempty layout block becomes one chunk by default. Use `WithChunker` to split it further.

```go
// import "github.com/aqcool/cool-agent-go/knowledge/source/feishu"

sources := knowledge.WithSourceHandlers([]knowledge.SourceBinding{
    knowledge.BindSource("feishu", feishuHandler),
})
processor := knowledge.New(knowledge.WithKnowStore(db), sources,
    knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "markdown", Parser: markdownParser},
        {Key: "pdf", Parser: pdfParser},
    }),
    knowledge.WithOriginalOpener(openOriginal),
)
handle := processor.HandleTask
```

### Asynq

The adapter module uses Go 1.24.0. Register the handler on the host's `*asynq.ServeMux` and start the Asynq server with that mux. Use the same Redis and queue on both sides.

```go
// import jobasynq "github.com/aqcool/cool-agent-go/knowledge/worker/asynq"
// import "github.com/hibiken/asynq"

submitter := jobasynq.New(client, asynq.MaxRetry(3))
handler := jobasynq.NewHandler(handle)
mux.Handle(jobasynq.SourceTaskName, handler)
mux.Handle(jobasynq.TaskName, handler)
mux.Handle(jobasynq.CleanupTaskName, handler)
```

### Hatchet

The adapter module uses Go 1.26.10. Use the same Hatchet namespace on both sides. Start the consumer with `consumer.StartBlocking(ctx)`.

```go
// import jobhatchet "github.com/aqcool/cool-agent-go/knowledge/worker/hatchet"
// import hatchet "github.com/hatchet-dev/hatchet/sdks/go"

submitter := jobhatchet.New(client)
task, err := jobhatchet.NewTask(client, handle, hatchet.WithRetries(3))
if err != nil {
    return err
}
sourceTask, err := jobhatchet.NewSourceTask(client, handle)
if err != nil {
    return err
}
cleanup, err := jobhatchet.NewCleanupTask(client, handle, hatchet.WithRetries(3))
if err != nil {
    return err
}
consumer, err := client.NewWorker("knowledge", hatchet.WithWorkflows(sourceTask, task, cleanup))
if err != nil {
    return err
}
```

### Choose a parser during item tasks

Registering parsers fixes the available keys. Use `WithParserSelector` when the parser for an item depends on the item and current host configuration:

```go
processor := knowledge.New(knowledge.WithKnowStore(db),
    knowledge.WithParsers(bindings),
    knowledge.WithParserSelector(func(ctx context.Context, scope store.Scope, item store.Item) (string, error) {
        return selectParser(ctx, scope, item)
    }),
    knowledge.WithOriginalOpener(openOriginal),
)
```

The selector runs for `ItemIngest` only when the item is not `ready` and its original will be parsed. It receives the stored item and returns a registered key. An empty key keeps the stored parser; a changed key is saved before parsing. Index replays of ready items skip the selector. A selector error or unknown key marks the item `failed` without replacing its previous chunks.

### Submit a source and process one item

```go
kb := knowledge.New(knowledge.WithKnowStore(db), sources, knowledge.WithWorker(submitter))
id, err := kb.Add(ctx, scope, "feishu", feishu.Input{DocumentID: docID})
```

Use JSON-compatible arguments of the registered type. Keep credentials, streams and filesystems out of the queue. Pass `file.Input.URI` for stored files and configure `ResolveRoot` on directory or auto handlers in the consumer. Source tasks disable automatic retries. Duplicate submissions or deliveries can still create duplicates. The first failure stops the batch and preserves prior commits. In the consumer, use `errors.As` to extract `*knowledge.ItemError` and submit its `ItemID` separately.

```go
reindexID, err := kb.ReindexItem(ctx, scope, itemID)
reprocessID, err := kb.ReprocessItem(ctx, scope, itemID)
```

`ReindexItem` submits `ItemIngest` without changing item status. Ready items refresh configured indexes and replay stored parser graphs or relations; other items are processed from their originals. `ReprocessItem` marks the item `pending` first and always parses the original again. If submission fails after that status change, the item remains pending; submit it again with `ReindexItem` or `worker.ItemIngest`. `RestoreItem(ctx, scope, itemID, key)` submits `Restore` for a retained history key, while `Maintain(ctx, scope)` and `Audit(ctx, scope)` submit their maintenance tasks. All return the backend task ID.

Item tasks retain backend retry settings and reuse the saved original and parser key unless a selector changes it. The host isolates queue and index access, starts and stops consumers and closes clients.

### Deletion and cleanup

After authorizing the caller, use `kb.DeleteItem(ctx, scope, itemID)` or `kb.DeleteKnowledge(ctx, scope)`. Both return a task ID and an error. Scoped searches hide the target as soon as the soft delete commits. Direct Store deletes only perform the soft delete.

Configure the consumer with the same vector and graph stores used for indexing. It releases vectors and graph evidence for deleted items, preserving relations, entities and seeds with remaining sources. It then removes each item and its chunks. The built-in SQL stores implement `store.Cleaner`. AGE implements `graphstore.EvidencePruner`. If ingestion uses `SaveAsset`, register `knowledge.WithArtifactCleaner` on the consumer to release derived assets and retain shared objects. The reference map contains `layout` and an `asset:<name>` entry for each named asset saved by the parser. Originals remain host-owned.

For explicit reprocessing, submit `kb.ReprocessItem` or mark the item pending and enqueue `worker.ItemIngest` with `knowledge.WithReplacementCleanup()` configured on the consumer. After parsing, the consumer retires old vectors, graph evidence and unused assets before replacing chunk IDs. Serialize writes per item and make cleanup retryable. This is off by default and does not affect ready-item index retries.

If submission fails after deletion, enqueue `worker.Task{Type: worker.Cleanup, Scope: scope, ItemID: itemID}` again. Use zero for the item ID when reclaiming a deleted knowledge base. Failed cleanup retains the current item for retry. External cleanup operations must be idempotent.

## Lifecycle hooks

Register `knowledge.WithHooks` on the instance that runs `HandleTask` or `Search`. Callbacks run synchronously in registration order for each stage. The zero value does nothing. This example adds a restriction and error reporting to existing options for a knowledge base with a boolean `published` field.

```go
hooks := knowledge.Hooks{
    BeforeSearch: func(ctx context.Context, event knowledge.HookEvent, query string) (*searchfilter.UniversalFilterCondition, error) {
        return searchfilter.Equal("metadata.published", true), nil
    },
    OnError: func(ctx context.Context, event knowledge.HookEvent, err error) {
        log.Printf("stage=%s task=%s item=%d attempt=%d err=%v", event.Stage, event.TaskID, event.ItemID, event.Attempt, err)
    },
}
opts = append(opts, knowledge.WithHooks(hooks))
```

- `BeforeIngest` validates each item. `BeforeParse` may adjust filename, media type and size. `AfterParse` and `BeforeChunk` edit the layout. Edits by `AfterChunk` are validated again. Processing failures preserve previously committed chunks.
- With indexing enabled, `BeforeIndex` may supply schema-defined fields for non-parent chunks. Values are type checked and cannot overwrite existing fields or identity. Ready-item retries reuse the saved chunks and fields.
- `AfterIndex` runs after all configured indexes succeed and `AfterIngest` after each successful item. A failed notification is logged and retried once if the context is active. Callbacks must handle concurrency and repeated delivery.
- `BeforeSearch` can only add an AND condition. `AfterSearch` returns formatted passage text. Use `OnProgress` and `OnError` to observe stages and failures. Delivery attempts start at one. Direct calls have no backend task ID.

## Hybrid search with source locations

`WithSearchScope` checks the visibility of indexed chunks against the authorized store. Each hit carries `item_id` and `chunk_id` in `Document.Metadata`. When available, `source.MetaLocations` contains `[]location.Span`; each span identifies a contributing block with `block_id`, a page and normalized box or sheet range, a millisecond media interval, or a UTF-8 byte interval. Ranges exclude the end. The locations point to the matched child even when the response includes its parent. The search tool preserves them by default. Authorize access by item ID before opening the original. Search does not add its URI.

```go
// Add to the worker options alongside the source and parser bindings.
workerOptions = append(workerOptions, knowledge.WithGraphIndex(g, knowledge.WithGraphExtraction(llm)))

// Use a separate search instance for each authorized scope.
kb := knowledge.New(
    knowledge.WithKnowStore(db), knowledge.WithSearchScope(scope),
    knowledge.WithVectorStore(vectors), knowledge.WithEmbedder(emb),
    knowledge.WithHybridSearch(g), knowledge.WithReranker(ranker),
)
result, err := kb.Search(ctx, &knowledge.SearchRequest{Query: query, MaxResults: 5})
if err != nil {
    return err
}
locations, ok := result.Document.Metadata[source.MetaLocations].([]location.Span)
if ok {
    for _, loc := range locations {
        if loc.StartMS != nil && loc.EndMS != nil {
            fmt.Println(loc.BlockID, *loc.StartMS, *loc.EndMS)
        }
    }
}
```

- **Indexing.** Create `g` with `knowledge.NewGraphKnowledge` and isolate its graph and seed vector stores per authorized scope. Enabling `WithGraphExtraction` sends each searchable chunk's text, including transcripts and captions, to the supplied model. Parsers that supply a graph skip extraction. Each chunk supports up to 32 relations. Both entity names must occur in the text. Identical names share a node within a scope. Identical subject, predicate and object triples share a relation node within the same scope. Each contributing chunk has its own `SUPPORTS` edge. Check model predictions against that source.
- **Retrieval.** Use `WithHybridSearch(nil)` for full-text and vector search. Pass a `knowledge.GraphKnowledge` implementation to include graph evidence. The store must implement `store.ChunkSearcher`. Apply `003_fulltext.sql` on PostgreSQL. Nonblank hybrid queries support filters. The vector request retains its filters. Before fusion, all channels are checked against visible source documents by document ID, metadata and filter conditions. Use `metadata.<key>` for business fields. The full-text and graph candidate windows can each double up to three times. Fewer hits may be returned. With a graph configured, `retriever.SearchModeGraph` returns only visible supporting passages and skips chunk vector and full-text retrieval. Check `errors.Is(err, knowledge.ErrNoResults)` for an empty search.
- **Ranking.** Each channel requests 10 hits by default. Reciprocal rank fusion (offset 60) counts each chunk once per channel and normalizes against a first-place hit in every channel before applying `MinScore`. The default retriever enhances the query once for all channels. Search fetches visible text, merges children of each visible parent within an item, and retains the highest-ranked child’s location. If a parent is unavailable, its visible children remain separate. The configured reranker runs once on the merged text before `MaxResults` is applied. A custom retriever supplies vector candidates in its own order. Any channel error fails the search. Hits found only through text or graph search may lack vector-index titles and extra metadata.

**Existing data.** Mark older items `pending` and reprocess them to extract relations for the first time. Chunks retain a structured array under the internal metadata key `cool_agent_go_relations`. Index retries also read legacy JSON strings and reuse the stored relations without calling the model. The built-in graph searches entities and relations separately with one query embedding. It follows `SUBJECT`, `OBJECT` and `SUPPORTS` to fetch visible source text. Untyped seeds are queried when both searches miss. Replay items with stored relations during upgrades to avoid missing older results in a mixed index.

**Parser graphs.** Chunks and graph fragments (internal metadata key `cool_agent_go_parser_graph`) commit together before indexing. Retry the item task if indexing fails. The code parser uses matching block and node IDs so hybrid hits can include file paths and line numbers. Custom chunkers should preserve block metadata. Mark older items without parser graph snapshots `pending` and reprocess them. When exposing graph tools directly, isolate access and clean up nodes for deleted or replaced chunks.

## Agent Integration

The Knowledge system provides search tools to integrate knowledge base capabilities into Agents.

### Search Tools

#### KnowledgeSearchTool

Basic search tool supporting semantic search and static filtering:

```go
import (
    knowledgetool "github.com/aqcool/cool-agent-go/knowledge/tool"
)

searchTool := knowledgetool.NewKnowledgeSearchTool(
    kb,
    knowledgetool.WithToolName("knowledge_search"),
    knowledgetool.WithToolDescription("Search for relevant information in the knowledge base."),
    knowledgetool.WithMaxResults(10),
    knowledgetool.WithMinScore(0.5),
)
```

#### AgenticFilterSearchTool

Intelligent filter search tool, Agent can automatically build filter conditions based on user queries.

Choose allowed fields from the knowledge schema. Leave the value list empty to let the model infer values.

```go
sourcesMetadata := map[string][]any{
    "metadata.category": {"doc", "blog"},
    "metadata.author_id": nil,
}
filterSearchTool := knowledgetool.NewAgenticFilterSearchTool(
    kb,                    // Knowledge instance
    sourcesMetadata,       // Metadata information
    knowledgetool.WithToolName("knowledge_search_with_filter"),
    knowledgetool.WithToolDescription("Search the knowledge base with intelligent metadata filtering."),
    knowledgetool.WithMaxResults(10), // Return max 10 results
)
```

> Detailed configuration instructions please refer to [Filter Documentation](filter.md#enabling-intelligent-filters).

#### Search Tool Configuration Options

Both `NewKnowledgeSearchTool` and `NewAgenticFilterSearchTool` support the following configuration options:

| Option | Description | Default |
|--------|-------------|---------|
| `WithToolName(name)` | Set tool name | `"knowledge_search"` / `"knowledge_search_with_agentic_filter"` |
| `WithToolDescription(desc)` | Set tool description | Default description |
| `WithMaxResults(n)` | Set maximum number of documents to return | `10` |
| `WithMinScore(score)` | Set minimum relevance score threshold (0.0-1.0), documents below this score will be filtered | `0.0` |
| `WithFilter(map)` | Set static metadata filter (simple AND logic) | `nil` |
| `WithConditionedFilter(cond)` | Set complex filter conditions (supports AND/OR/nested logic) | `nil` |

> **Tip**: Each returned document contains text content, metadata, and relevance score, sorted by score in descending order.

### Integration Methods

#### Method 1: Manual Tool Addition (Recommended)

Use `llmagent.WithTools` to manually add search tools with flexible configuration and support for multiple knowledge bases:

```go
import (
    "github.com/aqcool/cool-agent-go/agent/llmagent"
    "github.com/aqcool/cool-agent-go/tool"
)

llmAgent := llmagent.New(
    "knowledge-assistant",
    llmagent.WithModel(modelInstance),
    llmagent.WithTools([]tool.Tool{searchTool, filterSearchTool}),
)
```

#### Method 2: Automatic Integration

Use `llmagent.WithKnowledge(kb)` to integrate Knowledge into the Agent, and the framework will automatically register the `knowledge_search` tool.

> **Note**: The automatic integration method is simple and quick, but less flexible. It doesn't allow customizing tool names, descriptions, filter conditions, or other parameters, and doesn't support integrating multiple knowledge bases simultaneously. For more fine-grained control, it's recommended to use the manual tool addition approach.

```go
import (
    "github.com/aqcool/cool-agent-go/agent/llmagent"
)

llmAgent := llmagent.New(
    "knowledge-assistant",
    llmagent.WithModel(modelInstance),
    llmagent.WithKnowledge(kb), // Automatically adds knowledge_search tool
)
```

## Batch embedding

Pass `knowledge.WithEmbeddingBatchSize(32)` to the consumer instance. A batch contains chunks from one item. Values below two and embedders without `embedder.BatchEmbedder` use single requests. Control task concurrency in Asynq or Hatchet.

## Evaluation and Comparison

We have conducted comprehensive RAG quality evaluation of Cool Agent Go, LangChain, Agno, and CrewAI using the [RAGAS](https://docs.ragas.io/) framework.

> **Detailed Documentation**: For complete evaluation plan, parameter configuration, and result analysis, please refer to [knowledge/README.md](https://github.com/trpc-group/trpc-agent-go-benchmark/blob/main/knowledge/README.md)


### Evaluation Plan

- **Dataset**: HuggingFace Documentation Dataset ([m-ric/huggingface_doc](https://huggingface.co/datasets/m-ric/huggingface_doc))
- **Metrics**: 7 standard RAGAS metrics (Faithfulness, Answer Relevancy, Context Precision, etc.)
- **Comparison**: Cool Agent Go vs LangChain vs Agno vs CrewAI with identical configuration parameters

### Configuration Alignment

To ensure fair comparison, all four systems use identical configurations:

| Parameter | Configuration |
|-----------|----------------|
| **System Prompt** | Unified 5-rule constraint prompt |
| **Temperature** | 0 |
| **Chunk Size** | 500 |
| **Chunk Overlap** | 50 |
| **Embedding Model** | server:274214 (1024 dims) |
| **Vector Store** | PGVector (CrewAI uses ChromaDB) |
| **Agent Model** | DeepSeek-V3.2 |

### Corpus-Specific Contextual Retrieval Trial

The [contextual retrieval example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/contextual-retrieval) uses the existing public `extractor.Parser` and `extractor.Block.EmbeddingText` contracts to compare original and contextualized index text while returning the original chunk content to the Agent.

This is an opt-in, corpus-specific evaluation recipe, not a default Knowledge behavior or a claim of general benefit. Keep the model, embedder, chunking, vector store, retrieval settings, query set, and evaluation protocol identical between variants, and review the example's data-handling and cost notes before sending parent documents to the configured context model.


## More Content

- [Document parsing](extractor.md) - CoolDoc, DocBolt, MinerU and shared layouts
- [Vector Store](vectorstore/index.md) - Configure various vector database backends
- [Embedder](embedder.md) - Text vectorization model configuration
- [Reranker](reranker.md) - Retrieval result reranking
- [Query Enhancer](query-enhancer.md) - Multi-turn query rewriting and enhancement
- [Document Sources](source.md) - File, directory, URL, and other knowledge source configuration
- [Filters](filter.md) - Basic filters and intelligent filters
- [Knowledge Base Management](management.md) - Item metadata and processing status
- [Common Issues](troubleshooting.md) - Common issues and solutions
