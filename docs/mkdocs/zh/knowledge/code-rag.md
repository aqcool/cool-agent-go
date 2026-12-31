# 代码知识库与检索（Code RAG, Beta）

> **Beta 阶段**：Code RAG（仓库源 + AST 解析 + `code_search` / `code_graph_*` 检索工具）目前处于 Beta，API 与行为可能调整。

> **示例代码**: [code_context_engine](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/code_context_engine) · [graphrag](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/graphrag) · [ast](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/ast)

cool-agent-go 提供了一部分**代码知识库（Code RAG）**能力：把代码仓库解析成带结构的语义单元，存进向量库（可选图库），让 Agent 像查文档一样检索代码，而不是在原始文本里 grep。

## 能力概览

1. **AST 语义解析**：按 AST 把代码切成完整的语义实体（函数 / 方法 / 结构体 / 类 / 接口 / service / rpc 等），每个实体带结构化 metadata（签名、注释、包路径、文件位置），而不是按字符长度硬切。目前已开源 Go / Python / Proto，C++ / JavaScript 等正在逐步开放。
2. **仓库加载**：直接 ingest 远程 Git 仓库或本地目录，按文件类型分发到对应 reader，对单个仓库统一处理多语言代码 + Markdown。
3. **`code_search` 向量检索**：AST 感知的混合检索——语义 query + `trpc_ast_*` 元数据过滤 + `content` 字面匹配，并自带同轮去重与多角度查询引导。
4. **`code_graph_*` 图检索（GraphRAG）**：基于 AST 提取的调用 / 依赖等边关系，结合图数据库（Apache AGE）做调用链、依赖路径等结构化导航。
5. **MCP 复用**：`code_search` 可直接包成 MCP server，供 Cursor、其他 runner 等外部 MCP 客户端共用同一套代码检索能力。

这些能力串成一条链路：

```text
仓库源（拉取 + 遍历文件）
  → AST Reader（按语义实体解析：函数 / 方法 / 结构体 / 类 / service …）
  → 向量库（+ 可选图库）存储
  → code_search / code_graph_*（Agent 检索工具）
```

下面进入用法：「仓库源」讲摄取侧（怎么配仓库、控制扫描、产出哪些 metadata），「代码检索」讲检索侧（Agent 怎么用 `code_search` / `code_graph_*` 查代码）。

## 仓库源 (Repo Source)

跨文件分析需要 `Snapshot: true`。宿主授权每次检出，设置稳定且唯一的 `RepoName`，只允许可信仓库。处理器将选定文件保存为一份 tar 原件。消费端导入 Go 或 Python Reader，注册 `knowledge/extractor/code` 的 `code.Parser`，并运行 [HandleTask](index.md)。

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

`Dir` 和 `URL` 二选一。远端检出优先级为 `Commit`、`Tag`、`Branch`。关闭 `Snapshot` 时按文件逐份交付。

### 解析效果示例

仓库源对 AST 感知文件（`.go` / `.py` / `.proto`）会按语义实体切块，每个切块包含三层信息：

- **content**：语义完整的代码片段（如一个完整的结构体/类/函数定义），非随机字符截断
- **embedding text**：结构化摘要（name / signature / comment 等），用于向量化检索
- **metadata**：`trpc_ast_*` 系列字段（type / full_name / language / file_path 等），用于精确过滤和定位

