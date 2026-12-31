# Code RAG (Beta)

> **Beta**: Code RAG (repo source + AST parsing + the `code_search` / `code_graph_*` retrieval tools) is currently in Beta; its API and behavior may change.

> **Example Code**: [code_context_engine](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/code_context_engine) · [graphrag](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/graphrag) · [ast](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/ast)

cool-agent-go provides a set of **code knowledge base (Code RAG)** capabilities: it parses a code repository into structured semantic units, stores them in a vector store (optionally a graph store), and lets an agent query code the way it queries docs — instead of grepping raw text.

## Capabilities

1. **AST semantic parsing**: parse code into complete semantic entities (function / method / struct / class / interface / service / rpc, etc.), each carrying structured metadata (signature, comment, package path, file location) rather than fixed-length character slices. Currently open-sourced for Go / Python / Proto; C++ / JavaScript and others are being progressively opened.
2. **Repo-source ingestion**: ingest a remote Git repository or local directory directly, dispatch files to the matching reader by type, and process multi-language code + Markdown uniformly for a single repo.
3. **`code_search` vector retrieval**: AST-aware hybrid search — semantic query + `trpc_ast_*` metadata filters + `content` literal matching, with built-in per-turn dedup and multi-angle query guidance.
4. **`code_graph_*` graph retrieval (GraphRAG)**: use call / dependency edges extracted from the AST together with a graph database (Apache AGE) for structural navigation such as call chains and dependency paths.
5. **MCP reuse**: `code_search` can be wrapped into an MCP server so Cursor, another runner, or any external MCP client shares the same code search pipeline.

These capabilities form one pipeline:

```text
Repo source (clone + walk files)
  → AST reader (parse into semantic entities: function / method / struct / class / service …)
  → Vector store (+ optional graph store)
  → code_search / code_graph_* (agent retrieval tools)
```

The sections below cover usage: "Repo Source" is the ingest side (how to configure the repo, control scanning, and what metadata is produced); "Code Retrieval" is the retrieval side (how an agent queries code with `code_search` / `code_graph_*`).

## Repo Source

Set `Snapshot: true` for cross-file analysis. Authorize each checkout and set a unique, stable `RepoName`. Only use trusted repositories. The handler saves a single tar original. The consumer imports the Go or Python reader, registers `code.Parser` from `knowledge/extractor/code` and runs [HandleTask](index.md).

```go
sources := knowledge.WithSourceHandlers([]knowledge.SourceBinding{
    knowledge.BindSource("repo", repo.Handler{
        Snapshot: true, Authorize: authorizeRepo, Save: originals.Save,
        Select: func(context.Context, store.Scope, source.FileInfo) (string, error) {
            return "code", nil
        },
    }),
})
parsers := knowledge.WithParsers([]knowledge.ParserBinding{{Key: "code", Parser: code.Parser{}}})
kb := knowledge.New(knowledge.WithKnowStore(db), sources, knowledge.WithWorker(submitter))
id, err := kb.Add(ctx, scope, "repo", repo.Input{
    Repository: repo.Repository{Dir: checkoutDir, RepoName: "demo"},
    FileExtensions: []string{".go", ".mod", ".md"},
    SkipDirs: []string{"vendor"}, SkipSuffixes: []string{"_test.go"},
})
```

Use exactly one of `Dir` or `URL`. Remote revision priority is `Commit`, `Tag`, then `Branch`. With `Snapshot` disabled the handler delivers files individually.

### Parsed Output Example

For AST-aware files (`.go` / `.py` / `.proto`), the repo source chunks code by semantic entity. Each chunk contains three layers:

- **content**: A semantically complete code fragment (e.g., a full struct/class/function definition), not character-truncated text
- **embedding text**: A structured summary (name / signature / comment, etc.) optimized for vector retrieval
- **metadata**: `trpc_ast_*` fields (type / full_name / language / file_path, etc.) for precise filtering and locating

Below is an example chunk for a Go struct:

```text
content:
// Server is a tRPC server.
// One process, one server. A server may offer one or more services.
type Server struct {
    MaxCloseWaitTime time.Duration
    services         map[string]Service
    ...
}

embedding text:
{"name": "Server", "signature": "type Server struct", "type": "Struct",
 "full_name": "trpc.group/trpc-go/trpc-go/server.Server",
 "comment": "Server is a tRPC server. ..."}

metadata:
trpc_ast_type: Struct
trpc_ast_full_name: trpc.group/trpc-go/trpc-go/server.Server
trpc_ast_signature: type Server struct
trpc_ast_language: go
trpc_ast_file_path: server/server.go
trpc_ast_repo_name: trpc-go
```

For Python files, chunking follows the same approach at Class / Function / Method granularity; for `.proto` files, it chunks by service / rpc / message / enum.

## Code Retrieval

> **Example Code**: [examples/knowledge/features/code_context_engine](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/code_context_engine)

Once the repo source has ingested code into AST semantic entities, an agent retrieves those entities through knowledge tools. The framework ships two kinds of code retrieval tools:

| Tool | Retrieval mode | Role |
|------|----------------|------|
| `code_search` | Semantic vector search + metadata/literal filtering (hybrid) | **Primary tool**: find entities by functionality / name / literal code |
| `code_graph_search` / `code_graph_traverse` / `code_graph_find_paths` | Vector seeding + graph traversal | **Advanced**: when you need structural navigation along call / dependency edges |

For most "where is this code / who implements X / where does this error come from" questions, `code_search` is enough. Reach for the GraphRAG graph tools only when you need relationship navigation such as "who calls it, how the call chain flows, how two symbols connect".

