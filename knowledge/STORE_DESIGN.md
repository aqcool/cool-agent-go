# 第一阶段 · Knowledge Store 设计

**第一阶段已实现** · [总设计](DESIGN.md#31-第一阶段定义存储契约) · [结构体](#2-领域结构体) · [接口](#3-读写接口) · [全量替换](#4-一次写入如何生效) · [表与索引](#5-postgresql-表与索引) · [验收](#6-评审和验收)

第一阶段要让一个空库完成以下操作。定义字段，保存一件资料，按多个条件查回，修改元数据，整体替换分块并按 ID 查回。只部署 PostgreSQL 就能验证这条路径。原件由业务端管理。

核心设计如下。

1. **三张核心表。** 知识库表（`knowledge`）定义规则，知识表（`knowledge_item`）保存原始资源地址和元数据，分块表（`knowledge_chunk`）保存检索内容。向量、图谱、外部搜索索引由对应适配器管理，按需部署。
2. **各知识库独立定义动态字段，字段值只在知识表中保存一份。** 不为行业加固定列，也不把一件资料的全部字段复制到每个分块。
3. **按条替换。** 一次传入一条知识的全部分块和产物地址，事务内删除旧分块、插入新分块并更新知识。只改过滤字段时复用现有分块。

[读写接口](store/store.go)集中在一个文件中。数据结构按[知识库](store/knowledge.go)、[知识](store/knowledge_item.go)、[分块](store/knowledge_chunk.go)和[元数据](store/metadata.go)分开定义。

[PostgreSQL](store/postgres/)、[ParadeDB](store/paradedb/) 和 [MySQL](store/mysql/) 共用 [GORM 模型](store/model/) 和[读写实现](store/internal/gormstore/)。下面省略了部分 JSON 标签。外部检索和任务调度属于后续阶段。

### 接入与验证

三个适配器均接收宿主的 `*gorm.DB`，支持 `WithIDGenerator`。在空数据库上按下表执行迁移。已有库只执行尚未应用的脚本。

| 适配器 | 迁移顺序 | 连接 |
|---|---|---|
| `postgres.New` | [001_store.sql](store/postgres/migrations/001_store.sql)，全文检索追加 [003_fulltext.sql](store/postgres/migrations/003_fulltext.sql) | PostgreSQL 17，UTF-8，无需扩展 |
| `paradedb.New` | PostgreSQL 的 001，再执行 [002_bm25.sql](store/paradedb/migrations/002_bm25.sql)，可选 [003_join_scan.sql](store/paradedb/migrations/003_join_scan.sql) | PostgreSQL 驱动，实测 `pg_search 0.28.4` |
| `mysql.New` | [001_store.sql](store/mysql/migrations/001_store.sql)，再执行 [002_ngram.sql](store/mysql/migrations/002_ngram.sql) | MySQL 8.4，DSN 开启 `parseTime=true`，各写入端统一使用 UTC |

上表基础迁移后，部署新版 Store 前还需执行 [PostgreSQL / ParadeDB 004](store/postgres/migrations/004_parser_key.sql) 或 [MySQL 004](store/mysql/migrations/004_parser_key.sql)，为已有知识补上默认为空的 `parser_key` 列。同一数据库只执行一次。构造函数不自动执行 DDL。

```go
// db 是宿主提供的 PostgreSQL 连接。
pg, err := postgres.New(db, postgres.WithIDGenerator(idGenerator))
if err != nil {
    return err
}
kb := knowledge.New(knowledge.WithKnowStore(pg))
knowStore := kb.KnowStore()
```

`kb.KnowStore()` 返回当前实例使用的 Store。未注入 Store 时返回 nil。调用方负责连接生命周期。当前知识和分块操作使用该接口，`kb.Search` 仍由独立的 Retriever 执行。仅配置 `WithKnowStore` 时，`kb.Search` 会返回缺少向量存储的错误。要使用默认检索器，请同时配置 `WithVectorStore`，也可以通过 `WithRetriever` 指定自定义检索器。

三个适配器都实现 `store.ChunkSearcher`，保留各自的 `Hit` 别名。已有的 `store.Store` 读写接口保持不变。检索范围与 `GetChunks` 一致，只返回当前租户和知识库内已启用、已就绪的知识中的可见分块。结果按相关性降序、分块 ID 升序排列，返回分块和后端原始分数。

- 原生 PostgreSQL 使用相邻双字切分连续汉字，如“档案管理”切成“档案”“案管”“管理”。单个汉字不单独建索引，连续英文字母和数字保留为一个词。文档与查询使用相同规则，任一词匹配即可命中。使用 `ts_rank` 评分。
- MySQL 在分块正文上建立 `FULLTEXT` 索引，使用 [ngram 分词器](https://dev.mysql.com/doc/refman/8.4/en/fulltext-search-ngram.html) 和自然语言模式。默认 `ngram_token_size=2`，可用“档案”检索“档案管理”，单字无法命中。
- ParadeDB 使用 Jieba 分词，按 BM25 评分。

```go
func search(ctx context.Context, s store.ChunkSearcher, scope store.Scope) ([]store.ChunkHit, error) {
    return s.SearchChunks(ctx, scope, "档案管理", 10)
}
```

空白查询或非正数上限返回 `store.ErrInvalid`。不同后端的分词和评分算法不同，分数只在同一次查询内比较。

原生 PostgreSQL 的 003 脚本增加 [`tsvector` 生成列和 GIN 索引](https://www.postgresql.org/docs/17/textsearch-tables.html)。已有分块自动生成索引内容，无需重新解析资料。大表执行时会重写表并持锁，建议安排维护窗口，按事务执行 `psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -1 -f knowledge/store/postgres/migrations/003_fulltext.sql`。ParadeDB 继续使用自己的 002、003 脚本，无需安装原生全文索引。

### ParadeDB 检索加速（可选）

当大量分块命中、只取少量结果时，可追加 [003_join_scan.sql](store/paradedb/migrations/003_join_scan.sql)。脚本为三张表补齐关联和过滤列，使 ParadeDB 能在索引内[关联并取前 N 条](https://www.paradedb.com/docs/reference/joins/overview)。正文沿用 Jieba 分词，启用 [`pnorms`](https://www.paradedb.com/docs/reference/indexing/field-types/text) 加快 BM25 评分。应用代码和调用方式保持不变。

在维护窗口内执行 `psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -1 -f knowledge/store/paradedb/migrations/003_join_scan.sql`。脚本会重建分块索引，期间可能阻塞读写。新增索引会增加存储和写入开销。用 `EXPLAIN (ANALYZE, BUFFERS)` 检查 `SearchChunks` 查询计划中的 `ParadeDB Join Scan` 和 `TopK`。状态条件进入索引后，原始分数可能变化，如业务设置了分数阈值，需重新核对。

### 知识列表加速（可选）

经常按 `updated_at` 翻页的库可执行 [MySQL 003](store/mysql/migrations/003_item_updated.sql) 或 [PostgreSQL 002](store/postgres/migrations/002_item_updated.sql)。ParadeDB 也使用 PostgreSQL 的脚本，与全文索引独立。索引按租户和知识库限定范围，再按更新时间和 ID 定位下一页。MySQL [拆开时间与 ID 的比较条件](https://dev.mysql.com/doc/refman/8.4/en/row-constructor-optimization.html)，使深分页也能使用索引范围扫描。仅按 ID 翻页可沿用原有索引。`WithTotal` 仍会统计所有匹配项。

MySQL 对同一字段的多个候选值使用一次 [JSON_OVERLAPS](https://dev.mysql.com/doc/refman/8.4/en/json-search-functions.html#function_json-overlaps)。若所有知识库中的 `tags` 均为字符串数组，且每个标签最多 32 个字符，可在核对历史数据后为该字段创建[多值索引](https://dev.mysql.com/doc/refman/8.4/en/create-index.html#create-index-multi-valued)。

```sql
CREATE INDEX knowledge_item_tags ON knowledge_item
    (tenant_id, knowledge_id, (CAST(metadata->'$.tags' AS CHAR(32) ARRAY)));
```

该索引影响整张表。不同库的同名字段类型不统一或长度不受控时，不要直接套用，否则建索引或后续写入可能失败。用 `EXPLAIN ANALYZE` 检查实际命中情况，再权衡额外空间和写入成本。

### 主键生成

知识库、知识和分块使用正数 `int64` 主键。Store 在插入前调用 `store.IDGenerator`。数据库只检查主键唯一性和正值，GORM 模型显式设置 `autoIncrement:false`。租户 ID 由宿主传入，分块序号在每条知识内从 0 开始。

- `postgres.New` 应用完所有选项后确定主键生成器。单进程可直接调用 `postgres.New(db)`，所有使用默认配置的 Store 共用一个 Sonyflake 实例。默认节点号固定为 0，无需私网地址。默认生成器初始化失败时，构造函数直接返回错误，不影响自定义生成器。
- 多进程写同一数据库时，通过 `postgres.WithIDGenerator` 注入宿主统一管理的生成器。其签名为 `func(context.Context) (int64, error)`，需支持并发调用并保证主键唯一。选项按传入顺序生效，跳过 `nil` 选项。`postgres.WithIDGenerator(nil)` 恢复默认生成器。配置只影响本次创建的 Store。
- 生成失败直接返回错误，非正值返回 `store.ErrInvalid`，主键重复返回 `store.ErrConflict`。每次替换都为分块生成新 ID，事务回滚不回收已分配的 ID。

### 测试

在仓库根目录运行 `go test ./knowledge/...`，在 `knowledge/store/model` 下单独运行 `go test ./...`。PG 适配器也是独立 Go 模块，在 `knowledge/store/postgres` 下运行 `KNOWLEDGE_TEST_DSN='host=localhost dbname=knowledge_test user=postgres sslmode=disable' go test -count=1 ./...`。测试使用 PostgreSQL 键值连接串，在测试库中创建独立 schema 并在结束时移除。未设置相应环境变量时跳过数据库测试。

在 `knowledge/store/paradedb` 和 `knowledge/store/mysql` 分别运行 `go test -count=1 ./...`。前者使用 `KNOWLEDGE_PARADEDB_TEST_DSN`（与 PostgreSQL 相同格式），后者使用 `KNOWLEDGE_MYSQL_TEST_DSN`（如 `user:password@tcp(localhost:3306)/`）。MySQL 测试会新建并删除独立测试库，需相应权限。

## 1. Store 放在哪里

```text
knowledge.New(knowledge.WithKnowStore(pg), ...)
  ├─ store.Store                     知识库、知识、元数据、分块读写
  │    └─ store/{postgres,paradedb,mysql}  GORM、参数化 SQL、表定义和索引
  ├─ WithMetadataStore(search)        可选的知识过滤与排序加速
  ├─ WithVectorStore(vectors)         可选的向量写入与召回
  └─ 图谱适配器                        可选的实体、关系与证据
```

```go
// package knowledge
func WithKnowStore(s store.Store) Option

// package postgres
type Option func(*Store)
func WithIDGenerator(generate store.IDGenerator) Option
func New(db *gorm.DB, opts ...Option) (*Store, error)
```

- `knowledge/store` 拥有领域类型和业务读写契约。下文未标包名的声明均在这个包中。`store.Store` 是注入时的组合接口，使用时只依赖需要的方法组。
- `knowledge/store/postgres` 是独立适配模块。宿主可以从 [storage/gorm](../storage/gorm/gorm.go) 取得连接。`postgres.New` 直接使用传入的 `*gorm.DB`，不校验或复制。宿主负责提供有效的 PostgreSQL 连接并管理其生命周期。表定义与版本化 SQL 由该模块维护。
- 一个 Store 可供多个知识库实例共享。每次调用显式传作用域，不在共享对象上切换当前库。`knowledge.Knowledge` 的检索调用不需要暴露数据库类型。
- 不注入外部元数据引擎时，知识列表直接使用 `Store.ListItems`。后续替换元数据或向量引擎，仍由 Store 保存字段定义、值和删除状态。见[多引擎组合](DESIGN.md#7-多引擎组合与切换)。

## 2. 领域结构体

### 2.1 库与作用域

```go
type Scope struct {
    TenantID    int64
    KnowledgeID int64
}

type KnowledgeSpec struct {
    Name           string
    Type           string
    GraphEnabled   bool
    MetadataSchema MetadataSchema
    Processing     map[string]any
    Models         map[string]string
}

type Knowledge struct {
    Scope
    KnowledgeSpec
    Status    string
    CreatedAt time.Time
    UpdatedAt time.Time
}
```

| 字段 | 约定 |
|---|---|
| `TenantID`、`KnowledgeID` | 宿主校验 ID 和访问权限。建库、列库只传租户 ID。Store 按传入的 ID 精确限定读写范围，0 只匹配租户 0 |
| `Name`、`Type` | 名称由业务端校验。类型使用 `store.KnowledgeTypeGeneral`（默认）、`store.KnowledgeTypeFAQ` 或 `store.KnowledgeTypeWiki`。库 ID 是稳定身份，改名不影响引用 |
| `GraphEnabled` | 图谱可叠加在任一种组织方式上。“图谱库”可以是开启图谱的通用库，Wiki 同样可以启用 |
| `MetadataSchema` | 库内所有知识共用的字段定义，默认空数组 |
| `Processing`、`Models` | 前者存 JSON 处理策略，后者按用途存模型引用。只允许配置数据，不写凭据、连接和 Go 对象。具体解析参数由相应模块校验 |
| `Status` | 知识库、知识和分块共用 `store.StatusEnabled`（默认）和 `store.StatusDisabled`。重复设置相同状态时跳过写入 |

`KnowledgeSpec.Type` 决定知识库的组织方式（通用、FAQ、Wiki）。`ItemSpec.ContentType` 记录原始资源的 MIME 类型，`ChunkSpec.Type` 描述分块类型。同一个库可以包含 PDF、图片和 Markdown。解析器、Worker、向量模型均不参与主键。

### 2.2 每库动态字段

用 `store.FieldTypeString`、`store.FieldTypeInteger`、`store.FieldTypeNumber`、`store.FieldTypeBoolean`、`store.FieldTypeDate` 和 `store.FieldTypeDateTime` 指定字段类型。`FieldDefinition.Type` 仍为字符串。

```go
type MetadataSchema []FieldDefinition

type FieldDefinition struct {
    Key        string
    Name       string
    Type       string
    Multiple   bool
    Required   bool
    Filterable bool
    Sortable   bool
    Default    any
}

type Metadata map[string]any

type MetadataPatch struct {
    Set   Metadata
    Unset []string
}
```

| 字段 | 值的约定 |
|---|---|
| `Key`、`Name` | `Key` 在库内唯一，限制为 `[a-z][a-z0-9_]{0,63}`。显示名由业务端决定，可留空。更改显示名无需改写知识 |
| `Type` | `string`、`integer`、`number`、`boolean`、`date`、`datetime`。编号中的前导零有意义时用字符串。动态 JSON 值中的数字读回为 `json.Number`，整数按 int64 校验，数值拒绝非有限值，禁止把整数统一经 float64 中转 |
| `Multiple` | 单一类型的数组，例如 `string + Multiple`。禁止混合类型、嵌套数组和任意 JSON 对象。首版多值字段不参与排序 |
| `Required`、`Default` | 创建时仅为缺失字段填默认值，再检查必填。`nil` 表示无默认值。必填字段拒绝缺失、空字符串、空数组。`false` 和 `0` 都是有效值 |
| `Filterable`、`Sortable` | 显式开启。控制查询权限和支持的操作，不按每个开关自动建物理索引 |
| `Set` | 只按当前定义校验本次提交的值。拒绝未定义的键和 JSON null，不重新应用默认值 |
| `Unset` | 可移除当前可选字段的值，也可清理该条知识中仍保存的已删除字段值。当前必填字段不能删除。键既未定义也未保存在该条知识中时，返回 `ErrInvalid` |

`date` 使用 `YYYY-MM-DD`，`datetime` 输入带时区，入库前规范到 UTC 和固定精度。验证日期是否合法。按库配置解析条件，禁止隐式把字符串 `"001"` 转成数字 1。

**一个示例**　同一个字段结构可供不同库分别定义。下面仅是一份创建请求，字段名不会进入通用表定义。

```go
schema := store.MetadataSchema{
    {Key: "fonds", Name: "全宗号", Type: store.FieldTypeString, Filterable: true},
    {Key: "year", Name: "年度", Type: store.FieldTypeInteger, Required: true, Filterable: true, Sortable: true},
    {Key: "subjects", Name: "主题", Type: store.FieldTypeString, Multiple: true, Filterable: true},
}
values := store.Metadata{
    "fonds": "001", "year": 2024, "subjects": []string{"教育", "建设"},
}
```

**字段定义变更**

`UpdateKnowledge` 只校验新定义。删除字段定义不会批量改写已有知识。详情和列表仍返回原有字段值，业务端决定是否展示。创建知识或更新元数据时不能再写入该字段，也不能用它过滤或排序。重新定义同一个键时，保留的值仍在，调用方负责检查类型兼容性和更新外部索引。

`CreateItem` 按当前定义校验全部元数据并应用默认值。`PatchMetadata` 在事务内锁定知识库和目标知识，只校验 `Set` 和 `Unset` 涉及的字段。未提交的字段原样保留，即使定义已删除或类型已改变。同一键不能同时出现在 `Set` 和 `Unset` 中，任一修改无效时整次操作失败。

例如，移除上例中的 `year` 定义后，修改全宗号仍会保留年度 `2024`。如需清理这条知识的年度值，可调用 `pg.PatchMetadata(ctx, scope, itemID, store.MetadataPatch{Unset: []string{"year"}})`。

### 2.3 知识和对象引用

业务端负责将手写文本和 Markdown 转成文件并上传，再将文件的 `URI` 和 `ContentType` 传给 `CreateItem` 或 `UpdateItem`。原件的清理由业务端负责。

```go
type ItemSpec struct {
    ContentType string
    Title       string
    URI         string
    ContentHash string
    ParserKey   string
}

type Item struct {
    Scope
    ID int64
    ItemSpec
    Metadata      Metadata
    Artifacts     map[string]string
    Status        string
    ProcessStatus string
    CreatedAt     time.Time
    UpdatedAt     time.Time
}
```

| 字段 | 约定 |
|---|---|
| `ID`、`Title` | 每份资料对应一条知识。标题由业务端校验 |
| `ContentType` | 原始资源的 MIME 类型，例如 `application/pdf`。调用方决定是否必填，处理层决定支持的格式 |
| `URI` | 原始资源地址。调用方决定是否必填，负责地址格式、访问授权和读取 |
| `ParserKey` | 来源选定的解析器标识。创建时允许为空，更新时传空保留已存值 |
| `ContentHash` | 对主输入计算，用于判断内容变化。重复内容允许出现在不同知识中，不做全局唯一约束 |
| `Metadata` | 按该库字段方案校验的完整值。禁止用户字段覆盖归属和状态 |
| `Artifacts` | 键为产物类型，值为产物地址。Store 按原值保存，文件存储层负责校验类型、地址和访问权限 |
| `Status` | 启停状态。默认 `enabled`，停用时为 `disabled` |
| `ProcessStatus` | 默认 `store.ProcessStatusPending`，处理失败为 `store.ProcessStatusFailed`，只有 `ReplaceChunks` 能设置 `store.ProcessStatusReady` |

一份 200 页扫描件对应一条知识。`URI` 指向原始 PDF，`Artifacts` 只保存解析产物地址。下例展示同一份扫描件的三种产物。

```json
{
  "layout": "results/200/layout.json.gz",
  "markdown": "results/200/content.md",
  "thumbnail": "results/200/thumbnail.png"
}
```

命中分块后，通过分块的 `Locations` 直接取得页码、归一化框、单元格范围、时间或字节区间，并按需读取 `Artifacts["layout"]` 获取完整页面和媒体元信息。

### 2.4 分块与定位

```go
type Location struct {
    BlockID   string
    Page      int
    Box       *[4]float32
    Polygon   [][2]float64
    Range     string
    StartMS   *int64
    EndMS     *int64
    StartByte *int64
    EndByte   *int64
}

type ChunkSpec struct {
    Index          int
    ParentIndex    *int
    Type           string
    Content        string
    Locations      []location.Span
    Metadata       Metadata
    Status         string
}

type Chunk struct {
    Scope
    ID       int64
    ItemID   int64
    ChunkSpec
}
```

- `Index` 在同一条知识内从 0 连续编号。`ParentIndex` 填父分块的序号，必须小于当前分块的序号。没有父分块时留空。
- `Type` 描述分块的用途，如正文、父分块、表格或图片区域。分块类型和定位信息由上层校验，Store 按原值保存。`store.ChunkTypeParent`（`parent`）专用于父块上下文。`SearchChunks` 排除该类型，`GetChunks` 仍可按可见性规则回读。
- `Content` 保存分块正文。生成向量时可按需拼接知识标题、章节名和正文，拼接后的文本不写入分块表。
- `Metadata` 保存分块独有的属性，例如章节名或表名。整份资料共用的字段保存在 `Item.Metadata`。
- `Status` 留空时默认为 `enabled`，设为 `disabled` 后仍可预览，但不会出现在检索结果中。其他值返回 `ErrInvalid`。
- `Locations` 使用共享 `location.Span`，可选字段使用 `omitempty`。没有定位信息时保存 `[]`，显式传入的起始偏移 `0` 会保留。
- 解析层按以下约定提供定位信息。每项 `BlockID` 指向布局中的贡献块；`Page` 从 1 开始，`Box` 和 `Polygon` 按页面归一化，`Range` 保存单元格范围，`StartMS/EndMS` 指媒体毫秒，`StartByte/EndByte` 指 UTF-8 原文或当前 Markdown 的字节区间。空间、时间和字节字段可同时存在；时间与字节区间成对出现，左闭右开，指针区分未设置与 0。

## 3. 读写接口

### 3.1 注入和方法分组

```go
type IDGenerator func(context.Context) (int64, error)

type Store interface {
    KnowledgeBases
    Items
    Chunks
}

type KnowledgeBases interface {
    CreateKnowledge(ctx context.Context, tenantID int64, spec KnowledgeSpec) (*Knowledge, error)
    GetKnowledge(ctx context.Context, scope Scope) (*Knowledge, error)
    ListKnowledge(ctx context.Context, tenantID int64, page Page) (Result[Knowledge], error)
    UpdateKnowledge(ctx context.Context, scope Scope, spec KnowledgeSpec) (*Knowledge, error)
    SetKnowledgeStatus(ctx context.Context, scope Scope, status string) (*Knowledge, error)
    DeleteKnowledge(ctx context.Context, scope Scope) error
}
```

`UpdateKnowledge` 完整替换可编辑配置。并发修改同一库时，后提交的配置生效。启停单独使用 `SetKnowledgeStatus`。

### 3.2 知识读写

```go
type NewItem struct {
    ItemSpec
    Metadata Metadata
}

type Items interface {
    CreateItem(ctx context.Context, scope Scope, in NewItem) (*Item, error)
    GetItem(ctx context.Context, scope Scope, id int64) (*Item, error)
    GetItems(ctx context.Context, scope Scope, ids []int64) ([]Item, error)
    ListItems(ctx context.Context, scope Scope, q ItemQuery) (Result[ItemSummary], error)
    UpdateItem(ctx context.Context, scope Scope, id int64, spec ItemSpec) (*Item, error)
    PatchMetadata(ctx context.Context, scope Scope, id int64, patch MetadataPatch) (*Item, error)
    SetItemStatus(ctx context.Context, scope Scope, id int64, status string) (*Item, error)
    SetItemProcessStatus(ctx context.Context, scope Scope, id int64, processStatus string) (*Item, error)
    DeleteItem(ctx context.Context, scope Scope, id int64) error
}
```

`CreateItem` 每次创建一条新知识，内容相同也会分配不同的 ID。`UpdateItem` 按知识 ID 替换 `ItemSpec`，保留动态字段、产物地址、启停状态和处理状态。只更新动态字段走 `PatchMetadata`。空补丁返回当前记录，不刷新更新时间。`Unset` 中重复的键按一次删除处理。

### 3.3 知识列表与多字段查询

```go
type Page struct {
    Limit     int
    Cursor    string
    WithTotal bool
}

type Result[T any] struct {
    Rows       []T
    NextCursor string
    Total      *int64
}

type ItemQuery struct {
    ContentType   string
    Status        string
    ProcessStatus string
    Filter        *searchfilter.UniversalFilterCondition
    SortBy        string
    Desc          bool
    Page          Page
}

type ItemSummary struct {
    ID            int64
    Title         string
    ContentType   string
    Status        string
    ProcessStatus string
    Metadata      Metadata
    UpdatedAt     time.Time
}
```

- `ContentType`、`Status`、`ProcessStatus` 均支持独立或组合精确筛选，留空时不限制。
- 以[现有条件树](searchfilter/filter_condition.go)为输入，使用 [searchfilter 构造器](searchfilter/builder.go) 组合条件。顶层强制合并授权范围、库 ID、未删除条件和普通字段，用户的 OR 只作用于 `Filter` 内部。
- 默认按 ID 升序，也可按更新时间或允许排序的单值元数据字段排序，并列时按 ID 排序。仅动态元数据需要 `NULLS LAST`，缺失值排在最后。ID、更新时间和分块序号均非空，直接按指定方向排序。列表不读取正文、布局、分块或向量。
- `Limit` 为 0 时每页默认 50 条，每页上限由调用方控制。Store 需多查一条判断是否有下一页，因此不接受负数和 `math.MaxInt`。
- 知识库和知识列表的游标只记录末行 ID 和必要的排序值。排序值取自数据库实际排序表达式，避免字段改类型后因旧值与排序结果不同而重复翻页。调用方切换租户、知识库、筛选条件或排序时清空游标。Store 每次按当前范围和条件查询。分页期间修改排序值可能改变位置，一致性导出需另用固定快照。
- 默认不查总数，`Total=nil`。普通知识库和知识列表直接查询，不开显式事务。知识列表只在按元数据筛选或排序时读取字段定义，普通查询为空时再确认知识库是否存在。
- 需要字段定义、检查分块是否被替换或指定 `WithTotal=true` 时，同一页的多次查询共用一个只读事务。总数统计所有匹配记录，不受游标位置影响。
- `GetItems`、`GetChunks` 按传入 ID 的首次出现顺序批量回读，只返回当前范围允许的记录，空数组返回空结果。管理列表可见未就绪知识。面向检索的回读必须额外检查可见性。

**元数据组合检索示例**

```go
page, err := pg.ListItems(ctx, scope, store.ItemQuery{
    Filter: searchfilter.And(
        searchfilter.In("metadata.fonds", "001", "002"),
        searchfilter.Between("metadata.year", 2020, 2025),
        searchfilter.In("metadata.subjects", "教育", "建设"),
    ),
    SortBy: "metadata.year",
    Desc:   true,
    Page:   store.Page{Limit: 30},
})
```

这里查的是两个全宗中、年度在闭区间内、主题至少命中一项的知识。首版支持 AND、OR、标量相等、IN、数字和日期范围。多值 IN 按任一元素匹配。缺失键不匹配上述比较。拒绝未定义字段、禁用过滤的字段、空 IN、非法类型和不支持的运算符，禁止忽略条件后扩大结果集。

以后启用外部元数据引擎时，查询层可将相同条件交给它取得有序候选 ID，随后由 `GetItems` 批量复核。对已删除或不再满足条件的候选做剔除和补取。索引滞后且要求严格完整的分页或总数时，直接走 PG。写入始终先经过 `Items`。

### 3.4 替换与读取分块

```go
type Chunks interface {
    ReplaceChunks(ctx context.Context, scope Scope, itemID int64, chunks []ChunkSpec, artifacts map[string]string) ([]Chunk, error)
    SetChunkStatus(ctx context.Context, scope Scope, id int64, status string) (*Chunk, error)
    ListChunks(ctx context.Context, scope Scope, itemID int64, page Page) (Result[Chunk], error)
    GetChunks(ctx context.Context, scope Scope, ids []int64) ([]Chunk, error)
}
```

- `ReplaceChunks` 接受完整的非空分块集合，按输入顺序返回新分块。替换后使用新分块 ID 同步索引，旧 ID 无法再查回。产物地址随分块整体替换，传 `nil` 或空映射时清空为 `{}`。分块列表为空、序号重复或不连续、父分块序号非法时拒绝替换。
- `SetChunkStatus` 按分块 ID 单独启停，只接受 `enabled` 或 `disabled`，其他值返回 `ErrInvalid`。重复设置相同状态时跳过写入。分块已被替换、所属知识或知识库已删除时返回 `ErrNotFound`。
- `ListChunks` 用于管理端预览，按序号返回全部现有分块。知识库、知识或分块停用，以及知识处于 `pending` 或 `failed` 时仍可查看。尚无分块返回空列表。知识库或知识已删除、超出访问范围时返回 `ErrNotFound`。游标绑定首个分块 ID，替换后使用旧游标返回 `ErrConflict`。
- `GetChunks` 用于检索回读。知识库、知识和分块均须启用，知识须为 `ready`。跳过已删除或超出访问范围的记录。

### 3.5 共同约定

- 首参为 `context.Context`，取消传到底层，当前未提交事务回滚。成功返回后调用方可以释放输入缓冲区。返回的 map 和 slice不与后端内部缓存共享可变数据。
- 提供可由 `errors.Is` 判断的 `ErrInvalid`、`ErrNotFound`、`ErrConflict`、`ErrUnsupported`。未授权范围内的指定 ID 与不存在返回相同结果。单条查询未命中返回错误，列表未命中返回空集合。
- 状态更新按租户、知识库和目标记录限定范围。已删除的记录及其下级记录返回 `ErrNotFound`。公开错误不携带连接信息、完整正文或对象访问凭据。
- 不向上层提供通用 `Save(any)` 或任意 SQL 条件。不同写入方法只允许修改各自拥有的字段。没有跨实现暴露的事务句柄。

## 4. 一次写入如何生效

### 4.1 调用顺序

沿用第 2 节的 `schema` 和 `values`。下表按调用顺序展示参数如何衔接，每一步都在成功后继续。

| 调用 | 成功后取得的结果 |
|---|---|
| `pg.CreateKnowledge(ctx, tenantID, store.KnowledgeSpec{Name: "资料库", MetadataSchema: schema})` | `kb`，后续使用 `kb.Scope` |
| `pg.CreateItem(ctx, kb.Scope, store.NewItem{ItemSpec: spec, Metadata: values})` | `item`，其中 `spec` 描述标题、内容类型和原始资源地址 |
| `pg.ReplaceChunks(ctx, kb.Scope, item.ID, chunks, refs)` | 返回带新 ID 的分块，同时更新知识状态和解析产物地址 |
| `pg.PatchMetadata(ctx, kb.Scope, item.ID, store.MetadataPatch{Set: store.Metadata{"year": 2025}})` | 修正年度后的知识。再次执行第 3 节的查询即可验证 |

### 4.2 替换一件资料

假设一份资料原有 12 个分块，重新解析后生成 10 个。

1. 调用方完成解析、分块和 S3 上传，准备全部 10 个分块及新的产物地址。解析失败时不调用 Store。
2. Store 校验分块序号、父子关系和启停状态，分配新 ID。开启事务，按归属和删除条件锁定知识库和目标知识，只读取两者的 ID。知识库或知识停用时仍可替换分块，替换不会自动启用它们。
3. 按租户、知识库、知识 ID 删除原来的 12 个分块，插入全部 10 个新分块，更新产物地址并将 `ProcessStatus` 设为 `ready`。
4. 提交后库里只保留 10 个分块。任一步失败，事务回滚，原有 12 个分块、状态及产物地址不变。S3 和外部索引不参与 PostgreSQL 事务。

### 4.3 写入边界

- `UpdateItem` 和 `PatchMetadata` 不改变处理状态。修改标题、原始资源地址、内容类型或内容哈希后，已就绪的知识仍可检索原分块。是否重新处理由上层决定。若原分块应退出检索，调用方需显式设置 `pending`。
- `SetItemStatus` 只接受 `enabled` 或 `disabled`，其他值返回 `ErrInvalid`。重复设置相同状态时跳过写入，启停不改变 `ProcessStatus`。重新启用时，已就绪的知识可直接检索。知识库和知识软删除后立即退出普通查询。
- `SetItemProcessStatus` 只接受 `pending` 或 `failed`，其他值返回 `ErrInvalid`。两种状态都会让知识暂时退出检索，原分块仍保留。只有 `ReplaceChunks` 能在替换分块的事务中设置 `ready`。
- 同一条知识的替换在数据库内串行提交，后提交的整组生效。消费方负责同一条知识的任务顺序和去重。重复执行会重新分配分块 ID。

## 5. PostgreSQL 表与索引

[store/model](store/model/) 是独立的 Go 模块，供三个适配器共用。它只依赖领域契约和 GORM，不引入具体数据库驱动。`gorm` 标签指定列名和中文注释，`comment`、`desc` 和建表 SQL 中的列注释保持一致。业务调用仍使用 `store.Store`，无需传入 GORM 模型。

| 领域结构 | GORM 模型 | 读写边界 |
|---|---|---|
| `store.Knowledge` | [`model.Knowledge`](store/model/knowledge.go) | 配置、字段方案和启停，使用 `gorm.DeletedAt` 实现软删除 |
| `store.Item` | [`model.KnowledgeItem`](store/model/knowledge_item.go) | 保留主输入、元数据、产物、启停和处理状态，支持软删除 |
| `store.Chunk` | [`model.KnowledgeChunk`](store/model/knowledge_chunk.go) | 按知识全量替换，按序号读取，检索时核对知识可见性 |

普通新增、查询、更新和软删除分别使用 GORM 的 `Create`、`Take/Find`、`Select(...).Updates` 和 `Delete`。`UpdateKnowledge` 和 `UpdateItem` 显式选择可写列，通过 `RETURNING` 取回整行。两者和对应的软删除都只执行一条写入语句，归属和软删除条件直接写入 `WHERE`，未命中返回 `ErrNotFound`。动态字段使用共享模型包注册的 `knowledge_json` 序列化器，读回时以 `json.Number` 保留整数精度，其他 JSON 字段使用内置 `json` 序列化器。

启停和处理状态通过 GORM 的 `Update` 配合 `RETURNING` 直接返回更新后的记录。没有更新时，按相同范围查询一次，区分状态相同和记录不存在。重复设置相同状态不会刷新更新时间。

共享模型不指定 JSON 列的物理类型。PostgreSQL 和 ParadeDB 使用 JSONB。MySQL 使用 JSON，以 `JSON_OVERLAPS` 匹配候选值，范围和分页比较保留 JSON 类型。MySQL 写入后在同一事务中回读，确保返回值与数据库一致。

分块使用 `CreateInBatches` 每批最多写入 500 条，所有插入与旧分块删除、知识更新共用一个事务。动态过滤与排序等查询使用参数化 SQL 或 GORM 查询表达式。表、复合外键、部分索引和 GIN 索引统一由[版本化 SQL](store/postgres/migrations/001_store.sql)维护。

### 5.1 物理字段草案

领域结构按业务组织，适配器负责列映射。三张表的 `id` 均使用应用层生成的正数 `bigint` 主键，`tenant_id` 为必填 `bigint`。时间列使用 `timestamptz`。除注明可空的列外均必填。对象、数组和普通字符串的空值分别用 `{}`、`[]`、空串表示。

| 表 | 字段组 | PostgreSQL 列与类型 |
|---|---|---|
| `knowledge` | 标识、组织 | `id, tenant_id bigint`，`name, type, status text`，`graph_enabled boolean` |
| | 配置 | `metadata_schema, processing, models jsonb` |
| | 时间 | `created_at, updated_at`，`deleted_at` 可空 |
| `knowledge_item` | 归属、基本信息 | `id, tenant_id, knowledge_id bigint`，`content_type, title text` |
| | 主输入 | `uri, content_hash, parser_key text` |
| | 元数据和产物地址 | `metadata jsonb` 和 `artifacts jsonb` 均为对象，默认值为 `{}` |
| | 启停与处理状态 | `status, process_status text` |
| | 时间 | `created_at, updated_at`，`deleted_at` 可空 |
| `knowledge_chunk` | 归属 | `id, tenant_id, knowledge_id, item_id bigint` |
| | 层级、正文 | `index integer`，`parent_index integer` 可空，`type, content text` |
| | 定位和控制 | `locations, metadata jsonb`，`status text` |

`Knowledge.Scope.KnowledgeID` 对应知识库表主键。知识库表和知识表按租户及归属建立复合唯一键，子表用相应复合外键保证作用域一致。知识之间平级，父子分块只在同一条知识内生效。

### 5.2 先建哪些索引

下表用 `K` 代指 `(tenant_id, knowledge_id)`。活动记录指 `deleted_at IS NULL`。索引需要和实际查询的过滤、排序表达式一致。

| 用途 | 建议索引或约束 |
|---|---|
| 列库、按归属关联 | 知识库表唯一 `(tenant_id, id)`，知识表唯一 `(K, id)`。作为复合外键目标时保留包含已删除行的完整唯一约束 |
| 待处理知识 | 按实际积压量评估未删除的知识 `(K, process_status, updated_at, id)` |
| 分块读写 | 分块唯一 `(K, item_id, index)`，支持按条删除和顺序读取 |
| 动态等值和数组 | 对未删除的知识的 `metadata` 建共享 GIN，首版以 JSONB 包含查询为主。需要判断键存在时再评估操作符类 |
| 热点范围和排序 | 只为实际高频字段增加按库限定的类型化表达式索引，末尾带知识 ID。字段定义和排序方向必须与查询匹配 |

### 5.3 多字段组合检索

以 `fonds + year + subjects` 为例，先对**知识表**生成一个查询。全宗号和主题用 JSONB 包含条件，多个候选值使用 OR。年度按整数比较并排序，以 ID 作为并列顺序。只要知识列表时不关联分块表。需要检索分块时，把范围和可见性条件留在数据库内，避免先把几十万个 ID 拉进 Go。

- 普通查询值参数化。动态字段先按所在库的 Schema 解析，字段路径不得直接拼接用户输入。热点表达式从受控定义生成，使用执行计划验证参数化查询能否命中相应索引。
- 两个库相同键名可以有不同类型。表达式必须限制作用域并防止不合法的强制转换。日期和时间按统一格式存储，查询与索引共享同一归一化规则。
- 不为每种字段组合建索引。低选择性条件、范围排序、精确总数和深页分别测量。索引加速效果由数据分布决定。记录扫描行数、排序与回表成本、索引大小、写放大，再决定是否增加复合索引或专用检索后端。
- 单馆按 140 万件、750 万页估算。每页 2 块时约 1,500 万行分块。若每件有 50 个字段，展开为逐值行约 7,000 万行，尚未计多值。先将字段值保留在 140 万条知识中，不预设逐值表、按库分表或分库。

## 6. 评审和验收

| 场景 | 必须观察到的结果 |
|---|---|
| 同一实例服务两个库，字段同名不同类型 | 各库独立校验，跨库访问和分块关联被拒绝 |
| 相同内容创建两次 | 返回不同的知识 ID，删除其中一条不影响另一条 |
| 更新知识内容 | 启停状态和处理状态不变，已就绪的原分块仍可检索 |
| 停用或未就绪 | 管理端可预览已有分块，检索不返回这些分块 |
| 只修改元数据 | 保留 0、false 和空数组，未提交键不变，删除必填键失败。处理状态和分块保持不变 |
| 删除元数据字段定义 | 修改其他字段时旧值保留。禁止用已删除字段写入、过滤或排序，可用 `Unset` 清理旧值 |
| 同一条知识并发替换、禁用或删除 | 每次提交一条知识的全部分块，分块不混写，停用时允许替换，删除后拒绝替换 |
| 超过 500 条分块、后续插入失败、错误序号 | 成功后无旧分块，失败时原分块、产物地址及知识状态保持不变 |
| S3 写入成功但数据库失败 | 当前引用保持不变，未引用对象可识别并延后回收 |
| 转换为外部检索并回切 PG | 知识、字段与分块 ID 不变，候选经过作用域与可见性复核 |
| 典型组合过滤、范围排序、总数、深页 | 与基准结果一致。按[容量验证计划](DESIGN.md#122-容量与性能验证)记录延迟和空间开销，不提前承诺单一耗时 |

**建议评审顺序**　先确认 `Knowledge / Item / Chunk` 的边界、元数据类型和替换规则，再确认三组方法的粒度，最后用真实样本决定物理索引。第一阶段无需定义队列消息、解析器 API、图谱表或向量引擎的内部数据结构。