下面是对一个 Go 结构体的切块示意：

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
cool_agent_go_source: repo
cool_agent_go_file_path: server/server.go
trpc_ast_repo_name: trpc-go
trpc_ast_repo_url: https://github.com/trpc-group/trpc-go
trpc_ast_file_path: server/server.go
trpc_ast_full_name: trpc.group/trpc-go/trpc-go/server.Server
trpc_ast_type: Struct
trpc_ast_signature: type Server struct
trpc_ast_language: go
```

对于 Python 文件，同样按 Class / Function / Method 粒度切块；对于 `.proto` 文件，则按 service / rpc / message / enum 粒度切块。

## 代码检索

> **示例代码**: [examples/knowledge/features/code_context_engine](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/code_context_engine)

仓库源把代码 ingest 成 AST 语义实体后，Agent 通过 knowledge tool 来检索这些实体。框架提供两类代码检索工具：

| 工具 | 检索方式 | 定位 |
|------|---------|------|
| `code_search` | 向量语义检索 + 元数据/字面过滤（混合检索） | **主力工具**：按功能 / 名字 / 字面代码找实体 |
| `code_graph_search` / `code_graph_traverse` / `code_graph_find_paths` | 向量定位 + 图遍历 | **进阶**：需要顺着调用 / 依赖关系做结构化导航时 |

大多数「这段代码在哪 / 谁实现了 X / 某个报错出自哪」的问题，用 `code_search` 就够了；只有当你需要「谁调用了它、调用链怎么走、两个符号怎么连起来」这类关系型导航时，才需要 GraphRAG 图工具。

### code_search：AST 语义代码检索

[`NewCodeSearchTool`](https://github.com/aqcool/cool-agent-go/blob/main/knowledge/tool/codesearchtool.go) 基于普通向量库（无需图数据库）创建一个面向代码的检索工具，默认工具名 `code_search`。它在通用搜索之上做了三件代码专用的事：

- **暴露 AST 元数据维度**：Agent 可按 `trpc_ast_repo_name` / `trpc_ast_scope` / `trpc_ast_type` / `trpc_ast_full_name` / `trpc_ast_package` / `trpc_ast_file_path` 等字段精确过滤。
- **支持字面检索**：embedding 文本只来自结构化语义字段（name / signature / comment 等），不含具体代码逻辑；查精确报错串、SQL、HTTP 路径、具体 API 调用时，用 `content` + `like` 在原文里匹配，而不是只靠语义 query。
- **同轮去重 + 多角度查询**：工具会记住本轮已返回的 AST chunk 并不再重复返回，引导 Agent 换角度（定义 → 调用者 → 接口实现 → 相邻包）而不是反复换同义词。

#### 基本用法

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

#### 常用配置项

| 选项 | 说明 |
|------|------|
| `WithCodeSearchToolName(name)` | 自定义工具名（默认 `code_search`） |
| `WithCodeSearchToolDescription(desc)` | 覆盖默认工具说明 |
| `WithCodeSearchMaxResults(n)` | 单次返回结果数上限（默认 `10`） |
| `WithCodeSearchMinScore(score)` | 相似度下限（默认 `0.1`） |
| `WithCodeSearchFilter(map)` / `WithCodeSearchConditionedFilter(cond)` | 始终叠加的静态过滤（如锁定某个 repo） |
| `WithCodeSearchRepoInfos([]CodeRepoInfo)` | 显式提供仓库名和说明 |
| `WithCodeSearchDedup(enabled)` | 开关同轮去重（默认开启） |


#### 通过 MCP 复用

`code_search` 是标准 `CallableTool`，可以直接包成一个 MCP server，让 Cursor、Augment 或另一个 cool-agent-go runner 共用同一套 AST 代码检索能力。完整示例（本地 Agent 直连 + MCP server + 与 Augment 对比）见 [examples/knowledge/features/code_context_engine](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/code_context_engine)。

### code_graph_*：代码图谱检索（GraphRAG，进阶）

> **示例代码**: [examples/knowledge/features/graphrag](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/graphrag)

除了向量化检索（embedding + vector store），仓库源还支持以图谱的方式存储代码结构关系。AST reader 在解析时会提取实体之间的边关系，结合图数据库（Apache AGE）实现结构化的代码导航。

![AGE Graph Viewer - 代码图谱可视化](../../assets/img/knowledge/viewer.jpg)

#### 边类型

| 边类型 | 含义 | 示例 |
|--------|------|------|
| `CALLS` | 函数/方法调用 | `main` → `server.Start` |
| `METHOD` | 类/结构体的方法 | `Server` → `Server.Start` |
| `FIELD` | 结构体字段 | `Server` → `services` |
| `PARAM` | 函数参数 | `NewServer` → `opts` |
| `RETURNS` | 函数返回类型 | `NewServer` → `Server` |
| `IMPLEMENTS` | 类型实现接口 | `MyService` → `Handler` |
| `ALIAS_OF` | 类型别名指向目标类型 | `MyAlias` → `TargetType` |
| `CONTAINS` | 包含关系 | `package server` → `Server` |

#### 用法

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

宿主按访问范围隔离图和种子向量存储。写图在提交分块之前完成，SQL 事务无法回滚外部图写入。

#### Agent 可用的图工具

| 工具 | 功能 |
|------|------|
| `code_graph_search` | 向量检索 AST 节点，返回匹配的代码实体 |
| `code_graph_traverse` | 从指定节点出发，沿边遍历关联节点（如查找某函数的所有调用者） |
| `code_graph_find_paths` | 查找两个代码实体之间的路径（如追踪调用链） |

通过向量检索定位入口节点，再结合图遍历探索结构关系，Agent 可以在无需阅读大量源码的情况下理解代码架构。
