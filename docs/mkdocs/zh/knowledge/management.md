# 知识库管理

宿主校验 `store.Scope`，通过 `knowledge.WithKnowStore(db)` 注入存储。来源处理器按实例注册。每次 [Add](index.md) 投递一个任务。目录或仓库可以产出多条知识。再次提交会追加知识，可能产生重复记录。

## 查看知识与修改元数据

```go
items, err := db.ListItems(ctx, scope, store.ItemQuery{})
if err != nil { return err }
for _, item := range items.Rows {
    chunks, err := db.ListChunks(ctx, scope, item.ID, store.Page{WithTotal: true})
    if err != nil { return err }
    fmt.Println(item.ID, item.Title, item.ProcessStatus, chunks.Total)
}
updated, err := db.PatchMetadata(ctx, scope, itemID, store.MetadataPatch{
    Set: store.Metadata{"category": "documentation"},
})
```

元数据字段需在知识库中预先声明。用 `NextCursor` 读取后续页。修改元数据会保留分块，需要另行刷新外部索引。

内置 SQL Store 实现 `store.ChunkReader`。查看单条分块或按父级筛选时不需要遍历该知识的全部条目：

```go
reader, ok := db.(store.ChunkReader)
if ok {
    chunk, err := reader.GetChunk(ctx, scope, chunkID)
    children, err := reader.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: itemID, ParentID: chunkID})
    roots, err := reader.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: itemID, RootOnly: true})
}
```

与 `GetChunks` 不同，这两个方法返回已存分块，不受知识就绪状态和分块启停影响。`QueryChunks` 在 `ParentID` 为正数时返回其直接子分块，`RootOnly` 返回没有父分块的分块；同时设置返回 `store.ErrInvalid`。目标已删除或不在作用域内时返回 `store.ErrNotFound`。

## 失败恢复

任务状态由队列后端管理。知识状态 `ready` 表示数据库已提交分块，外部向量索引仍可能失败。使用 `kb.ReindexItem`（或投递 `worker.ItemIngest`）可以重写这些分块的索引。解析失败时，同一任务会按已存的解析器标识重新打开原件。需要强制重新解析时调用 `kb.ReprocessItem`，它会将条目标为待处理并提交任务。之前成功的知识会保留。宿主管理原件与外部索引的保留周期。

## FAQ 和 Wiki

两种类型都复用现有表。创建知识库时选 `store.KnowledgeTypeFAQ` 或 `store.KnowledgeTypeWiki`。类型不会自动注册处理器，也不会重写旧分块。

在[来源配置](source.md)中引入 `knowledge/extractor/faq` 和 `knowledge/wiki`。下面的 `selectFAQ` 仅为已授权的 FAQ 原件返回 `"faq"`，`selectMarkdown` 为 Markdown 返回 `"md"`。沿用宿主的原件服务、Worker 和索引配置。

```go
kb := knowledge.New(
    knowledge.WithKnowStore(db), knowledge.WithWorker(submitter),
    knowledge.WithOriginalOpener(openOriginal),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("faq-file", file.Handler{Resolve: originals.Resolve, Select: selectFAQ}),
        knowledge.BindSource("text", text.Handler{Save: originals.Save, Select: selectMarkdown}),
    }),
    knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "faq", Parser: faq.Parser{}, Chunker: chunking.Auto{}},
        {Key: "md", Parser: cooldoc.New(), Chunker: chunking.Auto{}},
    }),
)
```

### FAQ

将 UTF-8 JSON 保存为原件，调用 `kb.Add(ctx, scope, "faq-file", file.Input{URI: uri})`。每份原件可含一个对象或一个数组，最大 32 MiB。需要逐条更新时，每条单独保存。

```json
{
  "standard_question": "如何退款？",
  "similar_questions": ["怎么退费？"],
  "negative_questions": ["如何取消退款？"],
  "answers": ["打开订单，选择申请退款。"]
}
```

检索实例需配置 `WithKnowStore(db)` 和 `WithSearchScope(scope)`。标准问、相似问分别参与召回，同一条目只返回一次，多个答案按顺序用空行分隔。结果元数据包含 `standard_question` 和 `matched_question`。原始问题去除首尾空白、忽略大小写后与反例完全相同时，排除这一条。未限定范围的检索直接返回索引中的问句。

