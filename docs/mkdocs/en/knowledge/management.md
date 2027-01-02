# Knowledge Base Management

The host authorizes a `store.Scope` and injects the database with `knowledge.WithKnowStore(db)`. Source handlers are instance configuration. Each [Add](index.md) submits one task. A directory or repository can yield many items. Submitting it again appends items and can create duplicates.

## Inspect items and edit metadata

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

Declare metadata fields in the knowledge schema first. Use `NextCursor` for further pages. Patching metadata leaves stored chunks intact. Refresh the external index separately.

The built-in SQL stores implement `store.ChunkReader`. Use it for direct previews without scanning every item:

```go
reader, ok := db.(store.ChunkReader)
if ok {
    chunk, err := reader.GetChunk(ctx, scope, chunkID)
    children, err := reader.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: itemID, ParentID: chunkID})
    roots, err := reader.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: itemID, RootOnly: true})
}
```

Unlike `GetChunks`, these methods return stored chunks regardless of item readiness or chunk status. `QueryChunks` returns direct children for a positive `ParentID`, or chunks without a parent with `RootOnly`; combining both returns `store.ErrInvalid`. Deleted items or knowledge bases and foreign scopes return `store.ErrNotFound`.

## Recovery

Queue completion and item status are distinct. `ready` means the database committed the chunks. If vector indexing fails, use `kb.ReindexItem` (or enqueue `worker.ItemIngest`) to index the same chunks again. For an item that failed during parsing, the same task reopens its original and uses its saved parser key. Use `kb.ReprocessItem` to mark an item `pending` and parse its original again. Earlier items remain committed. The host controls retention of originals and external indexes.

## FAQ and Wiki

Both types use the existing tables. Choose `store.KnowledgeTypeFAQ` or `store.KnowledgeTypeWiki` when creating the base. The type alone neither registers handlers nor rewrites existing chunks.

Extend the [source setup](source.md) with `knowledge/extractor/faq` and `knowledge/wiki`. Have `selectFAQ` return `"faq"` only for authorized FAQ originals and `selectMarkdown` return `"md"` for Markdown. Keep your original storage, worker and indexing options.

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

Save a UTF-8 JSON object or array of up to 32 MiB and call `kb.Add(ctx, scope, "faq-file", file.Input{URI: uri})`. Use one original per entry for independent updates.

```json
{
  "standard_question": "如何退款？",
  "similar_questions": ["怎么退费？"],
  "negative_questions": ["如何取消退款？"],
  "answers": ["打开订单，选择申请退款。"]
}
```

Configure the search instance with `WithKnowStore(db)` and `WithSearchScope(scope)`. Standard and similar questions are indexed individually. Each entry returns once, with answers joined in order by blank lines. Results include `standard_question` and `matched_question` metadata. An exact negative match on the original query after trimming and ignoring case excludes only that entry. Unscoped retrieval returns indexed questions directly.

UTF-8 CSV is supported. For CSV and XLSX, `Parse` ignores unrelated columns and `ParseStrict` rejects them. For XLSX, use `faq.Parser{Spreadsheet: cooldoc.New()}` from the separate CoolDoc adapter module. Include `standard_question` and `answers` headers, optionally `similar_questions` and `negative_questions`. The corresponding Chinese headers are `标准问`, `答案`, `相似问` and `反例`. Put multiple values on separate lines in a cell. Preserve the extension or MIME type when opening the original.

Use each FAQ field only once. For example, including both `answers` and its Chinese alias `答案` rejects the entire import. The parser ignores extra columns and blank rows and keeps repeated questions. Each independent XLSX table needs its own header. If CoolDoc splits a sheet at blank rows, repeat the header in each table. A continuation inherits columns only when the spreadsheet parser sets `ContinuedFrom` to an earlier table ID and `HeaderRows` to zero.

### Wiki

Set `Type: store.KnowledgeTypeWiki` and `MetadataSchema: wiki.Schema()` on a new base. For an existing base, check conflicting keys and merge missing fields with `UpdateKnowledge`. Wiki bases without the `wiki_slug` field retain ordinary ingestion.

Text, files and Feishu documents keep their usual sources and parsers. Each material becomes one page. Slugs are case-sensitive and default to the item ID. The host must keep custom paths unique within the base, including across items in a batch.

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

After ingestion, list pages linking to `help/refund` in the authorized scope.

```go
refs, err := db.ListItems(ctx, scope, store.ItemQuery{
    Status: store.StatusEnabled, ProcessStatus: store.ProcessStatusReady,
    Filter: searchfilter.In("metadata.wiki_links", "help/refund"),
    SortBy: "metadata.wiki_slug",
})
```