### code_search: AST-aware Semantic Code Search

[`NewCodeSearchTool`](https://github.com/aqcool/cool-agent-go/blob/main/knowledge/tool/codesearchtool.go) builds a code-oriented search tool on top of a plain vector store (no graph database required), with the default tool name `code_search`. On top of generic search it adds three code-specific behaviors:

- **Exposes AST metadata dimensions**: the agent can filter precisely on fields such as `trpc_ast_repo_name` / `trpc_ast_scope` / `trpc_ast_type` / `trpc_ast_full_name` / `trpc_ast_package` / `trpc_ast_file_path`.
- **Supports literal search**: embedding text is built only from structured semantic fields (name / signature / comment, etc.) and does NOT contain the concrete code body. For exact error strings, SQL, HTTP paths, or specific API calls, match against `content` with `like` instead of relying on the semantic query alone.
- **Per-turn dedup + multi-angle queries**: the tool remembers the AST chunks already returned within the current turn and will not return them again, nudging the agent to change angle (definition → callers → interface implementation → adjacent package) rather than rephrasing the same query.

#### Basic Usage

```go
processor := knowledge.New(knowledge.WithKnowStore(db), sources, parsers,
    knowledge.WithOriginalOpener(openOriginal),
    knowledge.WithVectorStore(vectorStore), knowledge.WithEmbedder(embedder),
)
searchTool := knowledgetool.NewCodeSearchTool(processor,
    knowledgetool.WithCodeSearchRepoInfos([]knowledgetool.CodeRepoInfo{
        {Name: "demo", Description: "Go example"},
    }),
    knowledgetool.WithCodeSearchMaxResults(5),
)
ag := llmagent.New(
    "code-assistant",
    llmagent.WithModel(modelInstance),
    llmagent.WithTools([]tool.Tool{searchTool}),
)
```

#### Common Options

| Option | Description |
|--------|-------------|
| `WithCodeSearchToolName(name)` | Custom tool name (default `code_search`) |
| `WithCodeSearchToolDescription(desc)` | Override the default tool description |
| `WithCodeSearchMaxResults(n)` | Max number of results per call (default `10`) |
| `WithCodeSearchMinScore(score)` | Similarity floor (default `0.1`) |
| `WithCodeSearchFilter(map)` / `WithCodeSearchConditionedFilter(cond)` | Static filter always applied (e.g. pin to one repo) |
| `WithCodeSearchRepoInfos([]CodeRepoInfo)` | Supply repository descriptions explicitly |
| `WithCodeSearchDedup(enabled)` | Toggle per-turn dedup (on by default) |


#### Reuse via MCP

`code_search` is a standard `CallableTool`, so it can be wrapped into an MCP server to let Cursor, Augment, or another cool-agent-go runner share the exact same AST code search pipeline. See the full example (local agent direct call + MCP server + Augment comparison) at [examples/knowledge/features/code_context_engine](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/code_context_engine).

### code_graph_*: Code Graph Retrieval (GraphRAG, Advanced)

> **Example Code**: [examples/knowledge/features/graphrag](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/graphrag)

Beyond vector retrieval (embedding + vector store), the repo source also supports storing structural code relationships as a graph. AST readers extract edges between entities during parsing. Combined with a graph database (Apache AGE), this enables structural code navigation.

![AGE Graph Viewer - Code Graph Visualization](../../assets/img/knowledge/viewer.jpg)

#### Edge Types

| Edge Type | Meaning | Example |
|-----------|---------|---------|
| `CALLS` | Function/method call | `main` → `server.Start` |
| `METHOD` | Method of a class/struct | `Server` → `Server.Start` |
| `FIELD` | Struct field | `Server` → `services` |
| `PARAM` | Function parameter | `NewServer` → `opts` |
| `RETURNS` | Function return type | `NewServer` → `Server` |
| `IMPLEMENTS` | A type implements an interface | `MyService` → `Handler` |
| `ALIAS_OF` | A type alias points to its target type | `MyAlias` → `TargetType` |
| `CONTAINS` | Containment | `package server` → `Server` |

#### Usage

```go
ageStore, err := agegraphstore.New(
    agegraphstore.WithClientDSN(ageDSN),
    agegraphstore.WithGraphName("my_graph"),
)
if err != nil {
    return err
}
vectorStore, err := pgvector.New(
    pgvector.WithPGVectorClientDSN(pgvectorDSN),
    pgvector.WithTable("graph_vectors"),
    pgvector.WithIndexDimension(1536),
)
if err != nil {
    return err
}
gk := knowledge.NewGraphKnowledge(
    knowledge.WithGraphStore(ageStore),
    knowledge.WithGraphVectorStore(vectorStore),
    knowledge.WithGraphEmbedder(embedder),
)

processor := knowledge.New(knowledge.WithKnowStore(db), sources, parsers,
    knowledge.WithOriginalOpener(openOriginal), knowledge.WithGraphIndex(gk),
)
toolSet := knowledgetool.NewCodeGraphSearchTool(gk)
```

Isolate the graph and seed vector stores by scope. Graph writes precede the chunk commit and cannot be rolled back by the SQL transaction.

#### Agent Graph Tools

| Tool | Function |
|------|----------|
| `code_graph_search` | Vector search for AST nodes, returns matching code entities |
| `code_graph_traverse` | Traverse related nodes from a given start node along edges (e.g., find all callers of a function) |
| `code_graph_find_paths` | Find paths between two code entities (e.g., trace a call chain) |

By locating entry nodes through vector search and then exploring structural relationships via graph traversal, the Agent can understand code architecture without reading large amounts of source code.