也支持 UTF-8 CSV。对于 CSV 和 XLSX，`Parse` 默认忽略无关列，`ParseStrict` 遇到不支持的列时返回错误。导入 XLSX 时使用 `faq.Parser{Spreadsheet: cooldoc.New()}`，CoolDoc 在独立模块中。表头必填 `standard_question`、`answers`，可选 `similar_questions`、`negative_questions`，也可写成“标准问、答案、相似问、反例”。同一单元格内的多个值按换行分隔。原件打开函数需保留扩展名或正确的 MIME 类型。

每个 FAQ 字段只能出现一次，例如“答案”和 `answers` 同时出现会导致整份导入失败。解析器忽略额外列和整行空白，保留重复问句。每个独立的 XLSX 表格都需要表头。CoolDoc 可能将空行两侧的数据拆成独立表格，此时请重复表头。只有解析器用 `ContinuedFrom` 指向先前的表格且 `HeaderRows` 为 0 时，续表才会沿用原表头。

### Wiki

Wiki 是知识库的组织方式。新库设置 `Type: store.KnowledgeTypeWiki` 和 `MetadataSchema: wiki.Schema()`。已有库先检查同名字段，将缺少的定义合并到原配置后用 `UpdateKnowledge` 保存。未声明 `wiki_slug` 的旧库继续按普通文档处理。

文本、上传文件和飞书等来源沿用各自的处理器和解析器。每份资料对应一个页面。路径区分大小写，省略时使用条目 ID。自定义路径由宿主保证库内唯一。使用批量来源时避免给多份资料指定同一路径。

```go
_, err := kb.Add(ctx, scope, "text", text.Input{
    Title: "支付", ContentType: "text/markdown",
    Content: "# 支付\n\n参见 [[help/refund|退款流程]]",
    Metadata: store.Metadata{
        "wiki_slug": "help/pay", "wiki_aliases": []string{"付款"},
        "wiki_sources": []string{"db://policy/12"},
    },
})
if err != nil { return err }
```

Worker 处理完成后，在授权范围内查找引用 `help/refund` 的页面。

```go
refs, err := db.ListItems(ctx, scope, store.ItemQuery{
    Status: store.StatusEnabled, ProcessStatus: store.ProcessStatusReady,
    Filter: searchfilter.In("metadata.wiki_links", "help/refund"),
    SortBy: "metadata.wiki_slug",
})
```

同样可以过滤 `wiki_slug`（页面）、`wiki_parent`（直属目录，根为 `/`）、`wiki_ancestors`（整个子树）、`wiki_type`、`wiki_aliases`、`wiki_sources`。目录无需单独建页。正文检索可将同一条件传入 `SearchFilter.FilterCondition`。行内代码和代码块中的双括号不计入链接。

Knowledge 在消费任务时从解析后的完整布局提取链接，提交分块前写入页面元数据。可通过已有的 `Hooks.AfterParse` 调用模型整理正文。默认自动维护页面路径和引用关系，来源字段由宿主提供，仅使用可公开的持久标识。

编辑或补处理旧页面时，保留原条目 ID。原件变化时用 `UpdateItem` 保存新地址，路径变化时用 `PatchMetadata` 修改 `wiki_slug`。将处理状态设为 `pending` 后投递 `worker.ItemIngest`。重新解析会刷新目录并移除失效的出链。其他页指向旧路径的链接需由宿主更新。对同一条目串行写入，按需启用 `WithReplacementCleanup()`。已就绪条目的索引重试沿用现有页面信息。再次调用 `Add` 会追加条目。

### 自动生成和跨文档维护

通用、FAQ 和 Wiki 库均可单独或同时开启两种生成能力。以下是新库的配置片段。已有库只补齐 `GenerationSchema()` 缺失的字段（已含 `wiki.Schema()`），合并处理开关并调用 `UpdateKnowledge`，保留原配置。将 `knowledge/faq` 导入为 `faqgen`，沿用上文的解析器、Source、Worker 和原件读写配置。将这些选项加入已有的 `[]knowledge.Option`，再调用 `knowledge.New(opts...)`。