Other filters include `wiki_slug` (page), `wiki_parent` (direct directory, root `/`), `wiki_ancestors` (subtree), `wiki_type`, `wiki_aliases` and `wiki_sources`. Directories need no page records. Use the same condition in `SearchFilter.FilterCondition` for body search. Inline code and code blocks do not produce links.

Knowledge derives paths and links from the full parsed layout during ingestion and saves them before committing chunks. Use the existing `Hooks.AfterParse` callback for optional model-based editing. The host supplies credential-free, durable source references.

To edit or backfill a page, keep its ID. Use `UpdateItem` if the original changes and `PatchMetadata` for a new `wiki_slug`. Set processing status to `pending` and enqueue `worker.ItemIngest`. Reprocessing refreshes the directory and removes obsolete outgoing links. Update links to renamed pages in their referring originals separately. Serialize writes per item and enable `WithReplacementCleanup()` as needed. Index retries on ready items reuse existing metadata. Repeating `Add` appends items.

### Automatic generation and maintenance

General, FAQ and Wiki bases can enable either or both features. This example configures a new base. For existing bases, merge missing fields from `GenerationSchema()` (includes `wiki.Schema()`) and the processing flags with `UpdateKnowledge`. Import `knowledge/faq` as `faqgen`. Append these options to the earlier source, parser, storage and worker options before calling `knowledge.New(opts...)`.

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

- The host owns model calls and credentials. Both extraction hooks accept a context, scope and passage. `Generate` returns `([]extractor.FAQ, error)` and `Extract` returns `(wiki.Extraction, error)`. Each entity or concept needs a title and facts. Save distinct originals under distinct immutable URIs even when filenames match.
- Titles, standard questions and aliases group contributions. Optional `Resolve` hooks return a candidate name or an empty string to create a group. Without `Merge`, the library keeps distinct answers and flags conflicts across entries, and lists Wiki facts as bullets. `BuildIndex` can introduce the generated directory.
- Enable `summary` with `WithSummary` or use the Wiki extraction summary. Enable `questions` with `WithQuestions` to enrich embeddings while returning the original passage. `IndexAnswers` includes answers in the question index. On the search instance, configure `WithKnowStore` and `WithSearchScope` to recheck evidence. Select `AnswerStrategy` from `all` (default), `first` or `random`. Optional `Reject` extends negative matching.
- Maintenance scans live chunks in the base and rewrites only changed or damaged results. Backfill older documents by setting them to `pending` and submitting `ItemIngest` first.

**Batch imports**

When possible, submit multiple materials in one `Add` call. By default, maintenance runs once after the source task succeeds. For example, after [registering the auto source](source.md), submit several texts together.

```go
_, err := kb.Add(ctx, scope, "auto", auto.Input{Values: []string{"Open Monday", "Open Tuesday"}})
if err != nil { return err }
```

For separate `Add` calls, set `Processing["batch"] = true` on the base and supply `WithMaintenanceLock`. A task ID from `Add` confirms queue submission only. Wait for all ingestion tasks in the batch to finish, then submit one `Maintain` task per scope as shown below. Generated results update at maintenance time. Single-item deletion still triggers maintenance through `Cleanup`.

```go
_, err := kb.Worker().Enqueue(ctx, worker.Task{Type: worker.Maintain, Scope: scope})
if err != nil { return err }
```

For batch mode or multiple instances, use `WithMaintenanceLock` to execute the function once under an exclusive tenant and base lock and propagate its error. The default serializes only within one instance.

Submit `Maintain` after direct status or content changes. Generated entries without live sources are disabled. Manual pages and results protected by `generation_locked=true` remain intact. Reserve `generation_*`, `faq_generated` and `wiki_generated` for internal use. Restrict administrative access to raw chunks, history and internal fields.

Submit `worker.Audit` for a read-only check. `WithAuditReporter` receives conflicts, broken links, orphan pages and stale sources. Enable `audit` to run it after maintenance. With `history`, restore a generated entry via `worker.Task{Type: worker.Restore, Scope: scope, ItemID: id, Input: key}`, using a retained `history:` key from its `Artifacts`. Restore requires live evidence and locks the result. Clear the lock to resume automatic updates. The host manages retention of immutable originals.

Bind Asynq's `MaintainTaskName`, `AuditTaskName` and `RestoreTaskName` to the same handler, or use Hatchet's `NewMaintainTask`, `NewAuditTask` and `NewRestoreTask` for the operations you consume.
