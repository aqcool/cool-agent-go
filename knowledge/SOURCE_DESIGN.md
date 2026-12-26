# 第一阶段设计 · 从 Knowledge 剥离 Source

**待评审**　[返回知识库重构设计](DESIGN.md#3-先剥离-source再迁移入库流程) · [调用示例](#1-调用方怎么看) · [接口草案](#2-接口草案) · [同步规则](#3-什么情况下可以删除旧数据) · [旧接口](#4-旧调用方如何过渡)

第一阶段把外部内容的读取与同步交给独立的 Importer。普通上传、手工编辑、检索都不需要创建 Source。需要从目录、仓库或 URL 拉取内容时，调用方创建一个 `importer.Importer`，把已经配置好的知识库作为写入目标。

下文的 Go 片段只描述签名和调用关系。除明确标明沿用的接口外，均为提案。第一阶段沿用现有文档和向量写入能力，不要求先接入 PostgreSQL、S3、Asynq 或新资产表。

## 1. 调用方怎么看

### 1.1 只使用知识库

```go
kb := knowledge.New(
    knowledge.WithVectorStore(vs),
    knowledge.WithEmbedder(emb),
)
result, err := kb.Search(ctx, req)
```

继续使用现有 [Knowledge](knowledge.go) 的 `Search`。Agent、自定义检索器以及只实现检索的第三方知识库无需适配导入接口。后续 MindCore 上传单件直接调用总设计中的 `CreateItem` 和 `IndexItem`，无需把上传请求包装成 `source.Source`。

### 1.2 偶尔导入一个目录

```go
imp := importer.New(kb)
src := dir.New([]string{"/data/manuals"})
report, err := imp.Import(ctx, "manuals", src)
```

`"manuals"` 是宿主为这个来源分配的稳定 ID。以后导入同一目录沿用这个 ID。新增和变更的文档写入当前库，未出现的历史文档保留。调用结束后，`kb` 不保留 `src`，`imp` 也不保存来源列表。

### 1.3 定期同步一个受管来源

```go
// catalog 是实现下文 source.Scanner 契约的来源。
report, err := imp.Sync(ctx, "catalog-01", catalog)
```

一次 `Sync` 完成一轮扫描和对账。宿主决定何时再调用，也可以在后续阶段交给 Worker 调度。选择另一个知识库时，对相应的 `kb` 创建 Importer。不同库可以使用相同来源 ID。

| 场景 | 调用 | 如果本轮没有读到昨天的 B 文件 |
|---|---|---|
| 上传单件、编辑 Wiki | 资产写入接口，后续阶段提供 | 不涉及 B |
| 追加或更新一批资料 | `Import` | 保留 B |
| 按来源镜像完整目录 | `Sync` | 只有确认整轮成功且范围一致，才移除该来源下的 B |
| 停止定时同步 | 宿主取消调度 | 保留已入库内容 |

## 2. 接口草案

### 2.1 Source 只负责读

保留 [source.Source](source/source.go) 四个方法。新增可选 `source.Scanner`，供可以保证完整枚举的来源实现。

```go
// package source
type Source interface {
    ReadDocuments(ctx context.Context) ([]*document.Document, error)
    Name() string
    Type() string
    GetMetadata() map[string]any
}

type Scanner interface {
    Source
    ScanDocuments(ctx context.Context, yield func([]*document.Document) error) error
}
```

- `ReadDocuments` 保留原有行为。现有文件、目录、仓库、URL 和自动识别来源可以直接传入 `Import`。
- `ScanDocuments` 每次按顺序回调一批文档，等待 `yield` 返回后再读下一批。回调报错或上下文取消时立即停止并返回错误。返回后不得继续调用 `yield`。消费方需要跨批保留内容时自行复制。
- 仅当约定范围内的全部目录、文件和分页均成功读取，才允许返回 `nil`。跳过了应读取的文件、分页中断、读取权限丢失或无法确认快照完整时，必须返回错误。来源负责关闭自己打开的文件和响应体。
- `Import` 优先使用 `ScanDocuments`，否则调用一次 `ReadDocuments` 后分批写入。后一种方式仍会把全部读取结果放进内存。`Sync` 的参数在编译期要求 `Scanner`，禁止仅凭 `ReadDocuments` 返回成功就启用删除。

[当前目录读取器](source/dir/dir_source.go) 会在某个目录或文件读取失败后记录警告并继续。迁移时优先给目录来源增加严格扫描路径，复用已有枚举和解析逻辑，保持旧读取方法的容错行为。简单地把旧方法结果分批回调无法满足完整性要求。

### 2.2 Importer 负责一次导入或同步

```go
// package importer
func New(target Target) *Importer

func (i *Importer) Import(ctx context.Context, sourceID string, src source.Source) (Report, error)
func (i *Importer) Sync(ctx context.Context, sourceID string, src source.Scanner) (Report, error)

type Report struct {
    Read      int64
    Written   int64
    Unchanged int64
    Removed   int64
}
```

这里只需要一个构造参数。`target` 绑定一个已授权的知识库，`sourceID` 每次显式传入。调用方负责提供来源实例及访问凭据。Importer 负责选择读取方式、校验文档、按批交付、决定能否结束对账、汇总结果。`New` 只绑定目标。`Import` 和 `Sync` 在读取前检查空目标、空来源和空白 ID，校验失败返回参数错误。

统计单位是 [document.Document](document/document.go)。一份 PDF 如果已经分成 20 块，`Read` 记 20，保留其页码、URI、块号等元数据，避免再切一次。原件、资产和切片的转换留到资产入库阶段。

`Read` 统计已收到的文档，`Written` 统计实际新增或更新，`Unchanged` 统计内容和索引相关元数据均未变化的文档，`Removed` 统计已确认移除的旧文档。成功时 `Read = Written + Unchanged`。失败也返回已确认的计数和可追溯的错误，调用方以 `err` 判断本轮是否完成。

### 2.3 Knowledge 只向导入方提供批量写入能力

在消费侧 `knowledge/importer` 定义下面两个小接口。`*knowledge.BuiltinKnowledge` 实现 `Target`，现有 `knowledge.Knowledge` 保持不变。

```go
// package importer
type Mode uint8

const (
    Upsert Mode = iota
    Mirror
)

type Target interface {
    BeginImport(ctx context.Context, sourceID string, mode Mode) (Session, error)
}

type Session interface {
    Write(ctx context.Context, docs []*document.Document) (BatchResult, error)
    Finish(ctx context.Context) (removed int64, err error)
    Close() error
}

type BatchResult struct {
    Written   int64
    Unchanged int64
}
```

```go
// package knowledge
func (kb *BuiltinKnowledge) BeginImport(
    ctx context.Context, sourceID string, mode importer.Mode,
) (importer.Session, error)
```

| 调用 | 谁调用、何时调用 | 写入端的保证 |
|---|---|---|
| `BeginImport` | Importer 在读取前调用一次 | 校验库范围、写入能力和模式。`Upsert` 是安全的零值，未知模式拒绝。`Mirror` 需要能按来源枚举、隔离写入和精确删除。打开时记录该来源是否已有数据 |
| `Write` | 每收到一批调用一次 | 复用现有向量生成和批量写入，返回本批已确认的结果。即使跳过未变文档，也要记录它本轮已出现 |
| `Finish` | 完整读取且每批成功后调用一次 | `Upsert` 永不清理缺失项。`Mirror` 在已有数据而本轮为空时拒绝清理，其余情况仅移除本轮作用域内确认失效的记录。清理部分失败时返回已删除数量及错误 |
| `Close` | 成功打开后，所有退出路径均调用 | 释放本轮锁和临时状态，不触发删除，不关闭共用连接。保留原始错误及关闭错误 |

Session 表示一次调用的工作范围。每批可以独立提交，扫描期间不持有跨全程的数据库事务。失败时已写入的批次可能可见，重试依靠稳定标识去重。`Finish` 只有在未取消且尚未结束的会话中有效。`Write` 失败后该轮禁止再执行清理。

```text
宿主 ── 提供 Source ──→ importer.Importer ── BeginImport / Write / Finish ──→ kb
                           │                                                │
                           └─ 只调用读取接口                                 └─ 复用写入流程
```

包依赖保持单向。`knowledge` 引用 `knowledge/importer` 的契约，`importer` 只依赖 `source`、`document` 等下层包，不导入父包。写入方法不接收 `source.Source`。老入口仍可在父包委托 Importer，也不会产生循环导入。

## 3. 什么情况下可以删除旧数据

### 3.1 身份和变更

| 标识 | 由谁提供 | 用途 |
|---|---|---|
| 租户、知识库 | 宿主授权后绑定目标实例 | 限制读、写和清理范围。第一阶段独占的向量集合也可以提供物理隔离 |
| `sourceID` | 宿主分配，库内唯一且不复用 | 标识同一份来源配置。`src.Name()` 用于展示，显示名改变不影响归属 |
| `source.MetaURI` | 来源提供 | 标识来源内的原始对象。优先使用稳定业务 URI，避免临时下载地址或随机器变化的路径 |
| `source.MetaChunkIndex` | 来源提供 | 区分同一 URI 下的文档块。未切分的单文档使用 0 |
| 内容和元数据指纹 | 写入端计算 | 判断本轮是否需要更新。正文变化可以重算向量，仅展示属性变化时可单独更新元数据 |

新入口以 **库范围 + 来源 ID + URI + 块号** 定位一条文档。同一位置的新内容覆盖旧内容。两个来源读到相同文件时，各自持有独立记录。`Import` 只更新交付的块，文件从 5 块缩短为 3 块时，末尾两块要等下一次成功的 `Sync` 才移除。只会批量追加的来源不宜承担镜像维护。

Importer 在文档副本上写入来源说明和 `GetMetadata()` 的用户属性，普通属性冲突时以文档为准。保留 `MetaSourceName` 供展示，另用受保护的系统元数据记录来源 ID。写入端从可信上下文覆盖归属字段，不能由文档自报。空文档指针、缺失 URI、非法块号、同一轮重复的文档键都会中止本轮，禁止采用最后一条静默覆盖。

### 3.2 一轮同步的例子

库内有来源 A 的 `a.pdf`、`b.pdf`，来源 B 也有一份 `b.pdf`，另有用户手工上传的 `c.pdf`。这次只同步来源 A。

| 本轮结果 | 允许发生的变化 |
|---|---|
| 只执行 `Import`，读到 `a.pdf` | 更新 A 的 `a.pdf`，两份 `b.pdf` 都保留 |
| `Sync` 完整成功，仅发现 `a.pdf` | 删除 A 的 `b.pdf`，B 的文件和手工上传的文件保持原样 |
| 读完 `a.pdf` 后下一页超时、文件损坏、写入失败或取消 | 保留已经完成的写入，不调用 `Finish`，不清理缺失项 |
| `Sync` 成功返回零条，A 以前有数据 | 第一阶段建议返回空快照保护错误，保留旧记录。清空整个来源要走单独授权的删除操作 |
| 清理期间存储出错 | 返回失败和实际完成数。下一轮重新扫描并对账，已完成删除不重复计数 |

**第一阶段的存储边界**

- 同一库的同一来源，`Import` 和 `Sync` 必须互斥。第一阶段复用实例已有的写入互斥机制，允许先按实例串行。多个进程共写且无法保证单一写入者时，拒绝镜像模式。不能把进程内锁当成跨进程保护。
- 首版向量适配可以按来源读取已有键，本轮每成功处理一条就标记已见，最后只按精确 ID 处理差集。新入口不扫整个共享集合来推断归属，不调用 `DeleteAll`。后端无法可靠隔离来源时，在 `BeginImport` 阶段拒绝相应操作，不能静默降级为追加。
- 流式读取仅限制在途文档量。已有键和去重集合仍可能与来源规模成正比。单馆 140 万件的全量同步，后续由 KnowStore 持久化分批扫描进度和本轮标记，按来源分页清理。第一阶段不承诺百万级对账的内存上限。
- 调整扫描根目录、过滤规则或访问范围属于来源配置变更。宿主需重新确认同步范围，默认分配新 ID，避免把缩小后的范围当成一次真实删除。单纯停用来源无需删除内容。

## 4. 旧调用方如何过渡

先保留 [default.go](default.go) 和 [default_options.go](default_options.go) 的公开签名。把来源列表、按名称查找、旧同步选项和加载进度的适配集中在私有兼容层。新建实例没有配置来源时无需初始化列表。`AddSource` 等旧方法仍可以按需启用该层。

| 现有入口 | 第一阶段处理 | 新调用方 |
|---|---|---|
| `WithSources`、`Sources()` | 保留顺序和返回浅拷贝的语义。新 Importer 不反向注册来源 | 宿主持有配置，每次显式传来源 |
| `Load`、`WithEnableSourceSync` | 旧层继续处理多来源、原有同步开关、空列表和错误语义，复用分批读写。旧来源不强制实现 Scanner | 每个来源单独选择 `Import` 或 `Sync` |
| `AddSource` | 仍然按名称拒绝重复，加载成功后加入旧列表 | 首次 `Import`，无需预注册 |
| `ReloadSource` | 保留按名称查找和旧的同步、替换两种路径。旧的先删再载流程仅限兼容层 | 要保留缺失项用 `Import`，要清理用 `Sync` |
| `RemoveSource` | 旧调用包含按来源名删除文档及移出列表，不能改成单纯取消调度 | 停止调度与删除内容分开，第一阶段不新增批量删除 API |
| `Load(WithRecreate(true))` | 原有行为会清空绑定的整个向量存储。保留在旧路径，只适用于专用集合 | 不提供对应的单来源参数，整库重建单独处理 |
| `LoadOption`、`WithLoadProgressCallback` | 旧层解析私有 `loadConfig`，保持原并发、批大小、统计、进度及出错回调语义 | 第一阶段直接取 `Report`，后续对接 Hooks |
| `ShowDocumentInfo` 与 `MetadataFieldPrefix` | 保留向量元数据查询、字段名称和常量导出 | 查询不要求存在来源列表 |

**兼容范围有两处限制。** 旧的 `Load` 增量清理依赖旧来源的读取语义，无法自动获得严格扫描的保证。保留旧版单独使用时的行为，向新路径迁移前先确认读取完整性。旧版全量加载、按名称删除和全量重建可能影响同集合中的其他记录，迁移期应使用独立集合验证新入口。

旧 [generateDocumentID](default.go) 将名称、URI、正文、块号和来源元数据一起计算进 ID。旧路径保持原算法和元数据格式。新路径不能直接按名称接管旧数据。切换时从原来源导入独立目标，核对文档数量、URI、检索结果及删除范围，再切换读取绑定。回退时切回保留的旧集合。

[代码检索工具](tool/codesearchtool.go) 仍可从旧 `Sources()` 推导仓库说明。新入口由宿主显式传入已有的 `tool.WithCodeSearchRepoInfos`。保留 [GraphSource 与 LoadGraphSource](graph_knowledge_default.go) 的原有入口，原生图数据本阶段不转换为文档。

## 5. 与 WithWorker 的分工

第一阶段 `Import` 和 `Sync` 都在调用方上下文执行，返回时已经拿到本轮结果。Importer 不启动后台轮询，不依赖 Asynq。后续按[总设计第 8 节](DESIGN.md#8-withworker-与入库生命周期)接入异步任务。

```text
调度端 → 已注入的 Worker.Enqueue → 返回任务 ID
消费端 → Handler.Handle → 校验库和来源配置版本 → 恢复 kb 和 Scanner
       → importer.New(kb).Sync(ctx, sourceID, scanner) → 记录报告或重试
```

- **宿主**保存来源配置和凭据，按租户、库、来源 ID 和配置版本恢复读取器。配置已停用或版本过期时阻止旧任务执行。
- **Worker**接手定时触发后的执行、来源间并发、超时、重试和取消。任务只携带标识、版本和追踪信息。文件句柄、来源实例、凭据和回调不进入队列。
- **Importer**决定如何读取、何时完成对账。若后续把一轮扫描拆成多个子任务，投递成功不能视为处理完成，只有所有批次成功且本轮版本仍有效才允许清理。
- **Knowledge**负责写入一致性、模型调用与索引。未来直接上传和来源导入共用入库能力。处理失败由同一次调用返回，Handler 决定是否重试，不能在消费端再次递归投递同一同步任务。

## 6. 实施顺序与验收

1. **锁定旧行为。** 先用 [默认实现测试](default_test.go) 覆盖无来源加载、列表浅拷贝、增删重载、旧 ID、增量清理、批处理部分成功和并发回调。核对 [基础示例](../examples/knowledge/basic/main.go)、[来源示例](../examples/knowledge/sources/) 和 [代码检索测试](tool/codesearchtool_test.go)。
2. **抽取写入。** 把文档写入和嵌入批处理从来源遍历中分开。旧入口通过兼容层复用写入能力。新入口只接收批量文档，检索接口及图谱接口不变。
3. **接入 Importer。** 先验证原有来源可直接 `Import`，再为目录来源提供严格扫描。用可记录调用顺序的测试目标验证成功路径只结束一次，失败路径始终释放资源。
4. **验证删除边界。** 覆盖同名不同 ID、跨库同 ID、同 URI 不同来源、手工上传、空快照、重复键、未变化文档、部分读取、取消、清理中断和重试。验证无能力的后端在首次读取前拒绝镜像同步。
5. **迁移示例再评审弃用时间。** 新调用无需 `WithSources`，旧调用继续编译和运行。第一阶段不删除旧 API、不迁移线上数据、不增加业务表。

建议本轮重点评审三个选择。来源 ID 由宿主分配，`Sync` 要求来源显式实现严格扫描，空快照默认不清空已有内容。三者一起决定了新入口的删除边界。