```go
spec.MetadataSchema = knowledge.GenerationSchema()
spec.Processing = map[string]any{"faq": true, "wiki": true, "history": true}

opts = append(opts,
    knowledge.WithFAQGeneration(faqgen.Config{
        Parser: "faq", Save: originals.Save,
        Hooks: faqgen.Hooks{Generate: generateFAQ, Resolve: resolveQuestion},
        AnswerStrategy: "first",
    }),
    knowledge.WithWikiGeneration(wiki.Config{
        Parser: "md", Save: originals.Save,
        Hooks: wiki.Hooks{Extract: extractTopics, Merge: mergeTopic},
    }),
    knowledge.WithMaintenanceLock(withScopeLock),
    knowledge.WithAuditReporter(reportIssues),
)
```

- 宿主回调接收 `context.Context`、`store.Scope` 和一段正文。其余参数和返回值见 `faqgen.Hooks`、`wiki.Hooks`。模型和凭据由宿主管理。原件保存函数必须为不同内容返回不同的持久 URI，同名文件不能互相覆盖。
- `Generate` 返回 `[]extractor.FAQ`，`Extract` 返回 `wiki.Extraction`，两个回调的第二个返回值均为 `error`。主题类型为 `entity` 或 `concept`，需要标题和事实。标准问、标题和别名用于分组。`Resolve` 可选择候选名称，返回空字符串表示新建。未提供 `Merge` 时保留不同答案并标记冲突，Wiki 按条列出事实。`BuildIndex` 可为自动目录添加导语。
- `summary` 配合 `WithSummary` 生成摘要，启用 Wiki 时也能使用提取结果的摘要。`questions` 配合 `WithQuestions` 补充向量检索问法，返回原文。FAQ 默认仅索引问句，`IndexAnswers` 可同时索引答案。检索端使用 `WithKnowStore` 和 `WithSearchScope`，按需配置 `AnswerStrategy` 为 `all`（默认）、`first` 或 `random`，`Reject` 可补充反例判断。仅限定范围的检索会复查来源。
- 维护会扫描该库有效分块，仅重写发生变化或需要修复的结果。旧资料需先设为 `pending` 并投递 `ItemIngest` 来补提取。

**批量导入**

能合并提交时，优先用一次 `Add` 交付多份资料。默认在来源任务成功结束后统一维护一次。比如按[来源配置](source.md)注册 `auto` 后，可以一次提交多段文本。

```go
_, err := kb.Add(ctx, scope, "auto", auto.Input{Values: []string{"周一营业", "周二营业"}})
if err != nil { return err }
```

需要多次独立调用 `Add` 时，在库配置中设置 `Processing["batch"] = true` 并提供 `WithMaintenanceLock`。宿主等同一库中本批入库任务全部处理完成后，再投递一次下方的 `Maintain`。仅收到 `Add` 返回的任务 ID 表示已入队。批量模式会推迟生成结果的更新，单件删除的 `Cleanup` 仍会触发维护。

```go
_, err := kb.Worker().Enqueue(ctx, worker.Task{Type: worker.Maintain, Scope: scope})
if err != nil { return err }
```

批量模式和多实例部署使用 `WithMaintenanceLock`，宿主对同一租户和库加共享排他锁，在锁内调用传入函数一次并返回其错误。默认仅在单实例内串行。

直接启停或修改资料后投递 `Maintain`。全部来源失效时自动停用生成条目，人工页面和锁定内容保留。设置 `generation_locked=true` 可保护编辑结果。来源输入不得设置 `generation_*`、`faq_generated` 或 `wiki_generated`。管理端应限制对原始分块、历史记录及内部字段的访问。

`worker.Audit` 只读巡检，配置 `WithAuditReporter` 接收冲突、断链、孤页、失效来源等问题。开启 `audit` 后维护结束也会巡检。`history` 仅保留自动生成内容的历史，恢复使用 `worker.Task{Type: worker.Restore, Scope: scope, ItemID: id, Input: key}`，其中 `key` 是该条目 `Artifacts` 中的 `history:` 键。来源仍有效才能恢复，恢复成功后锁定，清除锁定字段即可恢复自动更新。宿主负责历史原件的保留和清理。

Asynq 将 `MaintainTaskName`、`AuditTaskName`、`RestoreTaskName` 注册到同一个处理函数。Hatchet 使用 `NewMaintainTask`、`NewAuditTask`、`NewRestoreTask`。只注册需要消费的任务。
