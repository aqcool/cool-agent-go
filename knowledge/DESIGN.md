# Cool Agent Go 知识库重构设计

**设计草案 · 待评审**

本文记录目标架构、迁移顺序和验收条件。现有接口以仓库源码为准。第一阶段 Store、PostgreSQL 适配器和第二阶段 Source 注册、分发、Text、File、Directory、URL、Auto、Repo 和飞书处理器已实现。Asynq 和 Hatchet 已接通 [Add 和 HandleTask](ingest.go)，支持按来源添加和按知识 ID 重试。

**阅读指引**　[实例与宿主](#2-实例与宿主的边界) · [存储契约](#31-第一阶段定义存储契约) · [Source 接入](#32-第二阶段-source-接入与分发) · [持久化](#4-数据模型与-postgresql-持久化) · [S3 布局](#5-s3-原件和结构化解析产物) · [元数据](#6-动态元数据与组合过滤) · [多引擎](#7-多引擎组合与切换) · [Worker](#8-withworker-与入库生命周期) · [Hooks](#9-withhooks-扩展点) · [迁移](#11-迁移顺序与回滚) · [验收](#12-验收与待决事项)

## 1. 设计结论

以 `knowledge.New(opts ...Option)` 创建的实例为组装入口。宿主按知识库注入存储、检索、解析、任务执行和生命周期扩展。一个实例可以从空库开始工作，也可以打开已有库。上传一份文件、批量导入目录和工作流写入文本，最终走同一套知识入库流程。

| 议题 | 设计决定 |
|---|---|
| 框架边界 | `cool-agent-go` 独立定义领域模型、存储接口、数据库结构与读写。宿主负责应用接入和实例组装 |
| 数据持久化 | 首选 PostgreSQL。常规读写使用 GORM，复杂查询使用参数化 SQL，数据库结构由版本化 SQL 管理 |
| 文件与解析产物 | 业务端提供原件 URI。解析生成的 Markdown、完整布局 JSON、图片及媒体产物存 S3。数据库保存地址、产物地址、定位信息和检索分块 |
| 动态元数据 | 每库独立定义字段，知识保存完整值。首版用 JSONB 和按需索引，不预置行业列 |
| 检索后端 | 默认由 PostgreSQL 提供元数据、全文、向量和图谱能力。允许同一实例承担多种能力，也允许不同引擎组合 |
| 数据接入 | 按实例注册来源处理器和解析器。添加知识时选择来源，Source 将输入统一为逐份资料并指定解析方式 |
| 任务与扩展 | `Add` 需要配置 Worker。查询和直接使用 Store 不依赖队列 |
| 首期部署 | 单馆单套 PostgreSQL + S3。先不按库建表、不分库分区、不强制安装外部搜索引擎 |

### 适用规模

基准场景为**单个县级档案馆，约 140 万件、750 万页**，平均每件约 5.36 页。一个馆可以有多个知识库。档案只是用于检验设计的样本，企业 Wiki、FAQ、产品文档、图片及音视频共享相同模型。

按每页 2 个分块估算，约有 1,500 万个分块。每个分块一个 1,024 维 float32 向量，原始向量约 61.44 GB。每页布局假设为 20 KB，未压缩约 150 GB。以上为十进制容量估算，未含索引、行开销、备份、图谱和多模态向量。实际分块数、压缩率和峰值空间需采样测量。

## 2. 实例与宿主的边界

**`BuiltinKnowledge` 负责协调一次添加。** 下图表示实例使用的能力。实际调用顺序见[任务粒度](#82-任务粒度)。

```text
BuiltinKnowledge
├── Worker               提交任务
├── Source 注册表         按来源标识找到处理器
├── Parser 注册表         按 Material.Parser 找到解析器
├── Wiki                 从解析布局计算页面目录和引用关系
├── Chunking             按策略分块
├── Store                读写知识、处理状态和分块
└── Embedder / 索引后端   按配置生成向量和更新索引
```

队列适配器通过 [`worker.Handler`](worker/worker.go) 回调 Knowledge。来源处理器通过 [`yield`](source/handler.go) 把资料交回 Knowledge。两者只调用各自收到的函数，无需持有知识库实例。模块可共享 `store.Scope`、`store.NewItem` 等数据类型，读写 Store 的调用由 Knowledge 发起。

### 2.1 职责归属

| 位置 | 职责 |
|---|---|
| `knowledge` | 组装实例，校验作用域，分发来源，逐份调用解析、分块、存储和索引能力 |
| `source` | 调用注入的读取、原件保存和解析选择函数，逐份交付 `Material` |
| `faq` | 合并问法、答案和反例，定义问答生成与检索策略。结构化文件由 `extractor/faq` 解析 |
| `wiki` | 定义页面字段和主题提取回调，合并事实、生成目录并计算出链。由 Knowledge 调用并保存结果 |
| `worker` 及其适配器 | 定义任务和回调签名，适配 Asynq 或 Hatchet 的投递与消费 |
| 使用该库的 Go 程序 | 根据已授权的身份提供 `Scope`，配置实例和访问凭据，注册消费回调，管理客户端和进程生命周期 |

调用方从可信身份确定租户和库范围。Knowledge 在读写和消费时沿用该范围，Source 按范围校验原件访问权限。队列消息中的来源参数不得改写范围。

通用包不依赖具体应用的内部包、生成的数据库模型或进程配置。库保留可识别的错误，调用方决定如何展示或映射。缺少有效库范围时拒绝执行，需要跨库维护时应单独授权。

### 2.2 实例配置

下表描述组装关系。各后端由调用方创建，SDK 无需全局引擎注册中心。

| Option | 职责 | 现状或兼容要求 |
|---|---|---|
| `WithKnowStore` | 业务持久化，管理库、知识、分块和解析产物地址 | 已实现。通过 `kb.KnowStore()` 访问，未注入时返回 nil |
| `WithArtifactCleaner` | 释放当前条目的解析产物，保留共享引用 | 消费端注册，原件归宿主管理 |

显式重新解析可启用 `WithReplacementCleanup()`，在覆盖旧分块 ID 前清理旧索引和已弃用的产物。同一条目的写入由宿主串行化。已有条目的更新调度仍由宿主负责。
| `WithMetadataStore` | 知识的条件检索、排序、可选分面统计 | 拟新增。字段定义与原始值归 KnowStore |
| `WithFullTextStore` | 词法检索、关键词召回 | 拟新增。可复用支持关键词模式的现有后端 |
| `WithVectorStore` | 向量写入和检索 | [已有](default_options.go)，保留现有接口与模式 |
| 图谱适配 | 图谱写入、证据管理及遍历 | 已有 [NewGraphKnowledge 与 WithGraphStore](graph_knowledge_default.go)，后者返回 GraphKnowledgeOption。统一实例接入时避免同名冲突 |
| `WithSourceHandlers` | 按切片批量注册接入处理器 | [已实现](dispatch.go)。每次调用传入具体内容 |
| `WithParsers`、`WithChunker` | 按标识注册解析器，配置分块策略 | 已支持注册 [extractor.Parser](extractor/extractor.go)，可选用 [chunking.Strategy](chunking/strategy.go) 处理整份布局 |
| `WithEmbedder`、`WithRetriever`、`WithQueryEnhancer`、`WithReranker` | 向量生成、检索编排、查询增强、重排 | 已有。继续支持自定义 Retriever |
| `WithOriginalOpener` | 按作用域和原件 URI 打开解析输入 | [已实现](ingest.go)。消费端负责授权，Knowledge 关闭读流 |
| `WithWorker` | 借用 Asynq 或 Hatchet 任务提交端 | [已实现](worker/worker.go)。宿主单独注册消费函数 |
| `WithHooks` | 注册实例级生命周期扩展 | [已实现](hooks.go)。任务状态由队列后端提供 |

**组装示例**

以“业务数据用 PG，全文和元数据用 Meilisearch，向量用 Qdrant，入库走 Asynq”为例，调用方把以下选项传给同一次 `knowledge.New`。这是接口草图，省略连接创建和配置校验。

```text
pgStore, err := postgres.New(db, postgres.WithIDGenerator(idGenerator))
if err != nil {
    return err
}

knowledge.New(
    knowledge.WithKnowStore(pgStore),
    knowledge.WithArtifactStore(s3),
    knowledge.WithMetadataStore(meili),
    knowledge.WithFullTextStore(meili),
    knowledge.WithVectorStore(qdrant),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("upload", uploadHandler),
    }),
    knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "office-v1", Parser: officeParser},
        {Key: "ocr-v1", Parser: ocrParser},
    }),
    knowledge.WithOriginalOpener(openOriginal),
    knowledge.WithChunker(chunker),
    knowledge.WithEmbedder(embedder),
    knowledge.WithReranker(reranker),
    knowledge.WithWorker(asynqWorker),
    knowledge.WithHooks(hooks),
)
```

默认 PG 部署把上述三个检索角色指向相应的 PostgreSQL 实现。只调整角色绑定不会搬迁已写入的数据，已有库切换见第 7 节。

**组装约定**

- `postgres.New` 直接使用宿主传入的 `*gorm.DB`，在创建实例时确定[主键生成器](STORE_DESIGN.md#主键生成)。默认使用进程内共享的 Sonyflake。多进程写同一数据库时，应通过 `postgres.WithIDGenerator` 注入宿主统一管理的生成器。
- 先应用全部 Option，再校验启用的能力。保留 [New](default.go) 当前构造签名，宿主可在启动时显式校验。调用未配置的能力时返回明确错误。纯元数据或全文查询无需向量模型。
- 以“后端实例 + 目标索引 + 记录粒度”确定写入目标。同一引擎承担多个角色时，合并相同目标的写入。知识和分块两种粒度的记录不可仅凭实例相同合并。
- `Add` 只返回队列任务标识，未注入 Worker 时失败。`Search` 仍直接返回检索结果。
- 共享连接池、队列服务器和外部客户端由创建者关闭。保留现有 `Close` 约定，通过适配器区分借用和自有资源，避免多角色重复关闭。
- 新能力放在具体实例或小接口中，保留 [Knowledge](knowledge.go) 的最小检索契约，避免强迫第三方实现管理、写入和调度。

### 2.3 面向调用方的操作

拟议的管理操作按用途分组。下表以方法名说明调用语义，具体签名在实现前评审。

| 调用入口 | 职责与返回语义 |
|---|---|
| `CreateItem`、`UpdateItem` | 校验知识及元数据，返回已保存的知识 ID 和处理状态。保存成功不等于索引已经可用 |
| `GetItem`、`ListItems` | 在授权范围内按条读取，和分块检索使用一致的字段定义与过滤语义 |
| `DeleteItem` | 提交逻辑删除后立即停止对外展示，并保留清理所需的信息 |
| `IndexItem`、`ReindexItem`、`Reindex` | 后续按需扩展重建能力，首版只处理已有知识的单件入库 |
| `Search` | 保留现有 Agent 检索入口。元数据目录分页与分面通过知识查询提供，避免把知识总数解释为分块数 |
| `kb.Add` | 按本次来源和输入提交一个后台任务，返回任务 ID。未配置 Worker 时直接报错 |

从来源添加资料走 `Add`。已有知识可以按 ID 单独处理，跳过 Source。

## 3. 存储契约与 Source 接入

### 3.1 第一阶段定义存储契约

详见[第一阶段 Store 设计](STORE_DESIGN.md)。先在 [knowledge/store](store/) 约定跨模块使用的数据结构和读写规则，再由 PostgreSQL 适配器映射到三张核心表。第一轮评审从“新建一个库、导入一件资料、修改元数据、替换分块、按条件查回”开始。整个流程无需 Source、Worker 或向量模型。

| 拟议结构 | 先要确定的字段与规则 | 依赖方 |
|---|---|---|
| `Scope`、`Knowledge` | 租户与库 ID、库类型、状态、处理策略、模型绑定。创建或列出库按租户授权，库内操作必须同时限定库 ID | 所有读写与检索 |
| `MetadataSchema`、`FieldDefinition` | 每库独立的字段键、类型、必填、多值、可过滤性。区分未填写、显式清空与零值 | 编辑、导入、条件过滤 |
| `Item` | 知识 ID、内容类型、原始资源地址（URI）、完整元数据、内容哈希、启停状态、处理状态和产物地址 | 上传、Wiki、Source、Worker |
| `Item.Artifacts`、`Chunk.Locations` | 按产物类型查找文件地址，按分块定位页码、布局块、空间范围或时间段。完整布局留在 S3 | 解析、重新分块、引用回显 |
| `Chunk` | 分块 ID、所属知识、分块序号、父分块序号、分块正文、定位、元数据、分块状态 | 分块、索引、检索、图谱证据 |

**需要先验证的写入规则**

1. 每次创建知识都生成新的知识 ID。重复导入时由调用方决定新建还是按已有知识 ID 更新。
2. 修改元数据时，显式写入 `false`、`0` 或空数组必须生效，未提交的字段保持原值。按库校验字段定义，知识列表可用同一条件树过滤和稳定分页。
3. `ReplaceChunks` 对一条知识执行一次事务，删除旧分块、插入全部新分块、更新产物地址和状态。替换失败时原数据不变。知识库或知识停用时仍可替换分块，启停状态保持不变。删除后拒绝替换。
4. `SetChunkStatus` 只修改指定分块。管理端通过 `ListChunks` 预览现有分块，停用或未就绪时也可查看。检索通过 `GetChunks` 回读，要求知识库、知识和分块均已启用且知识已就绪。两者都检查归属并排除已删除的数据。

Store 按新库设计，独立确定主键、字段类型和分块替换规则。领域接口不依赖宿主的数据库结构。

`WithKnowStore` 绑定业务读写能力。向量和图谱由相应的检索适配器管理各自的表和索引。第一阶段验证 PostgreSQL 的知识过滤，后续再把过滤接入全文、向量及图谱召回。

### 3.2 第二阶段 Source 接入与分发

详见 [Source 接入方案](SOURCE_DESIGN.md)。宿主在 `knowledge.New` 时分别注册来源处理器和解析器。[DispatchSource](dispatch.go) 根据本实例的来源标识找到对应处理器，逐份向回调交付资料和选定的解析器。`kb.Add` 只提交任务，后台由 Knowledge 的处理函数调用该分发入口。粘贴文本、上传文件、抓取网页、扫描目录和外部数据源批量导入共用此入口。

已提供 [Text](SOURCE_DESIGN.md#25-text-粘贴文本)、[File](SOURCE_DESIGN.md#26-file-上传与已有原件) 和 [Directory](SOURCE_DESIGN.md#directory-目录扫描) 处理器。目录扫描逐个文件复用上传流程。宿主为各处理器注入[解析选择规则](SOURCE_DESIGN.md#24-解析选择)。文本和上传流在保存前选择解析器，已有原件经宿主授权后直接引用。调用示例见[切片注册与分发](SOURCE_DESIGN.md#27-组装示例)。

[URL 处理器](SOURCE_DESIGN.md#29-url-处理器) 沿用文件上传流程。宿主按库授权抓取单个网页或下载文件，处理器为本次快照选择解析器并交付持久原件引用。整站遍历另行设计。

[Auto 和 Repo](SOURCE_DESIGN.md#auto-和-repo) 按实例注册。Auto 识别 URL、授权路径和文本。Repo 默认逐文件交付。需要跨文件解析时，配置 `repo.Handler.Snapshot` 和 `code.Parser`。代码检索工具通过 `WithCodeSearchRepoInfos` 接收仓库说明。

[飞书处理器](SOURCE_DESIGN.md#210-飞书处理器) 支持单篇新版文档或云盘文件夹分页导入。宿主负责授权、文档块转换和文件下载。处理器先交付正文，再按顺序交付独立附件，每份都复用现有的解析选择与原件保存流程。

`DispatchSource` 是 Knowledge 的底层分发方法。处理器只选定解析器标识。分发器查找实例中的解析器，再把 `Material` 和 `extractor.Parser` 一起传给回调。直接分发保留原来的调用语义。

首版采用逐份追加。读取中断或取消时保留已写入的资料，不能根据“本次未出现”推断删除。图谱索引由消费端通过 `WithGraphIndex` 注入。

## 4. 数据模型与 PostgreSQL 持久化

### 4.1 知识库、知识、页面与分块

- **知识库**决定组织方式。类型为通用、问答和 Wiki，分别使用 `store.KnowledgeTypeGeneral`、`store.KnowledgeTypeFAQ`、`store.KnowledgeTypeWiki`。图谱是可叠加能力，创建界面可以提供图谱预设。
- **知识**代表一份可管理的内容。业务端提供 `URI` 和 `ContentType`，例如 PDF 对应 `application/pdf`。业务端负责校验名称、标题、原件地址和内容类型，允许自定义 MIME 类型。知识之间平级，父子关系只用于同一条知识内的分块。
- **页面与布局块**描述解析结果。PDF、扫描件可以有页码和坐标，音视频采用时间轴，纯文本可没有物理页。
- **分块**服务于检索。一个页面可产生多个分块，一个分块也可以引用多页。支持父子分块、表格、图像区域和媒体片段。
- **FAQ** 用子块索引标准问和相似问，父块保存答案和反例。限定范围的检索按父块去重，原始问题精确命中反例时排除该答案。
- **Wiki** 沿用各来源的接入处理器。每份资料对应一个页面，Knowledge 将解析结果交给 [wiki](wiki/page.go) 计算目录和出链，通过 Store 更新页面元数据。反向引用按目标路径查询出链。见 [FAQ 和 Wiki 接入示例](../docs/mkdocs/zh/knowledge/management.md)。

### 4.2 核心表与按需部署的索引

| 表 | 关键字段与约束 | 设计目的 |
|---|---|---|
| `knowledge` | `tenant_id, id, type, status, graph_enabled, processing, models, metadata_schema` | 库级配置、字段定义和启停状态 |
| `knowledge_item` | `knowledge_id, content_type, uri, content_hash, parser_key, metadata, artifacts, status, process_status` | 主输入、知识属性、当前产物和状态 |
| `knowledge_chunk` | `knowledge_id, item_id, index, parent_index, type, content, locations, metadata, status` | 按条全量替换，支持父子分块和引用定位 |

`knowledge_item.parser_key` 与原件引用一起保存。部署前执行 [解析选择迁移](SOURCE_DESIGN.md#31-保存解析选择)。

详细字段和索引见 [Store 的 PostgreSQL 设计](STORE_DESIGN.md#5-postgresql-表与索引)。三张表均限定租户和库范围。按需部署向量点、图谱实体、关系和证据等检索数据。即使首选 PostgreSQL 承担全部能力，各适配器仍独立维护其物理结构。

### 4.3 ORM 与迁移

- `knowledge/store` 定义领域对象和读写契约，[store/model](store/model/) 定义共享的 GORM 模型，`knowledge/store/postgres` 独立模块复用 [storage/gorm](../storage/gorm/gorm.go)。常规 CRUD 使用 GORM，JSONB、pgvector、图遍历及批处理可用同一事务句柄执行参数化 SQL。
- SDK 持有表结构和版本化迁移脚本，分别验证空库初始化、增量升级、约束与索引。实例构造不执行自动建表或删表。
- 保留 `tenant_id + knowledge_id` 等高频范围索引。知识排序结合稳定 ID 分页。调用方更换查询范围、条件或排序时清空游标。普通列表直接查询，统计总数、读取字段定义或检查分块替换时使用同一读快照。列表统计按本页 ID 批量聚合，避免每条记录分别计数。
- 启用 PostgreSQL 向量适配器时按模型和维度管理向量列及索引，核心表不重复存储向量。
- 首期使用共享表。只有执行计划、维护窗口和资源监控证明需要分区时，再评估按库分区、主外键兼容性及大库倾斜。

## 5. S3 原件和结构化解析产物

宿主管理原件的上传、授权和清理。直接写入 Store 时由业务端提供原件 URI。Text 处理器将手写文本和 Markdown 转为 UTF-8 流，与 File 上传共用宿主的[原件保存接口](SOURCE_DESIGN.md#23-原件保存)。宿主应能按 URI 恢复文件名和内容类型，供后续解析使用。Store 按原值保存产物引用。宿主及文件存储层负责校验产物类型、地址和访问权限。

布局 JSON 由 `knowledge/extractor` 定义。[Document](extractor/document.go) 保存页面和按阅读顺序排列的[布局块](extractor/block.go)。宿主注册可用解析器，Source 按资料指定解析器。直接调用解析接口时由调用方选择。分块时读取布局块，省去通过 Markdown 反推结构的步骤。

[音视频解析器](extractor/media/README.md) 已接入 cool-media-go，输出带时间戳的语音、声音事件、场景和关键帧。现有分块策略负责按时间聚合和场景融合。

[CoolDoc](extractor/cooldoc/) 使用独立 Go 1.26 模块，依赖 `cool-doc-go v1.8.0`，本地解析 Office、CAD、Markdown 等文件。支持的扩展名从上游读取一次，`SupportedFormats` 返回带点的扩展名列表副本。CoolDoc 不支持 PDF 和 OCR。调用方可选用 DocBolt 或 MinerU 解析 PDF 和识别扫描件，SDK 不自动切换解析器。

`cooldoc.New` 保留 Option 模式，`WithParseOptions` 传入上游原生配置，可限制文件大小、内嵌图片大小、CAD 单页像素数和 XLSX 单元格总数。单个原件默认最多读入 128 MiB。解析结果按字段转换为统一布局，保留页面、表格和块间引用。每份文档内相同的内嵌资源只调用一次 `Input.SaveAsset`，用返回的 URI 替换内嵌数据。省略回调时保留布局块并去掉内嵌数据，外部 URI 原样保留。

[DocBolt](extractor/docbolt/) 和 [MinerU](extractor/mineru/) 各自提供原生 HTTP 客户端。业务可以直接读取 OCR 行、词和像素坐标，或下载 MinerU 产物。入库时用 `extractor.Parser.Parse` 获取布局，已有原生结果时直接调用各包的 `Convert`。

- DocBolt 的 `ParseOptions` 和 `PDFOptions` 共用 `Options` 中的识别参数。`Parse` 自动开启版面检测，按 `Text` 决定是否聚合段落。原生 OCR 请求独立传参，流式事件处理在 `stream.go`。
- DocBolt 按页和区域合并结果。同一区域有完整表格 HTML 或公式 LaTeX 时只输出一次，普通段落和文字行可以有多条。段落已覆盖的 OCR 行不再输出。补充行按纵坐标插入，保留段落之间、OCR 行之间的原有阅读顺序。坐标不足时保留已有顺序。
- MinerU 默认使用 Tasks 服务。提交单文件后，文件处于 `waiting-file` 却缺少上传地址时立即报错。独立的 file-parse 服务可以直接返回 ZIP，也可以先返回请求 ID，再轮询状态并下载结果。
- MinerU 先检查布局页码，再按文档去重并通过 `Input.SaveAsset` 保存图片。`Parse` 通过 `WithLimits` 设置资源上限。单独转换 ZIP 时调用 `mineru.Convert(ctx, archive, saveImage, mineru.Limits{})`，第四个参数传一份限制，零值沿用默认配置。

- `Block.ID` 在当前文档内唯一，供 `Chunk.Locations[].BlockID` 引用。`Document` 同时保存 `Pages`、`Media` 和 `Blocks`，没有可靠分页的文档可省略 `pages`，有分页的文档保留空白页。
- 已合并的跨页内容使用 `Locations` 中的多个位置项。分开输出的续段、续表通过 `continued_from` 指向上一块，图注和脚注通过 `target_id` 指向主体。
- [Table](extractor/table.go) 用 `rows` 保存单元格显示文本。`merges` 只记录明确的合并区域，普通重复值和前导零原样保留。无法用行列表示的表格单独保存为 `html`。

默认按件保存压缩布局。普通文档一次读取，超大文档按页段拆分，清单记录页码范围及对象键。拆分阈值由样本大小和单页打开延迟决定。下面是一种目录示例，实际路径由文件存储层决定。

```text
{tenant_id}/{knowledge_id}/{item_id}/
└── parsed/
    ├── content.md
    ├── layout.json.gz
    ├── assets/...
    └── previews/...
```

| 位置 | 保存内容 |
|---|---|
| `knowledge_item.uri` | 原始资源地址，可指向本地文件、S3 对象或网络资源 |
| `knowledge_item.artifacts` | `map[string]string` 对应的 JSONB 对象，键为产物类型，值为 S3 对象键，例如 `layout` 指向布局文件。无产物时为 `{}` |
| S3 产物清单 | 页数或时长、解析器及格式版本、分段与图片引用 |
| `layout.json.gz` | 页面尺寸及旋转、块 ID、阅读顺序、类别、文字、坐标、置信度、表格结构和图片引用 |
| `knowledge_chunk.locations` | 无归一化框、单元格范围、页码与布局块 ID 以及时间/文本偏移。跨页或多区域按项记录，媒体保存时间范围。省略可选空字段，保留显式的零偏移 |

解析和分块模块负责检查分块类型、页码和定位范围，Store 只保存结果。页码从 1 开始。布局块坐标只保存在布局 JSON 中，以页面左上角为原点，取值范围为 0～1。需要高亮原文时，通过 `Artifacts["layout"]` 读取布局文件，按页码和 `BlockIDs` 查找坐标。保留无正文的图片、标题等布局块，避免从已切分的文本反推版面。图片以对象引用表示，布局中不嵌入 Base64。需要留存解析器原始响应时单独保存。

**替换与回收**

解析文件先上传到新对象键并校验，再调用 `ReplaceChunks` 同时提交分块和产物地址。知识保持启用且处理状态仍为 `ready` 时，替换提交前可继续检索旧分块。文件上传成功但事务失败时保留原引用，延后回收未引用的新文件。替换成功后回收旧文件前同样要确认没有其他引用或在途任务。

仅修改分块策略时优先从布局重新分块。仅切换向量模型时复用分块。两种情况都无需重复 OCR。历史知识缺少布局时标记能力缺失，按需补解析。

## 6. 动态元数据与组合过滤

### 6.1 字段和值

每库通过 `metadata_schema` 定义稳定字段键、显示名、类型、必填、多值、默认值、过滤和排序能力。建议类型为 string、integer、number、boolean、date、datetime，多值使用独立标志。日期按明确格式校验，时间统一时区。前导零有意义的编号保留为字符串。

每条知识的完整元数据保存在 `knowledge_item.metadata`。`knowledge_chunk.metadata` 只保存章节、内容类型等分块自身属性。外部索引按查询需要复制有限字段。修改字段定义只更新知识库配置，字段改显示名不影响稳定键。

删除定义后，已有知识保留原值，读取时仍会返回。该键不能再写入、过滤或排序。`PatchMetadata` 只校验本次修改的字段，允许通过 `Unset` 逐条清理已删除字段的值。重新使用同一键、修改类型或多值规则时，调用方负责检查已有数据，按需转换字段值并重建索引。

### 6.2 统一过滤语义

复用 [UniversalFilterCondition](searchfilter/filter_condition.go) 表达条件树。跨库查询按每个库的字段定义编译，业务字段使用允许列表，值使用参数绑定。

例如，用户要在两个库中查找全宗号为 001 或 002、年度在 2020 至 2025 年间、保管期限为永久或 30 年的项目验收资料。以下示意沿用现有条件树的 `value` 子节点格式，字段完全由使用者定义。

```json
{
  "operator": "and",
  "value": [
    {"field": "metadata.fonds", "operator": "in", "value": ["001", "002"]},
    {"field": "metadata.year", "operator": "between", "value": [2020, 2025]},
    {"field": "metadata.retention", "operator": "in", "value": ["永久", "30年"]}
  ]
}
```

- 同一字段的多个约束全部保留。授权范围、知识库绑定条件和请求条件取交集，冲突时结果为空。用户提供的 OR 子树不能扩大授权范围。
- 范围默认包含两端。标量 IN 表示属于集合，多值字段 IN 建议定义为任一元素匹配。数组全包含、空值、字段缺失、时区和模糊匹配规则需通过统一契约测试。
- 未定义、不可过滤、类型不匹配或后端不支持的条件，默认返回明确错误并指出库和字段。不可静默丢弃。跨库字段可按显式映射转换，禁止仅凭相同显示名合并。
- 纯元数据查询返回知识及可选分面，按知识去重计数。语义查询返回分块、所属知识、知识库和可追踪的引用位置。

### 6.3 PostgreSQL 默认检索路径

| 查询类型 | 首选方案 |
|---|---|
| 等值、多字段包含、数组包含 | JSONB 包含查询，按实际操作符选择 GIN。需要键存在查询时注意 `jsonb_path_ops` 的限制 |
| 高频日期、数字范围和排序 | 经过字段校验的类型化表达式索引，结合租户和库范围。根据查询计划选择，避免逐字段自动建索引 |
| 档号、文号、产品编码 | 规范化精确匹配，保留前导零和原始展示值，必要时单独支持前缀 |
| 中文正文、题名和 OCR 关键词 | pg_trgm 候选检索与词法排序。对短词、混合编码和 OCR 噪声单独评测 |
| 语义、媒体、实体与关系向量 | pgvector。按模型能力和维度隔离，条件与索引表达式保持一致 |
| 图谱查询 | 关系邻接索引和证据表，按范围及跳数限制展开，返回符合条件的来源分块 |

元数据约束应在候选截断前参与检索。先在知识层限定范围，再通过关联或半连接约束分块和图谱证据。禁止用“取固定数量的全库候选，再在进程内过滤”替代正确的受限检索。

满足条件的知识很少时，可对其分块精确计算向量距离。范围较大时评估近似索引、迭代扫描和候选补足。SQL 包含过滤条件并不保证近似索引先过滤，须与精确结果比较召回率。缺少 pgvector 时明确报告能力与降级路径，避免大库无提示地把全部向量读到内存。

如果动态范围字段多到难以维护表达式索引，再评估按需类型化索引表。由压测决定是否引入额外写入和维护成本。

## 7. 多引擎组合与切换

### 7.1 可选组合

下表是目标组装示例。具体实现按适配器声明的能力校验，名称不代表对应模块已经交付。

| 场景 | KnowStore | 元数据 | 全文 | 向量 | 图谱 |
|---|---|---|---|---|---|
| 默认单馆 | PostgreSQL | JSONB | pg_trgm | pgvector | PG 关系表，可关闭 |
| 统一外部搜索 | PostgreSQL | Meilisearch | Meilisearch | Meilisearch | PG 关系表 |
| 独立专业引擎 | PostgreSQL | Meilisearch | Meilisearch | Qdrant | Neo4j |
| 传统目录检索 | PostgreSQL | PostgreSQL 或 Meilisearch | 可选 | 关闭 | 关闭 |

宿主可按库保存逻辑绑定，如 `metadata → meili-main`、`vector → pg-main`，解析为实例后通过 Option 传入。业务代码仅依赖能力。已有 [VectorStore](vectorstore/vectorstore.go) 支持 filter、keyword、vector、hybrid 模式，应优先适配。只有知识级分页、统计等现有接口缺失的部分才补充小接口。写入、更新、按范围删除和重建能力与查询能力一起评审。

### 7.2 一次跨库查询如何执行

1. 宿主解析用户可见库集合，与请求指定库取交集。每库分别解析字段、模型和索引绑定。
2. Retriever 按能力生成查询计划。同一引擎支持完整条件时，优先原生过滤和混合检索。不同引擎之间只传递有明确上限的小候选 ID 集合。大候选集需要在目标索引同步可过滤字段，或选择能在同一后端完成的路径。
3. 在并发和超时预算内执行各库的元数据、词法、向量、图谱和可选时间轴召回。已启用原生混合检索的通道避免重复计分。
4. 通过 KnowStore 批量回读候选，复核权限、删除、启停、分块 ID和字段条件。过滤后的候选不足时在预算内补取。失效索引不能使旧文档重新可见。
5. 库内和跨库优先按排名融合，例如 RRF，保留来源并去重。按需统一重排，避免直接比较不同模型的原始分数。返回可引用的知识、分块、页码或时间位置。

业务要求严格过滤而后端无法表达时，拒绝该计划。一般召回通道失败是否允许部分返回应显式配置，并在结果中标识。权限检查失败时不返回相关内容。

### 7.3 引擎切换

以 PostgreSQL 切换到 Meilisearch 为例，先配置本库可搜索、可过滤、可排序的字段和向量维度。分别为知识和分块建立索引，从 KnowStore 批量回填并追赶增量更新和删除。模型、维度及输入指纹一致且向量可导出时允许复用。

切换前对比记录数、缺失 ID、过滤结果、引用定位、召回率和延迟。新索引追平后切换该库的逻辑绑定，保留旧索引供回滚。回滚前确认旧目标也已追平。观察期结束再清理。字段设置变动需要重建时复用同一流程。

## 8. WithWorker 与入库生命周期

### 8.1 执行方式

[worker.Worker](worker/worker.go) 只提供 `Enqueue(ctx, task)`。宿主使用 `knowledge.WithWorker(w)` 注入提交端，从 `kb.Worker()` 取回。没有注入时返回 nil。宿主注册 `kb.HandleTask` 并管理消费进程。

| 适配器 | 提交端 | 消费端 |
|---|---|---|
| [Asynq](worker/asynq/asynq.go) | `New(client, opts...)` 返回提交端，投递成功返回任务 ID | 将 `NewHandler(handle)` 按所需的 `TaskName`、`SourceTaskName`、`CleanupTaskName`、`MaintainTaskName`、`AuditTaskName` 和 `RestoreTaskName` 注册到 Asynq ServeMux |
| [Hatchet](worker/hatchet/hatchet.go) | `New(client)` 返回提交端，投递成功返回运行 ID | 按需调用 `NewTask`、`NewSourceTask`、`NewCleanupTask`、`NewMaintainTask`、`NewAuditTask` 和 `NewRestoreTask`，交给 Hatchet Worker |

`source.ingest` 包含作用域、来源标识及 JSON 字符串形式的输入。`item.ingest` 仅包含租户 ID、库 ID、知识 ID 和操作类型。三个 ID 在队列中以十进制字符串表示，避免 JSON 中转损失精度。租户 ID 的取值由宿主决定。任务必须明确携带租户，库 ID 和知识 ID 必须为正。适配器在提交和消费时都校验消息。消费函数仍需按授权范围读取知识并核对归属。

宿主注册 `kb.HandleTask` 或自己的 `worker.Handler`，负责消费进程启停和客户端关闭。并发、超时和重试使用后端配置。投递成功表示后端已受理，消费失败由处理函数返回错误。无效消息按不可重试处理。来源任务禁用自动重试，单件任务沿用后端重试配置。参见[提交和消费示例](../docs/mkdocs/zh/knowledge/index.md#知识处理任务)。

**FAQ 和 Wiki 自动维护。** 由库级 `Processing` 开关和实例选项共同启用，复用现有表、解析器、原件接口和 Worker。详见[接入配置](../docs/mkdocs/zh/knowledge/management.md#自动生成和跨文档维护)。

1. Source 交付原件。Knowledge 在保存原始分块前调用模型回调，按块保存问答、主题和事实。生成结果以普通条目走已有解析和索引流程，跳过再次提取。
2. 一次来源或单件任务完成后，Knowledge 按库读取当前有效的提取结果。按问法、主题和别名合并，必要时由宿主从同类候选中消歧。输入未变且结果正常时跳过重写。显式批量模式由宿主投递 `worker.Maintain`，没有子任务队列。
3. 单件删除在清理前重新合并。限定范围检索按原始块 ID 复查证据，避免后台更新前召回失效答案。停用或重写资料后也可手动投递维护。生成内容保留来源，人工和锁定结果受保护。
4. `worker.Audit` 仅读取和报告。开启历史记录时，`worker.Restore` 接受条目 ID 和已保留的原件键，验证证据后恢复并锁定。宿主负责原件保留、模型、跨实例互斥和任务调度。

### 8.2 任务粒度

**通过校验的一次 `Add` 只调用一次 `Enqueue`。** 来源可交付零份、一份或多份 `Material`，Knowledge 在同一任务中逐份处理。例如飞书正文和两份附件对应一个任务、三次单件处理。200 页的 PDF 对应一个任务、一次单件处理。

[`BuiltinKnowledge`](ingest.go) 提供以下两个方法。保留 [`Knowledge`](knowledge.go) 的检索接口和现有 `worker.Worker` 契约。

```go
func (kb *BuiltinKnowledge) Add(ctx context.Context, scope store.Scope, key string, input any) (string, error)
func (kb *BuiltinKnowledge) HandleTask(ctx context.Context, task worker.Task) error
```

```text
提交端   kb.Add → Worker.Enqueue → 任务 ID
消费端   队列适配器 → kb.HandleTask → kb.dispatchSource → Handler.Read
每份资料 Handler.Read → yield → Knowledge 回调 → 单件处理 → 返回 Read
```

**提交。** `kb.Add` 校验 Worker、库范围、来源绑定和输入类型，编码本次参数并调用 `Worker.Enqueue`。提交成功返回后端任务 ID。未配置 Worker、参数无法传输或投递失败时返回错误。提交路径不调用 `source.Handler[T].Read`，不创建知识，也不在本地执行入库。

**消费。** 适配器使用 `kb.HandleTask` 作为现有 `worker.Handler` 回调。Knowledge 解码输入，复用 [DispatchSource 的分发逻辑](dispatch.go)。校验作用域时读取的知识库配置只在 Knowledge 内部使用。每份资料交付后，Knowledge 依次创建条目、打开原件、解析、分块、保存和索引。

对于配置了 `wiki.Schema()` 的 Wiki 库，Knowledge 使用完整布局计算目录和出链，提交分块前通过 `PatchMetadata` 写入。元数据和分块分别提交，宿主展示页面列表时应筛选已启用且就绪的条目。重新解析会按原条目 ID 重算出链，已就绪条目重建索引时直接使用持久化的元数据。

回调返回后，来源处理器才继续交付下一份。消费端可以单独构造实例，无需再注入任务提交端。

| 入口 | 消息内容 | 消费端行为 |
|---|---|---|
| `Add` 提交 `source.ingest` | `Scope`、来源标识、编码后的输入 | 一次分发，逐份创建和处理知识 |
| `item.ingest` | `Scope`、`ItemID` | 读取已创建的知识，直接复用单件处理逻辑 |

`item.ingest` 用于调用方明确指定已有知识的场景。正常添加不会再投递它。现有单件消息仍要求正数 ID，来源消息不含 `ItemID`。两个适配器按任务类型处理消息，不解析具体来源的参数。参见[异步输入约束](SOURCE_DESIGN.md#32-执行与恢复)。

### 8.3 单件入库

1. **创建或读取知识。** 首次添加由 Knowledge 调用 `Store.CreateItem`，保存原件引用和已选解析器标识，复用回调收到的解析器。按 ID 处理时仅调用 `Store.GetItem`，核对作用域并按已保存的标识查找解析器。解析器缺失则返回错误。
2. **解析。** Knowledge 按 URI 打开原件，组装 [`extractor.Input`](extractor/extractor.go)，调用 `parser.Parse` 并关闭读流。来源的上传流和下载流不传给解析器。
3. **分块。** Knowledge 将布局交给分块逻辑，保留页码和块定位，默认每个非空布局块生成一个分块。分块器无需知道队列、来源或存储后端。
4. **提交。** Knowledge 调用 `Store.ReplaceChunks` 提交分块和产物地址，再使用返回的分块 ID 生成向量并更新配置的向量索引。读取来源、解析和模型调用均在数据库事务外完成。

部署前执行[解析器标识迁移](SOURCE_DESIGN.md#31-保存解析选择)。`WithOriginalOpener` 返回 `extractor.Input`，应按作用域核验访问权限。有 `SaveAsset` 时，Knowledge 另存 `layout.json` 并记录 `artifacts["layout"]`，解析器保存的资源按 `artifacts["asset:"+name]` 记录。`WithChunker` 指定实例默认策略，`ParserBinding.Chunker` 可单独覆盖。`WithVectorStore` 启用提交后的向量写入，沿用 `WithEmbedder` 或远端向量化。宿主负责隔离各作用域的向量检索和清理已失效的索引。

[Auto](chunking/auto.go) 根据标题层级组织布局，合并同节中无独立元数据的相邻短段，保留原文页码和块 ID。章节路径单独保存，用于构造向量输入。单块文本按内容识别 JSON、Markdown 和编号章节。连续标题缺少正文时保留原文，长文本按递归规则拆分。

[Table](chunking/table.go) 按完整行和合并区域分块，重复表头，续表可通过 `ContinuedFrom` 继承表头。[Audio 和 Video](chunking/media.go) 消费解析器提供的毫秒时间区间。音频按类型和时间窗口聚合，视频按场景融合语音、声音事件及关键帧描述，场景之外的片段按窗口聚合。`Auto` 按布局选择这些规则，`ParentChild` 保留表格块和带时间定位的块。参见[注册和布局示例](../docs/mkdocs/zh/knowledge/source.md#表格音频和视频分块)。

[ParentChild](chunking/parent.go) 在一个任务内生成父子分块。只有拆成多块时，才额外保存父块。向量和全文检索只召回子块与独立块。检索实例配置 `WithSearchScope(scope)` 和 `WithKnowStore(db)` 后，按宿主授权范围过滤，批量回读可见分块，按知识 ID 和父块序号合并同一父块的命中。保留首个命中子块的 ID 和定位，`context_chunk_id` 指向返回正文。父块不可见时使用可见子块，子块不可见时丢弃该命中。未配置范围时直接返回检索器结果。

[`retriever.Scoped`](retriever/scoped.go) 负责限定检索范围和回读原文。启用 `WithHybridSearch` 后，有文本的混合查询按分块 ID 融合向量、全文和可选图谱结果，先合并父块，再统一重排并截取结果。附加筛选时，向量请求保留筛选，三路候选统一用 GetChunks 和 GetItems 回查当前可见内容和元数据，在融合前取交集。全文和图谱各自最多扩大候选窗口三次，每次翻倍，达到上限后允许少于请求条数。`retriever.SearchModeGraph` 单独召回图谱证据，复用筛选、父块合并和重排。其他查询保持检索器原有顺序，返回后再合并父块。索引缺少父块 ID 时，内置存储通过 `GetChunkParents` 批量查询。其他存储可按序号查找父块 ID，再用 `GetChunks` 校验可见性。

[`extractor/relations`](extractor/relations) 负责从原文提取关系。分块提交时一并保存重试所需的关系数组，兼容读取原有 JSON 字符串。[`internal/evidence`](internal/evidence) 按授权范围和有向三元组生成稳定的关系节点。实体与关系分别检索，共用查询向量。来源分块通过 `SUPPORTS` 连接到关系或解析器提供的同 ID 节点。来源节点不单独生成向量。混合检索回查可见分块，保留页码、时间或代码位置。

解析器图谱分片随分块提交，收齐同一知识的所有分片后才写节点、边和种子索引。提交失败不会写图。图索引失败后，单件任务复用已提交的数据和原分块 ID 重试。

知识库、知识和分块共用 `store.StatusEnabled` 和 `store.StatusDisabled`。知识的 `ProcessStatus` 使用 `store.ProcessStatusPending`、`store.ProcessStatusReady` 和 `store.ProcessStatusFailed`。新知识默认启用且待处理。启停和 `UpdateItem` 都保留原处理状态。Knowledge 层决定是否需要重新处理。若更新原件后不能继续检索原分块，应先调用 `SetItemProcessStatus` 设为 `pending`。

上下文仍有效且提交前处理失败时调用 `SetItemProcessStatus` 设为 `failed`，重试时可设为 `pending`。两种状态下都无法检索该知识。只有 `ReplaceChunks` 能在同一事务中写入新分块、产物地址并设置 `ready`。

任务进度、错误和重试由队列后端管理。知识的 `ready` 表示分块已提交，外部索引仍可能在更新。外部索引与 S3 不参与 PG 事务，索引同步失败时，`item.ingest` 读取当前分块重试，沿用分块 ID。需要重新解析已就绪的知识时先显式设为 `pending`。

### 8.4 增量、重试和删除

| 变更 | 最小处理范围 |
|---|---|
| 原件、内容类型、解析器或影响解析的配置改变 | 重跑解析及受影响的下游阶段 |
| 分块策略改变 | 复用可用布局，重新分块并撤销失效分块 |
| 标题、章节、定位或向量输入改变 | 根据实际送入模型的文本和模型版本计算指纹，更新受影响的向量 |
| 仅元数据改变 | `PatchMetadata` 保留处理状态和分块。Knowledge 层负责同步检索副本，根据实际向量输入决定是否重算向量 |
| 图谱 Schema 或抽取模型改变 | 重算图谱贡献及相关实体、关系向量 |
| 禁用后重新启用 | 校验目标索引是否存在并补齐，不能仅凭旧指纹跳过 |
| 切换索引后端 | 从权威数据回填新目标，同步增量变更 |

**投递和重试**

整次添加是追加操作，自动重放可能重复创建知识。首版默认关闭来源任务的整批自动重试，保留已有单件任务的重试配置。发生中断时，已提交的知识保留，未读取的资料不会自动续传。详见[失败边界](SOURCE_DESIGN.md#33-批量结果与失败边界)。

**删除**

`DeleteItem` 和 `DeleteKnowledge` 先提交逻辑删除，再通过现有 Worker 投递 `worker.Cleanup`。单条任务只处理已删除的知识，整库任务只处理已删除的库。消费者通过 `store.Cleaner` 逐条清理。按租户、库和条目删除向量，按分块撤回图谱证据，再由宿主释放解析产物。成功后在一个事务内删除该条记录和分块，全文索引随分块删除。外部清理失败保留当前条目和分块，重试复用已提交的图谱信息。原件不参与清理。

**共享图谱证据**

实体和关系可由多条分块共同支持。按贡献标识更新证据，撤回单一来源后重算聚合。共享向量要么按贡献存储，要么以剩余证据重建，不能因删除最后写入者就丢掉其他有效来源。

## 9. WithHooks 扩展点

通过 [WithHooks](hooks.go) 按实例注册，同一阶段按注册顺序同步执行。内容处理类 Hook 接收有明确作用域的输入并返回处理结果。通知类 Hook 只观察已发生的事件。两类失败语义分开。

| 扩展点 | 用途 | 失败处理 |
|---|---|---|
| `BeforeIngest`、`BeforeParse` | 业务校验、补充解析参数 | 可中止，记录阶段和原因 |
| `AfterParse`、`BeforeChunk`、`AfterChunk` | 版面修正、脱敏、上下文增强 | 中止时保留原分块。修改后的内容参与当前的抽取和索引。增量指纹见 [TODO](todo.md) |
| `BeforeIndex` | 补充可索引业务字段 | 校验字段类型，不得修改租户和资源归属 |
| `AfterIndex`、`AfterIngest` | 写入索引和替换分块后的状态通知 | 通知失败单独记录和重试，避免重复执行 OCR |
| `BeforeSearch`、`AfterSearch` | 附加限制、结果格式化和引用展示 | 不得放宽授权范围、移除强制条件或注入未授权内容 |
| `OnProgress`、`OnError` | 进度、计量、日志和告警 | 不覆盖原始错误，避免递归触发错误通知 |

每份资料创建或读取后执行 `BeforeIngest`。首次处理按解析、分块、索引字段补充、提交、索引写入的顺序执行。仅配置索引时调用 `BeforeIndex` 和 `AfterIndex`。单件重试已就绪的知识时复用持久化的分块和补充字段，跳过解析、分块及字段补充。所有配置的索引成功后通知 `AfterIndex`，单件完成后通知 `AfterIngest`。通知失败会记录并报告给 `OnError`，上下文有效时只对失败的通知重试一次。

`BeforeSearch` 返回的条件与原条件取交集。`AfterSearch` 逐条格式化已选中的正文，保留来源、分数和顺序。进度与错误通知不携带队列输入。

任务重试可能重复触发 Hook。事件携带任务、阶段、知识 ID 和尝试次数，外部副作用按业务键去重。跨任务并发时，宿主自行保证回调线程安全。处理类 Hook 必须在实际执行进程注册。索引一致性、权限和必要清理是框架契约，不能依赖可选 Hook 才生效。

## 10. 模块组织与依赖

下列是职责地图。标记“拟新增”的目录可在出现明确接口边界时再创建，已有模块优先扩展。

| 位置 | 职责 |
|---|---|
| `knowledge/` | 实例、Options、现有 Search 契约和实例级 Hooks |
| [store](store/) | 领域模型及业务读写契约 |
| [store/model](store/model/) | 各关系型存储适配器共用的 GORM 模型与 JSON 序列化 |
| [store/postgres](store/postgres/) | PostgreSQL 读写、索引和迁移脚本 |
| `artifactstore` | 拟新增知识文件访问契约。评估复用已有 [S3 模块](../artifact/s3)，避免把会话身份强加给知识 |
| `metadata`、[searchfilter](searchfilter/) | 拟新增字段定义和验证逻辑，复用现有条件树 |
| [source](source/) | 提供来源处理器与统一资料契约。实例注册和分发入口归 `knowledge` |
| [worker](worker/worker.go) | 任务提交接口与消费函数类型。Asynq、Hatchet 适配器各自独立。单件处理留在 `knowledge` 包内 |
| [extractor](extractor/)、[document](document/)、[chunking](chunking/)、[embedder](embedder/) | 内容提取、结构化结果、分块、向量生成 |
| [vectorstore](vectorstore/)、[graphstore](graphstore/) | 复用现有后端，按需增加元数据与全文能力适配 |
| [retriever](retriever/)、[query](query/)、[reranker](reranker/) | 查询增强、检索计划、结果融合与重排 |

根模块维持已有 Go 版本和依赖边界。外部驱动、GORM、Redis、重型解析器、可选搜索服务归各自适配模块。根包定义组装入口，下层通过消费端所需的小接口交互，避免反向导入根包形成循环。接入新模块前单独评审公开符号、错误、零值和资源所有权。

## 11. 迁移顺序与回滚

| 阶段 | 主要工作 | 完成标志 |
|---|---|---|
| 1. 领域与存储 | 确定共享结构与读写契约，完成 PostgreSQL 三张核心表、GORM 读写和知识元数据过滤 | 从空库验证建库、作用域隔离、字段定义校验、分块全量替换与回滚、软删除和组合查询 |
| 2. Source 接入 | 注册来源处理器和解析器，统一资料格式，逐份指定并保存解析方式 | 混合目录与自定义来源可共用接入流程，解析选择可回读，代码检索和图谱共用仓库解析结果 |
| 3. 解析与产物 | 解析契约、分块、布局归一化、S3 产物管理和引用定位 | 文档可从布局重建分块，引用能定位到原文 |
| 4. 执行与扩展 | 接通来源读取和单件入库，验证 Asynq 和 Hatchet | 重复、乱序、宕机、终态写入和清理失败均可恢复 |
| 5. PG 检索 | 接入动态过滤、全文、向量、图谱、时间轴及混合召回 | 对照样本核验过滤、排名、完整引用和性能 |
| 6. 宿主接入 | API、Agent、工作流统一经 SDK 访问知识数据 | 宿主通过接口操作，业务层不依赖存储实现 |
| 7. 可选引擎 | 按实际需要接入 Meilisearch 等，验证同引擎复用和跨引擎过滤 | 按库灰度切换，验证回滚和索引修复 |

**上线顺序**

先在独立环境从空库验证表结构、索引和查询，再进行容量测试、备份恢复演练及小范围上线。每个适配模块负责自身的数据库结构变更。

**回滚条件**

出现权限结果不一致、引用丢失、任务无法追平或性能超出约定预算时暂停上线。停止新任务提交，排空或隔离在途任务，核对版本与增量后恢复上一个可用版本及绑定。

## 12. 验收与待决事项

### 12.1 必测回归

| 场景 | 验收结果 |
|---|---|
| 用户编辑正文时仍有旧任务在运行 | 消费方核对输入并丢弃过时结果，Store 只接受完整分块集合 |
| 启用 → 禁用 → 再启用 | 禁用期间不可见，重新启用后可实际命中，不能只检查 ready 标记 |
| 只更新向量输入或过滤字段 | 新文本参与检索，新过滤值立即生效，旧值不再命中 |
| 两个分块支持同一图谱关系，再删除一个 | 剩余证据和向量仍可检索，来源正确 |
| 默认限制与用户条件冲突，组合年度区间及多选 | 无条件被覆盖，权限只收紧，过滤结果与基准 SQL 一致 |
| 来源扫描中断、队列重复投递、S3 部分成功 | 不误删、避免重复替换，失败任务和孤立对象可恢复处理 |
| 工作流和 API 写入相同内容 | 字段校验、索引、状态、删除清理语义一致 |
| 复用同一后端与共享连接池 | 同一索引只写一次，关闭单个知识库不影响其他实例 |

### 12.2 容量与性能验证

先取脱敏样本，覆盖长短文档、扫描件、表格、图像和高频字段，测算布局压缩率、单件分块数、索引大小和重建峰值。逐级扩到 140 万件、750 万页。以每件 50 个字段、5～10 个组合条件和 50 并发作为建议压测工况，按真实负载修订。

分别测量纯过滤、全文、向量、混合检索、分面和深分页。覆盖极少命中、大比例命中、零命中、跨库、并发入库与重建。记录 P50/P95/P99、吞吐、召回率、CPU、内存、磁盘、WAL、队列积压及恢复时间。用执行计划检查扫描行数和索引使用。此前讨论的纯元数据过滤 P95 100 ms 仅为候选目标，需先固定硬件、缓存状态、查询集、返回条数及是否包含总数统计。

### 12.3 实施前需确认

1. 实例级 Hook 与单次调用回调的执行顺序。
2. 确认消费方如何对同一条知识的任务排序、去重，并在外部索引写入失败时补齐数据。
3. 布局默认保留到块、行还是字级，超大文件拆分阈值、原始解析响应保留期限与对象回收窗口。
4. 跨库字段类型冲突、多值比较、缺失值和部分检索失败的默认策略，以及具体后端的支持矩阵。
5. 在真实样本上确定是否需要类型化索引表、物理分区或外部搜索引擎。
