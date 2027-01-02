# Knowledge 使用文档

![Knowledge Chunking Viewer](../../assets/img/knowledge/chunk-viewer.png)

## 快速开始

实例注册[来源处理器和解析器](source.md)。调用 `kb.Add` 提交类型匹配的输入，在 Asynq 或 Hatchet 消费端注册 `kb.HandleTask`。消费者完成索引后即可检索。未配置 Worker 时提交失败。

**破坏性变更。** 已移除同步加载入口、文档源列表、自动同步和加载回调。使用 [Store](management.md) 管理知识。可按[环境说明](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge#environment) 准备 PostgreSQL 和 Redis，运行 [basic 示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/basic)。

## 知识处理任务

`Add` 校验作用域和来源参数，只提交一次任务，返回后端 ID。没有 Worker 时直接报错。消费端调用 `HandleTask`，在同一任务内按顺序处理来源交付的每份资料。两个进程可各自创建实例，使用相同的来源标识和输入类型。部署新版 Store 前先执行 `knowledge/store/postgres/migrations/004_parser_key.sql`（含 ParadeDB）或 MySQL 目录下的同名迁移。

下例由宿主提供 `db`、飞书处理器、解析器和按库授权的原件打开函数。`openOriginal(ctx, scope, uri)` 返回 `(extractor.Input, error)`。库在解析后关闭可关闭的读流。若提供 `Input.SaveAsset`，还会保存 `layout.json`。默认每个非空布局块生成一个分块，可通过 `WithChunker` 继续切分。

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

适配模块使用 Go 1.24.0。将处理函数注册到宿主的 `*asynq.ServeMux`，由宿主启动 Asynq Server。提交端和消费端使用相同的 Redis 和队列。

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

适配模块使用 Go 1.26.10。两端使用相同的 Hatchet 命名空间。宿主调用 `consumer.StartBlocking(ctx)` 启动消费进程。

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

### 任务时选择解析器

注册解析器决定可用的标识。同一标识对应的解析器取决于条目和当前宿主配置时，使用 `WithParserSelector`：

```go
processor := knowledge.New(knowledge.WithKnowStore(db),
    knowledge.WithParsers(bindings),
    knowledge.WithParserSelector(func(ctx context.Context, scope store.Scope, item store.Item) (string, error) {
        return selectParser(ctx, scope, item)
    }),
    knowledge.WithOriginalOpener(openOriginal),
)
```

选择函数只在 `ItemIngest` 需要解析原件（条目不是 `ready`）时执行。它接收已保存的条目，返回已注册的解析器标识。返回空字符串保持已存标识；选择变化时先保存新标识再解析。已就绪条目的索引重放不调用选择函数。选择函数返回错误或未知标识时，条目会标为 `failed`，原分块保持不变。

### 提交来源和处理单件

```go
kb := knowledge.New(knowledge.WithKnowStore(db), sources, knowledge.WithWorker(submitter))
id, err := kb.Add(ctx, scope, "feishu", feishu.Input{DocumentID: docID})
```

只传能以注册类型进行 JSON 往返的参数。不要传凭据、文件流或文件系统。已保存的文件传 `file.Input.URI`。目录和混合来源可在消费端注册 `ResolveRoot`。来源任务关闭自动重试，重复提交或重复投递仍可能新增重复记录。首错停止，保留已完成的知识。可以在消费回调中用 `errors.As` 提取 `*knowledge.ItemError`，再按 `ItemID` 单独提交。

```go
reindexID, err := kb.ReindexItem(ctx, scope, itemID)
reprocessID, err := kb.ReprocessItem(ctx, scope, itemID)
```

`ReindexItem` 提交 `ItemIngest`，不改变条目状态。已就绪的知识重写已配置的索引，启用图索引或关系抽取时重放已存结果；其他条目从原件重新处理。`ReprocessItem` 先将条目设为 `pending`，再提交任务，因此总会重新解析原件。若状态修改后投递失败，条目保持待处理，可再次调用 `ReindexItem` 或投递 `worker.ItemIngest`。`RestoreItem(ctx, scope, itemID, key)` 提交历史版本对应的 `Restore` 任务，`Maintain(ctx, scope)` 和 `Audit(ctx, scope)` 分别提交维护和巡检任务。这些方法都返回后端任务 ID。

单件任务沿用后端重试配置，复用已保存的原件和解析器标识；解析器选择函数可以更新该标识。宿主负责队列与索引访问隔离、消费进程启停和客户端关闭。

### 删除与清理

通过 `kb.DeleteItem(ctx, scope, itemID)` 或 `kb.DeleteKnowledge(ctx, scope)` 删除。两者都返回任务 ID 和错误。宿主先授权，Store 软删除后，按作用域回读的检索立即隐藏数据。直接调用 Store 的删除方法只做软删除。

消费端使用入库时的向量库和图谱。处理器只清理已删除的目标，逐条撤回向量和图谱证据，保留其他来源仍在使用的关系、实体和种子向量，最后删除该条记录和分块。内置 SQL Store 实现 `store.Cleaner`，AGE 实现 `graphstore.EvidencePruner`。若使用了 `SaveAsset`，请在消费端设置 `knowledge.WithArtifactCleaner`，按条目释放解析产物并保留共享对象。产物映射的 `layout` 保存布局地址，`asset:<name>` 保存解析器写入的图片、关键帧等资源地址。原件由宿主管理。

宿主显式将条目设为待处理并再次提交 `worker.ItemIngest`（例如调用 `kb.ReprocessItem`）时，可配置 `knowledge.WithReplacementCleanup()`。解析成功后，框架会在覆盖旧分块前撤回旧向量和图谱证据，清理新布局不再使用的产物。宿主需串行处理同一条目的写入，并保证清理可以重试。默认关闭，已就绪条目的索引重试不受影响。

投递失败后，按原作用域重新提交 `worker.Task{Type: worker.Cleanup, Scope: scope, ItemID: itemID}`。整库清理将 `ItemID` 置零。清理失败会保留当前记录供重试，外部清理操作须可重复执行。

## 生命周期 Hook

在实际执行 `HandleTask` 或 `Search` 的实例上注册 `knowledge.WithHooks`。同一阶段按注册顺序同步执行，零值不做任何处理。以下示例假设库已定义布尔字段 `published`，并在现有 `opts` 中加入筛选和错误记录。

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

- `BeforeIngest` 逐条校验知识。`BeforeParse` 可调整文件名、类型和大小。`AfterParse` 和 `BeforeChunk` 修改布局，`AfterChunk` 修改分块后会重新校验。处理失败会中止，保留原分块。
- 已配置索引时，`BeforeIndex` 可给非父块补充库内已定义的字段。字段会校验类型，不能覆盖已有字段或修改归属。已就绪知识重试直接复用分块和字段。
- `AfterIndex` 在所有已配置索引写完后触发，`AfterIngest` 在每份知识成功后触发。失败的通知单独记录，若上下文仍有效则重试一次。回调须支持并发和重复投递。
- `BeforeSearch` 只能追加 AND 条件，`AfterSearch` 只返回格式化后的正文。`OnProgress` 和 `OnError` 用于观察阶段和错误。任务尝试次数从 1 开始，直接调用没有后端任务 ID。

## 带出处的混合检索

`WithSearchScope` 会按授权范围回读仍可见的分块。每个命中的 `Document.Metadata` 包含 `item_id`、`chunk_id`。有定位信息时，`source.MetaLocations` 提供 `[]location.Span`，每项包含贡献分块的 `block_id`、页码、归一化框或单元格范围、音视频毫秒区间或 UTF-8 字节区间，区间起点包含、终点不包含。返回父段落时仍定位到命中的子分块。搜索工具默认保留该字段。宿主按知识 ID 鉴权后打开原件，搜索结果不附加原件 URI。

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

- **建图。** `g` 由 `knowledge.NewGraphKnowledge` 创建，图存储和图节点向量索引由宿主按授权范围隔离。开启 `WithGraphExtraction` 后，消费端会把每个可检索分块的文本发给指定模型，包括语音转录和画面描述。解析器自带图谱时跳过模型。每块最多 32 条关系，主客体必须出现在原文中。同库同名实体共用节点。主语、谓语、宾语完全相同的关系共用一个节点，每个来源分块通过独立的 `SUPPORTS` 边关联。关系由模型推断，仍需核对原文。
- **检索。** `WithHybridSearch(nil)` 合并全文和向量，传入实现 `knowledge.GraphKnowledge` 的 `g` 后再加入图谱证据。业务存储须实现 `store.ChunkSearcher`，PostgreSQL 需执行 `003_fulltext.sql`。有文本的混合查询支持附加筛选。向量请求携带筛选，融合前按可见原文核对三路候选的文档 ID、元数据和条件树。使用 `metadata.<字段名>` 引用业务字段。全文和图谱各自最多扩大候选窗口三次，每次翻倍，仍可能少于请求条数。传入图谱后，`retriever.SearchModeGraph` 只返回图谱关联的可见原文，跳过分块向量和全文检索。查无结果时可用 `errors.Is(err, knowledge.ErrNoResults)` 判断。
- **排序。** 每路默认取 10 条，按分块 ID 去重，使用倒数排名融合（RRF，常量 60），按所有通道均排第一的分数归一化，再应用 `MinScore`。内置检索器只改写一次查询，各路共用改写结果。融合后回读可见原文，将同一知识下命中同一父段落的子块合并，保留排名最靠前的子块定位。父段落不可见时保留可见子块。`WithReranker` 对合并后的正文统一重排一次，最后按 `MaxResults` 截断。自定义检索器返回的顺序作为向量通道的排名。任一路出错都会返回错误。全文或图谱单独命中的结果可能没有向量索引中的标题和扩展元数据。

**已有数据。** 首次启用抽取时，将要补建图谱的旧知识设为 `pending` 后重新处理。分块的内部元数据 `cool_agent_go_relations` 保存结构化关系数组，供索引失败时重试。旧版 JSON 字符串仍可读取，重试无需再调用模型。内置图检索用同一个查询向量分别查实体和关系，再沿 `SUBJECT`、`OBJECT` 和 `SUPPORTS` 回查可见原文。两路都没有结果时回查旧索引。升级时建议对存有关系的知识重放单件任务，以免新旧索引混用时漏掉旧结果。

**解析器自带图谱。** 分块和图谱重试数据（内部元数据 `cool_agent_go_parser_graph`）先一起提交，再写图索引。写图失败后重试单件任务即可。代码解析器用相同的块 ID 和节点 ID 关联来源，混合检索可返回文件路径和行号。自定义分块器应保留块元数据。旧数据缺少解析器图谱快照时，先设为 `pending` 再重新处理。直接调用图谱工具时，宿主仍需隔离访问、清理已删除或替换的旧节点。

## 与 Agent 集成

Knowledge 系统提供了搜索工具，可以将知识库能力集成到 Agent 中。

### 构建 Knowledge 实例

消费端完成索引后，将相同的向量存储和嵌入器提供给检索实例。

```go
kb := knowledge.New(knowledge.WithEmbedder(embedder), knowledge.WithVectorStore(vectorStore))
```

### 搜索工具

#### KnowledgeSearchTool

基础搜索工具，支持语义搜索和静态过滤：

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

智能过滤搜索工具，Agent 可以根据用户查询自动构建过滤条件。

按知识库的字段定义指定允许的字段。值列表为空时由模型推断。

```go
sourcesMetadata := map[string][]any{
    "metadata.category": {"doc", "blog"},
    "metadata.author_id": nil,
}
filterSearchTool := knowledgetool.NewAgenticFilterSearchTool(
    kb,                    // Knowledge 实例
    sourcesMetadata,       // 元数据信息
    knowledgetool.WithToolName("knowledge_search_with_filter"),
    knowledgetool.WithToolDescription("Search the knowledge base with intelligent metadata filtering."),
    knowledgetool.WithMaxResults(10), // 返回最多 10 个结果
)
```

> 详细配置说明请参考 [过滤器文档](filter.md#启用智能过滤器)。

#### 搜索工具配置选项

`NewKnowledgeSearchTool` 和 `NewAgenticFilterSearchTool` 都支持以下配置选项：


| 选项                          | 说明                                                        | 默认值                                                          |
| ------------------------------- | ------------------------------------------------------------- | ----------------------------------------------------------------- |
| `WithToolName(name)`          | 设置工具名称                                                | `"knowledge_search"` / `"knowledge_search_with_agentic_filter"` |
| `WithToolDescription(desc)`   | 设置工具描述                                                | 默认描述                                                        |
| `WithMaxResults(n)`           | 设置返回的最大文档数量                                      | `10`                                                            |
| `WithMinScore(score)`         | 设置最小相关性分数阈值（0.0-1.0），低于此分数的文档将被过滤 | `0.0`                                                           |
| `WithFilter(map)`             | 设置静态元数据过滤（简单 AND 逻辑）                         | `nil`                                                           |
| `WithConditionedFilter(cond)` | 设置复杂过滤条件（支持 AND/OR/嵌套逻辑）                    | `nil`                                                           |

> **提示**: 每个返回的文档包含文本内容、元数据和相关性分数，按分数降序排列。

### 集成方式

#### 方式一：手动添加工具（推荐）

使用 `llmagent.WithTools` 手动添加搜索工具，可以灵活配置工具参数，支持同时集成多个知识库：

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

#### 方式二：自动集成

使用 `llmagent.WithKnowledge(kb)` 将 Knowledge 集成到 Agent，框架会自动注册 `knowledge_search` 工具。

> **注意**：自动集成方式简单快捷，但灵活性较低，无法自定义工具名称、描述、过滤条件等参数，也不支持同时集成多个知识库。如需更精细的控制，建议使用手动添加工具的方式。

```go
import (
    "github.com/aqcool/cool-agent-go/agent/llmagent"
)

llmAgent := llmagent.New(
    "knowledge-assistant",
    llmagent.WithModel(modelInstance),
    llmagent.WithKnowledge(kb), // 自动添加 knowledge_search 工具
)
```

## 批量向量化

在消费端实例上配置 `knowledge.WithEmbeddingBatchSize(32)`。每批只包含一条知识的分块。批大小小于 2 或嵌入器未实现 `embedder.BatchEmbedder` 时逐块请求。任务并发度由 Asynq 或 Hatchet 设置。

## 评测对比

我们使用 [RAGAS](https://docs.ragas.io/) 框架对 Cool Agent Go、LangChain、Agno 和 CrewAI 进行了全面的 RAG 质量评测。


> **详细文档**: 完整的评测方案、参数配置和结果分析请参考 [knowledge/README.zh_CN.md](https://github.com/trpc-group/trpc-agent-go-benchmark/blob/main/knowledge/README.zh_CN.md)


### 评测方案

- **数据集**: HuggingFace 文档数据集（[m-ric/huggingface_doc](https://huggingface.co/datasets/m-ric/huggingface_doc)）
- **评估指标**: 7 项 RAGAS 标准指标（Faithfulness、Answer Relevancy、Context Precision 等）
- **对比对象**: Cool Agent Go vs LangChain vs Agno vs CrewAI，使用相同的配置参数

### 配置对齐

为确保公平对比，四个系统使用完全相同的配置：

| 参数 | 配置值 |
|------|--------|
| **System Prompt** | 统一的 5 条核心准则提示词 |
| **Temperature** | 0 |
| **Chunk Size** | 500 |
| **Chunk Overlap** | 50 |
| **Embedding Model** | server:274214 (1024 维) |
| **Vector Store** | PGVector (CrewAI 使用 ChromaDB) |
| **Agent 模型** | DeepSeek-V3.2 |

### 面向特定语料的 Contextual Retrieval 试验

[Contextual Retrieval 示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/contextual-retrieval)基于现有公开的 `extractor.Parser` 和 `extractor.Block.EmbeddingText` 契约，对比原始索引文本与加入上下文后的索引文本，同时仍向 Agent 返回原始 chunk 内容。

这是按语料选择启用的评估方案，不是 Knowledge 的默认行为，也不代表对所有任务均有收益。配对试验需保持模型、Embedder、分块方式、向量存储、检索设置、查询集和评测协议一致；在将父文档发送给配置的上下文模型前，请先阅读示例中的数据处理和成本说明。


## 更多内容

- [向量存储](vectorstore/index.md) - 配置各种向量数据库后端
- [Embedder](embedder.md) - 文本向量化模型配置
- [Reranker](reranker.md) - 检索结果精排
- [Query Enhancer](query-enhancer.md) - 多轮对话查询改写与增强
- [文档源](source.md) - 文件、目录、URL 等知识来源配置
- [Extractor 内容提取](extractor.md) - CoolDoc、DocBolt、MinerU 和统一文档布局
- [过滤器](filter.md) - 基础过滤器和智能过滤器
- [知识库管理](management.md) - 知识元数据和处理状态
- [常见问题](troubleshooting.md) - 常见问题说明
