# 第二阶段设计 · Source 知识接入与解析分发

**注册、分发、Text、File、Directory、URL、Auto、Repo 和飞书处理器已接入异步入库。** [返回总设计](DESIGN.md#32-第二阶段-source-接入与分发) · [现有存储契约](store/store.go) · [现有解析接口](extractor/extractor.go)

**执行流程**　Knowledge 在调用端提交任务，在消费端调用已注册的 Source。Source 只负责读取、选择解析器和逐份交付。一次添加只入队一次，详见[调用关系与粒度](DESIGN.md#82-任务粒度)。

## 1. 调用方式

当前可用的 [注册与分发入口](dispatch.go) 包括 `WithSourceHandlers`、`WithParsers` 和 `DispatchSource`。调用方按 [Handler 与 Material 契约](source/handler.go) 实现处理器。示例见[文档源配置](../docs/mkdocs/zh/knowledge/source.md#按实例注册与分发)。新能力放在具体实例上，保留 [knowledge.Knowledge](knowledge.go) 的检索契约。

已提供 [Text](#25-text-粘贴文本)、[File](#26-file-上传与已有原件)、[Directory](#directory-目录扫描)、[URL](#29-url-处理器)、[Auto 和 Repo](#auto-和-repo) 以及[飞书](#210-飞书处理器)处理器，宿主注入[原件保存和解析选择回调](source/original.go)。使用方式见[组装示例](#27-组装示例)。[`WithWorker`](DESIGN.md#81-执行方式) 已支持显式提交任务。[`Add`](ingest.go) 提交 `source.ingest`，消费端使用 `kb.HandleTask`。

### 1.1 实例创建时注册能力

下例展示多来源组装方式。`feishuHandler` 的接口见[飞书处理器](#210-飞书处理器)。

```go
kb := knowledge.New(
    knowledge.WithKnowStore(db),
    knowledge.WithWorker(submitter),
    knowledge.WithOriginalOpener(openOriginal),

    knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "text-v1", Parser: textParser},
        {Key: "markdown-v1", Parser: markdownParser},
        {Key: "office-v1", Parser: officeParser},
        {Key: "ocr-v1", Parser: ocrParser},
    }),

    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("paste", pasteHandler),
        knowledge.BindSource("upload", uploadHandler),
        knowledge.BindSource("web", webHandler),
        knowledge.BindSource("folder", folderHandler),
        knowledge.BindSource("feishu", feishuHandler),
    }),
)
```

`WithSourceHandlers` 和 `WithParsers` 创建选项时浅拷贝切片。空切片不改变注册表。多次传入选项会按顺序合并，批内和跨批重复标识均报错。单项选项 `WithSourceHandler` 和 `WithParser` 仍可使用。

调用 `parsers, err := kb.ListParsers()` 可查询当前实例注册的解析器。每项包含注册标识 `Key` 和解析器声明的扩展名 `Formats`，空列表表示未声明。结果按标识排序，修改结果不会影响实例。注册有误时返回错误，不返回部分列表。显示名称和租户可用范围由宿主决定。

来源标识回答“这次怎样取得资料”，解析器标识回答“这份原件怎样解析”。两个注册表都属于本次创建的实例。宿主通过处理器构造参数提供来源客户端、保存原件的能力和解析选择规则。实例创建时无需指定要导入哪个目录、网址或文档。

### 1.2 每次添加知识时选择来源

`Add` 与 `DispatchSource` 使用同一来源标识和输入类型。调用方无需先创建知识记录。

```go
taskID, err := kb.Add(ctx, scope, "feishu", feishu.Input{FolderToken: folderToken})
```

返回的是后端受理的任务 ID。调用方不等待来源读取或解析。

以下是当前已实现的底层分发调用。`HandleTask` 在来源任务中调用它，库提供的回调逐份创建并处理知识。

```go
err := kb.DispatchSource(ctx, scope, "feishu", feishu.Input{FolderToken: folderToken},
    func(m source.Material, parser extractor.Parser) error {
        fmt.Println(m.Item.Title, m.Parser)
        return nil
    })
```

`DispatchSource` 核对来源、输入类型和库范围，逐份查找处理器指定的解析器并同步交给回调。它不执行解析、写库或投递。处理器负责确认原件可访问及格式适用。直接调用这个底层接口仍在当前上下文中读取资料。

| 接入方式 | 本次输入示例 | 交付单位 |
|---|---|---|
| 粘贴文本 | 标题、正文、文本格式 | 一段正文一份，可按纯文本或 Markdown 处理 |
| 上传文件 | 已上传的原件引用或临时文件流 | 每个文件一份 |
| [URL 抓取](#29-url-处理器) | 单个网页或下载地址、可选标题和元数据 | 每次一份网页或文件快照 |
| 扫描目录 | 根目录、包含规则 | 每个匹配文件一份 |
| 自动识别 | 有序字符串列表、可选的授权文件系统 | 每段文本、每个网页及每个匹配文件一份 |
| 代码仓库 | 本地目录或 Git 地址、版本、子目录、过滤规则 | 每个匹配文件一份 |
| 外部数据源批量导入 | 授权的连接引用、查询范围、字段映射 | 按映射逐份输出，允许一条记录带多个附件 |
| [飞书](#210-飞书处理器) | 新版文档 ID 或云盘文件夹 token | 正文、独立附件和云盘文件逐份交付 |

新增 Notion 时，适配包定义自己的输入类型和处理器，向该实例的来源切片追加 `knowledge.BindSource("notion", notionHandler)`。若能输出已有解析器支持的格式，核心分发和 Worker 无需修改。新格式也可独立注册解析器，多个来源可共用它。

## 2. 统一交付契约

```go
// package source
type Material struct {
    Item   store.NewItem
    Parser string
}

type Handler[T any] interface {
    Read(ctx context.Context, scope store.Scope, input T,
        yield func(Material) error) error
}
```

- **资料粒度**　一次交付对应一条待创建的知识。一份二十页的 PDF 仍计一份，页和分块在解析阶段产生。
- **知识字段**　复用 [store.NewItem](store/knowledge_item.go) 的标题、内容类型、原件 URI、内容哈希和动态元数据。作用域由宿主根据授权传入，来源数据无法改变租户或目标库。
- **原件**　已有持久 URI 时校验访问范围后复用。临时流、粘贴内容和抓取结果先通过宿主的原件服务保存，得到 Worker 可重新读取的地址。网页链接可作为出处，临时签名链接不能充当持久原件。原件由宿主管理，解析产物另存。
- **交付顺序**　处理器按顺序调用 `yield`，等待返回后再交付下一份。目录和外部分页数据可边读边交付。回调失败或上下文取消后停止读取并返回错误。`Read` 返回后禁止继续回调。
- **资源所有权**　处理器关闭自己打开的文件、响应体和游标。调用方负责传入的流和共享客户端。交付后处理器不得改写已经交出的元数据。

### 2.1 注册与输入校验

```go
// package knowledge
func BindSource[T any](key string, handler source.Handler[T]) SourceBinding
func WithSourceHandlers(bindings []SourceBinding) Option
func WithParsers(bindings []ParserBinding) Option

func (kb *BuiltinKnowledge) DispatchSource(
    ctx context.Context, scope store.Scope, key string, input any,
    yield func(source.Material, extractor.Parser) error,
) error
```

`BindSource` 用泛型绑定处理器及其输入类型，不同输入类型的处理器可以放在同一个切片中。只有按字符串分发的入口接收 `any`，内部适配函数先检查类型再调用处理器。异步添加时由库通过同一绑定恢复输入类型。来源特有的参数和映射留在各自的适配包。

每个处理器只访问宿主授权的资源。宿主为本次扫描提供限于授权目录的文件系统，处理器跳过目录树中的符号链接。网页抓取逐次校验目标和重定向地址，限制抓取深度与响应大小。外部数据源使用宿主为当前租户提供的连接，禁止将连接凭据写入知识记录或任务。

注册表在构造后只读，处理器和解析器应支持并发调用。每次请求的输入、游标和结果仅属于该次调用。相同标识可在不同实例绑定不同实现。同一注册表内的重复标识、空标识和空实现属于配置错误，不允许静默覆盖。保持现有 `knowledge.New` 签名，配置错误在分发读取资料前返回。未知来源、缺少业务存储、输入类型错误或未授权也在读取前拒绝。

### 2.2 在 Source 内选好解析方式

1. 来源处理器先取得可信的格式信息，例如飞书导出的实际格式、上传文件的类型和扫描标记。调用方可在构造处理器时传入固定选择或按资料执行的选择规则。相同规则可由多个处理器复用。
2. 每份资料必须携带一个当前实例已注册的解析器标识。即使同为 PDF，也可以根据已知扫描标记选择 OCR。仅凭扩展名无法判定时，采用宿主明确配置的规则。没有适用规则时返回错误。
3. 宿主授权，处理器核对格式。当前 `DispatchSource` 在读取前核对库范围，在交付时校验解析器标识。Knowledge 在回调内创建知识。无法匹配时报告出错的资料，禁止按注册顺序猜测、自动切换或在解析时重新猜测格式。外部内容不能直接指定任意解析服务地址或凭据。

### 2.3 原件保存

Text 和 File 复用现有 `source.Handler[T]`，一次调用处理一份资料。原件由宿主保存，处理器只交付 [source.Material](source/handler.go)。知识库实例继续使用已有的切片注册方式，无需增加全局存储配置。

| 输入 | 取得原件信息 | 选择解析器后 | 成功交付 |
|---|---|---|---|
| 粘贴文本 | 根据文本格式生成文件名、MIME 和字节数 | 将原文作为 UTF-8 流交给宿主保存 | 新 URI、内容哈希、解析器标识 |
| 上传文件 | 取得宿主已校验的文件信息 | 将上传流交给宿主保存一次 | 新 URI、内容哈希、解析器标识 |
| 已有原件 URI | 宿主核对归属和读取权限，返回文件信息及已有哈希 | 直接引用，跳过保存 | 原 URI、已有哈希、解析器标识 |

```go
// package source
type FileInfo struct {
    Filename    string
    ContentType string
    Size        int64
}

type OriginalSaver func(ctx context.Context, scope store.Scope,
    info FileInfo, r io.Reader) (uri, contentHash string, err error)
```

- **保存边界**　`OriginalSaver` 只负责保存一份原件。宿主可以绑定已有文件服务的方法，按可信的 `scope` 选择存储和访问策略。返回的 URI 必须长期定位该版本的原件，支持后续按权限重读。不得返回短期签名链接或带凭据的 URL。
- **文件信息**　`Filename` 只允许文件名，拒绝路径、分隔符和控制字符。宿主生成存储键，不能直接用文件名覆盖对象。宿主应能按 URI 恢复文件名和类型。[CoolDoc](extractor/cooldoc/cooldoc.go) 依赖原始扩展名。标题可编辑，对象键可以没有扩展名，两者都不能替代文件名。
- **流与大小**　`Size` 单位为字节，0 表示未知，负数无效。保存端在返回前读完流，按实际字节数限制大小，拒绝空文件和已知长度不符的输入。不得要求流可回退，也不得在返回后继续读取。调用方关闭传入的流。取消、读取失败或超限时保存端终止写入，清理由本次写入产生的临时对象。
- **内容哈希**　沿用 [ItemSpec.ContentHash](store/knowledge_item.go) 的宿主约定，保存端可在写入时计算，无法提供时留空。不能用 URI 或文件名冒充内容哈希。已有原件无需为补哈希重新下载。
- **边界与兼容**　不修改 Store 对 URI 的原样保存规则。原件服务不依赖会话身份，不复用 [artifact.Service](../artifact/service.go) 的会话版本接口。[extractor.Input.SaveAsset](extractor/extractor.go) 仍只处理解析时发现的图片等资源。

### 2.4 解析选择

```go
// package source
type ParserSelector func(ctx context.Context, scope store.Scope, info FileInfo) (string, error)
```

每个处理器在构造时接收 `Select` 回调。它根据库范围和文件信息返回一个已注册的解析器标识。固定选择可以直接返回一个标识，多个处理器也可以共用一套规则。回调不接收原件流，避免为了选解析器提前消耗上传内容。

1. 处理器先检查输入和依赖，再调用 `Select` 一次。使用 `mime.ParseMediaType` 解析非空 MIME，传给选择器的是去参数的小写媒体类型。格式错误直接返回，不能静默降级。保留原文件名，匹配扩展名时转小写。
2. 宿主决定哪些格式可信、如何匹配。优先使用已验证的 MIME。缺失时处理器将类型归一为 `application/octet-stream`，允许选择器按已验证的扩展名匹配。已知类型与扩展名冲突时拒绝。文件名和请求头本身不能证明文件内容，宿主应在接收上传及保存时校验实际内容。
3. 选择器返回错误或空白标识时停止，不保存原件。宿主可以用同一份 `[]knowledge.ParserBinding` 检查标识和 [SupportedFormats](extractor/extractor.go)，再传给 `WithParsers`。对于同一格式的多个候选，必须由规则明确选定一个，不能依赖切片顺序。
4. 保存或复用原件后，处理器将标识原样写入 `Material.Parser`。已有分发器在 `yield` 时核对实例注册表。若自定义选择器返回未注册标识，原件可能已保存，分发器仍须拒绝交付。[组装示例](#27-组装示例)把检查提前到保存前，避免这类孤立原件。

同为 PDF 时，宿主可根据已核实的扫描信息，为专用扫描入口配置 OCR 选择器，普通上传入口使用另一套规则。示例中的标识和路由均由应用定义。框架不根据扩展名猜测是否为扫描件，也不内置固定厂商优先级。

### 2.5 Text 粘贴文本

[text.Handler](source/text/handler.go) 沿用 [store.Metadata](store/metadata.go)，文本不会被复制进元数据。

```go
// package text
type Input struct {
    Title       string
    Content     string
    ContentType string
    Metadata    store.Metadata
}

type Handler struct {
    Save   source.OriginalSaver
    Select source.ParserSelector
}

func (h Handler) Read(ctx context.Context, scope store.Scope, in Input,
    yield func(source.Material) error) error
```

| ContentType | 原件文件名 | 保存的内容类型 |
|---|---|---|
| 省略或 `text/plain` | `content.txt` | `text/plain` |
| `text/markdown` | `content.md` | `text/markdown` |

Text 要求 `Save` 和 `Select` 均已配置。标题必填，正文必须为有效 UTF-8 且包含非空白字符。显式字符集只接受 UTF-8。拒绝其他格式，不通过正文符号猜测 Markdown。使用 `strings.NewReader(in.Content)` 和 `int64(len(in.Content))`，不改变换行、缩进、首尾空格或 Unicode 表示。标题仅用于展示，宿主按独立对象键保存同名原件。

Text 保存 `content.txt` 或 `content.md`。消费端用 `knowledge.WithParser("cooldoc", cooldoc.New())` 注册文档解析器。分块策略由 `knowledge.WithChunker` 或解析器绑定的 `Chunker` 指定。

### 文档与代码解析

Source 负责取得原件、保存原件并选择解析器标识。消费端使用 `WithOriginalOpener` 打开原件一次，将输入流交给对应的 `extractor.Parser`。解析器返回 `extractor.Document`，不负责下载原件或选择分块策略。

- 普通文档使用独立模块 `knowledge/extractor/cooldoc`（Go 1.26）。按 `SupportedFormats()` 判断支持的扩展名。PDF 交给已配置的 DocBolt 或 MinerU。
- 单个 `.go`、`.py`、`.proto` 文件使用 `code.Parser{}`，按语法实体输出代码块，保留符号元数据与向量文本。Python 解析需要本机 Python 解释器。
- 仓库快照使用 `code.Parser{Documents: cooldoc.New()}` 解析 `repository.tar`。Go 和 Python 按目录解析以保留跨文件关系，Protobuf 按文件解析。可选的 `Documents` 处理快照中受支持的文档，未配置时只处理代码。只解析可信仓库。
- 移除旧的文件读取器及其全局注册表。调用方直接注册解析器，按需通过 `extractor.Supports` 判断格式。无需空导入。

### 2.6 File 上传与已有原件

[file.Handler](source/file/handler.go) 支持上传流和已有原件。入队前先保存上传流。调用 `Add` 时传入原件 URI，由 `Resolve` 在当前范围授权。

```go
// package file
type Input struct {
    Title    string
    Metadata store.Metadata
    Info     source.FileInfo
    Reader   io.Reader
    URI      string
}

type Handler struct {
    Save    source.OriginalSaver
    Resolve func(ctx context.Context, scope store.Scope, uri string) (
        info source.FileInfo, contentHash string, err error)
    Select  source.ParserSelector
}

func (h Handler) Read(ctx context.Context, scope store.Scope, in Input,
    yield func(source.Material) error) error
```

- **上传流**　设置 `Reader` 和 `Info`，留空 `URI`。需要 `Save` 与 `Select`。文件名必填，可省略大小。处理器在读取上传流前完成选择，随后由保存端一次性消费。
- **已有原件**　只设置 `URI`、可选标题和元数据，`Info` 必须为零值。需要 `Resolve` 与 `Select`。宿主先校验库范围内的对象归属、当前读取权限和地址有效性，返回可信的文件信息。禁止根据用户传来的 URI 推断权限，禁止将任意 URL 转为网络请求。拒绝访问时不调用选择器。
- **共同规则**　`Reader` 和 `URI` 必须二选一。缺少所需回调、空白 URI、无效文件信息、空回调或已取消的上下文都应尽早返回错误。未提供标题时使用文件名。单次上传多个文件由调用方逐个分发。

#### Directory 目录扫描

[dir.Handler](source/dir/handler.go) 逐个文件调用 `file.Handler`。消费端注册 `Save`、`Select` 和 `ResolveRoot`。每次通过 `dir.Input` 指定过滤规则。

- 宿主为当前 `scope` 提供已授权的 `Root fs.FS`。本地稳定目录可用 `os.DirFS(authorizedDir)`，宿主负责核实根目录的真实位置。若目录可能被不可信进程并发替换，需使用隔离快照或能在打开文件时强制限制访问范围的文件系统。`os.DirFS` 本身会跟随符号链接。
- 从 `.` 开始，默认只扫描当前层。`Recursive` 开启递归。`FileExtensions` 指定带点的末段扩展名，忽略大小写，空列表包含所有普通文件。跳过符号链接及特殊文件。遍历按每层文件名排序，深度优先，空目录或无匹配时成功返回。
- 标题采用以 `/` 分隔的相对路径，避免同名文件混淆。每份资料浅拷贝输入的 `Metadata`，嵌套值视为只读。选择器收到原文件名、字节数和 `application/octet-stream`。宿主可按扩展名选择解析器，保存时核验实际内容。
- 交付一份后关闭该文件再继续。扫描、选择、保存、交付、关闭失败或取消时停止，保留此前已交付的结果。

#### Auto 和 Repo

[auto.Handler](source/auto/handler.go) 依次处理 `auto.Input.Values`。HTTP(S) 地址委托 [URL](#29-url-处理器) 处理。只有设置了 `Root fs.FS` 才探测文件和目录，授权范围与 [Directory](#directory-目录扫描) 相同。相对路径可带 `./` 前缀。目录默认只扫描一层，`Recursive` 可启用递归。未命中路径的普通字符串按纯文本原样保存，标题为 `Text N`，N 从 1 开始。若需要把与路径或 URL 相同的字符串作为正文，直接调用 Text。识别后的读取错误不会回退为文本。

[repo.Handler](source/repo/handler.go) 使用 [Repository](source/repo/checkout.go) 描述本次检出。每次读取前必须通过 `Authorize(ctx, scope, repository)`。宿主仅授权可信的本地根目录、远程仓库、传输方式和版本。本地 `Dir` 读取当前工作树，远程 `URL` 按 Commit、Tag、Branch 的优先级选定版本，结束或失败后清理临时检出。远程检出需要 Git。授权和 Git 凭据由宿主提供，禁止在 URL 内嵌凭据。

Repo 从仓库根或 `Subdir` 递归扫描，按 `FileExtensions`、`SkipDirs` 和 `SkipSuffixes` 过滤。自动跳过 `.git` 文件和目录。标题保留仓库相对路径。宿主应按授权和解析能力限制文件范围，避免导入工作树中的私有文件。逐文件交付沿用 File 的保存与选择契约。需要跨文件 AST 时启用 `Snapshot` 并注册 `code.Parser`。

两种处理器均按顺序同步交付，逐份浅拷贝元数据，首个错误或取消会终止后续读取。Auto 在授权根内查找的路径与 Repo 的 `Subdir` 均禁止绝对路径、上级目录引用及符号链接。参见[注册和调用示例](../docs/mkdocs/zh/knowledge/source.md#按实例注册与分发)。

### 2.7 组装示例

以下示例假设宿主提供原件服务和支持相应格式的解析器。选择器和注册选项复用相同的解析器列表。示例按扩展名查表，核对已知 MIME，并验证选定解析器声明支持此扩展名。

```go
parsers := []knowledge.ParserBinding{
    {Key: "text-v1", Parser: textParser},
    {Key: "markdown-v1", Parser: markdownParser},
    {Key: "office-v1", Parser: officeParser},
    {Key: "ocr-v1", Parser: ocrParser},
}

routes := map[string]struct{ mediaType, key string }{
    ".txt":  {"text/plain", "text-v1"},
    ".md":   {"text/markdown", "markdown-v1"},
    ".docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "office-v1"},
    ".xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "office-v1"},
    ".pdf":  {"application/pdf", "ocr-v1"},
}
selectParser := func(ctx context.Context, scope store.Scope, info source.FileInfo) (string, error) {
    ext := strings.ToLower(filepath.Ext(info.Filename))
    route, ok := routes[ext]
    if !ok || (info.ContentType != "application/octet-stream" && info.ContentType != route.mediaType) {
        return "", fmt.Errorf("unsupported file type %q for %q", info.ContentType, ext)
    }
    for _, binding := range parsers {
        if binding.Key == route.key && extractor.Supports(binding.Parser, ext) {
            return route.key, nil
        }
    }
    return "", fmt.Errorf("no configured parser for %q", ext)
}

kb := knowledge.New(
    knowledge.WithKnowStore(db),
    knowledge.WithParsers(parsers),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("text", text.Handler{
            Save: originals.Save, Select: selectParser,
        }),
        knowledge.BindSource("file", file.Handler{
            Save: originals.Save, Resolve: originals.Resolve, Select: selectParser,
        }),
        knowledge.BindSource("folder", dir.Handler{
            Save: originals.Save, Select: selectParser,
        }),
    }),
)
```

调用方在构造后保持规则表和解析器切片只读。下例中的 `consume` 是 `func(source.Material, extractor.Parser) error`。四个调用相互独立，实际使用时分别检查错误。

```go
err := kb.DispatchSource(ctx, scope, "text", text.Input{
    Title: "交接记录", Content: "# 第一批资料", ContentType: "text/markdown",
}, consume)

err = kb.DispatchSource(ctx, scope, "file", file.Input{
    Info: source.FileInfo{Filename: "合同.pdf", ContentType: "application/pdf"},
    Reader: upload,
}, consume)

err = kb.DispatchSource(ctx, scope, "file", file.Input{
    URI: "s3://archive/objects/8251",
}, consume)

err = kb.DispatchSource(ctx, scope, "folder", dir.Input{
    Root: os.DirFS(authorizedDir), Recursive: true,
    FileExtensions: []string{".txt", ".md", ".pdf"},
}, consume)
```

### 2.8 交付与验收

各处理器在调用外部服务和交付前检查取消。每份资料成功读取后调用一次 `yield`。用标题、归一后的内容类型、持久 URI 和宿主返回的哈希组成 `store.ItemSpec`，与传入的元数据一起构造 `store.NewItem`。元数据原样交付，不补写来源、文件名或解析字段。调用方交付后不得再修改共享的元数据。处理器不创建知识、不调用解析器、不投递 Worker。

| 验收场景 | 预期行为 |
|---|---|
| 两种文本格式、中文和带缩进的 Markdown | 文件名和 MIME 正确，字节数与实际内容一致，标题和元数据保留 |
| 空正文、无效 UTF-8、冲突输入、缺少依赖 | 返回错误，不读上传流、不保存、不交付 |
| 不可回退的上传流、超限或半途读错 | 成功时只保存一次，失败时不交付，调用方仍拥有流 |
| 跨租户 URI、无后缀的合法对象键 | 前者拒绝，后者以宿主返回的文件名选择解析器，两者均不重新上传 |
| 混合目录递归、同名文件和符号链接 | 逐文件选择解析器，以相对路径区分同名文件，跳过符号链接，失败后关闭文件并停止 |
| 同一 PDF 对应两个已注册解析器 | 只有显式规则选定的解析器进入回调，调换注册顺序不改变结果 |
| 切换实例、并发调用、选择失败 | 规则和身份互不串用，选择失败时保存次数为零 |
| 自定义选择器未检查注册表，保存后发现标识不存在 | 分发返回错误，消费回调次数为零，宿主核对引用后再处理孤立原件 |
| 保存端返回空 URI、取消或下游报错 | 立即停止，保留原始错误，不自动重传或删除原件 |
| 自定义 Handler | 通过 `BindSource` 注册，与内置处理器共用分发和消费流程 |

外部存储、选择器和回调错误应保留原因，支持 `errors.Is`。不得在错误中附带正文、凭据或完整签名地址。保存后如果分发失败，宿主根据引用关系回收孤立对象。回调可能已经写库，处理器不能据此直接删除原件。

### 2.9 URL 处理器

[url.Handler](source/url/handler.go) 一次分发接收一个 HTTP(S) 地址，成功时交付一份 `source.Material`。网页保存 HTML 原文，下载链接保存文件内容。后续处理使用 `Save` 返回的 URI 读取本次快照，即使网页更新或下载链接失效，也无须重新抓取。

例如，同一个入口可以接收无扩展名的帮助页和临时 PDF 下载地址。宿主的抓取服务提供文件信息和流，处理器按文件信息选择解析器。

| 请求 | 抓取结果示例 | 宿主选择的解析器 | 交付的 `Item.URI` 示例 |
|---|---|---|---|
| `https://docs.example.org/guide` | `page.html` · `text/html` | `html-v1` | `db://originals/101` |
| `https://docs.example.org/download/42` | `manual.pdf` · `application/pdf` | `pdf-v1` | `db://originals/102` |

#### 接口与注册

示例使用导入别名 `urlsource`。处理器实现 [source.Handler](source/handler.go)，复用 [FileInfo、OriginalSaver 和 ParserSelector](source/original.go)。

```go
// package url
type Input struct {
    URL      string
    Title    string
    Metadata store.Metadata
}

type Handler struct {
    Fetch func(ctx context.Context, scope store.Scope, target string) (
        info source.FileInfo, body io.ReadCloser, err error)
    Save   source.OriginalSaver
    Select source.ParserSelector
}

func (h Handler) Read(ctx context.Context, scope store.Scope, in Input,
    yield func(source.Material) error) error
```

实例注册时注入三个支持并发调用的回调。具体地址只在分发时传入。下例中的 `selectParser` 沿用 [2.7 的选择规则](#27-组装示例)，将路由表和注册列表同步配置为 `.html` 对应 `html-v1`、`.pdf` 对应 `pdf-v1`。

```go
kb := knowledge.New(
    knowledge.WithKnowStore(db),
    knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "html-v1", Parser: htmlParser},
        {Key: "pdf-v1", Parser: pdfParser},
    }),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("url", urlsource.Handler{
            Fetch: web.Fetch, Save: originals.Save, Select: selectParser,
        }),
    }),
)
err := kb.DispatchSource(ctx, scope, "url", urlsource.Input{
    URL: "https://docs.example.org/guide", Title: "使用指南",
}, consume)
```

#### 一次分发的执行顺序

1. **检查输入。** 在联网前检查 `ctx`、三个回调及 `yield`。地址须为含主机名的绝对 HTTP(S) URL，拒绝用户信息、无效地址及其他协议。去掉片段，保留路径转义、查询参数的顺序及编码，避免破坏签名。输入不接受请求头、Cookie、解析器标识或网络策略。
2. **抓取一份原件。** 调用一次 `Fetch(ctx, scope, target)`。宿主按当前库授权并返回可信的 `FileInfo` 和可顺序读取的正文流。缺少 `Fetch` 时直接报错，不回退到全局 HTTP 客户端。
3. **复用文件上传流程。** 把 `Title`、`Metadata`、`Info` 和 `Reader` 传给 [file.Handler.Read](source/file/handler.go)，`file.Input.URI` 留空。File 校验文件名、大小和 MIME，依次调用 `Select → Save → yield`。选择失败时 File 不消费流，也不调用 `Save`。标题为空时使用文件名。HTML 正文提取、转 Markdown、分块和索引留给下游。
4. **关闭流。** `Fetch` 成功时必须提供有效的流，URL 处理器接管并在 `Read` 返回前关闭一次，包括选择失败、取消和交付失败。抓取失败时由 `Fetch` 清理并返回空流。关闭错误与已有错误一并保留。若交付已成功，仅关闭失败也不自动重发或删除原件。

#### 宿主的抓取契约

- **访问范围。** `Fetch` 使用本次 `scope` 的站点策略和凭据。发起请求前、每次重定向及实际连接时核对目标，拒绝未授权地址，禁止跨站透传凭据。宿主限制重定向次数、总时长和解压后字节数。取消应中止请求及正在进行的读取。超限必须返回错误，不能将截断内容作为完整快照。
- **响应与文件名。** HTTP 适配器只接受完整资源的成功响应，拒绝错误状态、明确的空响应和部分响应。遇到未知长度的空正文时由保存端拒绝。优先采用已验证的附件文件名，其次采用可公开的最终路径文件名。只有路由或不透明对象键时，按已确认的类型生成安全文件名，如 `page.html`。不得把签名、凭据或路径分隔符带入名称。已知类型与扩展名冲突时拒绝，缺失类型时沿用 [2.4](#24-解析选择) 的规则。
- **正文与大小。** 返回去除 HTTP 内容编码后的原件字节，保留 HTML 标记，不做正文清洗。已知大小应与交给 `Save` 的字节数一致，未知填 0。保存端仍按实际读取量校验并清理失败写入。File 会去掉 MIME 参数。若文本仅靠响应头才能确定字符集，宿主应确认下游能正确解码，否则拒绝接入，避免静默改写原文。
- **出处与隐私。** 请求地址只用于抓取。`Item.URI` 只采用 `Save` 返回的持久引用。需要展示出处时，宿主按库的元数据定义显式提供可公开的链接。处理器不自动写入请求地址、重定向地址或响应头。处理器在抓取、读取和关闭响应流失败时只显示失败环节，保留 `errors.Is` 判断能力。宿主须自行脱敏日志以及 `Select`、`Save` 和消费回调返回的错误。

#### 验收与兼容

| 场景 | 验收条件 |
|---|---|
| 无后缀网页、PDF 下载、同一 URL 内容更新 | 按本次文件信息选择解析器，保存字节与响应正文一致。重读旧快照不依赖原站 |
| 非法协议、缺少回调、已取消 | `Fetch` 调用次数为零 |
| 未授权租户、越界重定向、非成功响应 | 抓取适配器拒绝，选择、保存和交付次数均为零 |
| 缺少流、非法文件名、格式冲突、选择失败 | 不调用 `Save`，不交付，已取得的流正确关闭 |
| 未知长度时中途超限、读取失败、取消 | 保存端清理临时写入，不交付截断原件 |
| 签名参数、回调失败和关闭失败 | 抓取所需签名保持有效，交付内容和错误不泄露签名，错误原因可检查，无自动重试 |

首版不发现页面链接、不递归抓站、不执行页面脚本。批量地址可由调用方逐个分发。后续需要整站抓取时，可独立注册负责遍历、去重和范围限制的处理器，逐页复用单 URL 流程。

### 2.10 飞书处理器

[feishu.Handler](source/feishu/handler.go) 支持导入单篇飞书新版文档，或批量导入一个云盘文件夹下的直属文档和文件。每次添加时传入目标，实例只注册处理能力。正文复用 [text.Handler](source/text/handler.go)，附件和普通文件复用 [file.Handler](source/file/handler.go)。每份资料独立执行 `Select → Save → yield`，成功交付一个 [source.Material](source/handler.go)。

例如，文档《项目交接》含两份文件附件，宿主可以按下表选择三个解析器。每行都有独立的持久 URI，标题仅用于展示。

| 交付顺序 | 标题 | 传给选择器的文件名 | 解析器示例 |
|---|---|---|---|
| 1 | 项目交接 | `content.md` | `markdown-v1` |
| 2 | 项目交接 / 预算.xlsx | `预算.xlsx` | `office-v1` |
| 3 | 项目交接 / 合同.pdf | `合同.pdf` | `ocr-v1` |

#### 处理器接口

`knowledge/source/feishu` 沿用现有 [Handler 契约](source/handler.go) 和[原件保存与解析选择回调](source/original.go)。飞书 SDK、鉴权和请求重试留在宿主适配器内，框架根模块无需引入飞书依赖。

```go
// package feishu
type Input struct {
    DocumentID  string
    FolderToken string
    Metadata    store.Metadata
}

type Handler struct {
    ListFolder func(ctx context.Context, scope store.Scope, folderToken, pageToken string) (
        entries []Entry, nextPageToken string, err error)
    ReadDocument func(ctx context.Context, scope store.Scope, documentID string) (Document, error)
    Save   source.OriginalSaver
    Select source.ParserSelector
}

type Entry struct {
    DocumentID string
    OpenFile   OpenFile
}

type Document struct {
    Title       string
    Markdown    string
    Attachments []OpenFile
}

type OpenFile func(ctx context.Context, scope store.Scope) (
    info source.FileInfo, body io.ReadCloser, err error)

func (h Handler) Read(ctx context.Context, scope store.Scope, in Input,
    yield func(source.Material) error) error
```

`OpenFile` 只在轮到该文件时调用。宿主创建回调时只绑定文件或素材标识及所需的客户端，不缓存访问令牌或上下文。调用时按传入的 `ctx` 和 `scope` 重新核验权限。列目录、读取正文时不提前下载附件。这样即使正文交付失败，也没有待关闭的附件流。

#### 注册和调用

下例沿用 [2.7 的解析器列表和选择规则](#27-组装示例)。`client` 是宿主适配器，`consume` 接收本次资料和实例中的解析器。两种输入共用一个来源标识。

```go
kb := knowledge.New(
    knowledge.WithKnowStore(db),
    knowledge.WithParsers(parsers),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("feishu", feishu.Handler{
            ListFolder: client.ListFolder, ReadDocument: client.ReadDocument,
            Save: originals.Save, Select: selectParser,
        }),
    }),
)

err := kb.DispatchSource(ctx, scope, "feishu", feishu.Input{
    DocumentID: documentID,
}, consume)
```

批量导入时将上面的单篇调用替换为下例。

```go
err := kb.DispatchSource(ctx, scope, "feishu", feishu.Input{
    FolderToken: folderToken,
}, consume)
```

#### 飞书资源与宿主适配器

| 飞书资源 | 宿主提供的结果 | 处理器的行为 |
|---|---|---|
| [云盘文件夹](https://open.feishu.cn/document/server-docs/docs/drive-v1/folder/list) | `ListFolder` 每次列一页，保留服务端顺序。每个 `Entry` 只设置 `DocumentID` 或 `OpenFile` 之一 | 按页处理新版文档和普通文件。首版不递归子目录、不跟随快捷方式 |
| [新版文档基本信息](https://open.feishu.cn/document/server-docs/docs/docs/docx-v1/document/get)及[文档块](https://open.feishu.cn/document/server-docs/docs/docs/docx-v1/document/list) | `ReadDocument` 读取标题，分页取得文档块，转换成 UTF-8 Markdown 并按正文顺序收集文件附件 | 先交付 Markdown，再逐个打开附件。正文使用 `text/markdown`，保留原有缩进和换行 |
| [文档内文件素材](https://open.feishu.cn/document/server-docs/docs/drive-v1/media/download) | 从文件块取得素材标识，构造下载素材的 `OpenFile` | 每个独立附件交付一份。内嵌图片不单独建条目 |
| [云盘普通文件](https://open.feishu.cn/document/server-docs/docs/drive-v1/download/download) | 构造下载文件的 `OpenFile`，返回安全文件名、类型、字节数和流 | 原样保存，标题默认用文件名。上传的 Word、Excel 和 PDF 均走这一分支 |

飞书资源类型 `docx` 表示新版在线文档。扩展名为 `.docx` 的二进制附件走文件流程。Markdown 由宿主基于文档块生成，[纯文本接口](https://open.feishu.cn/document/server-docs/docs/docs/docx-v1/document/raw_content)无法保留完整块结构。宿主需要在同一版本上读取正文和附件清单。若只能读取最新版本，在分页前后核对版本，发生变化时返回错误，避免交付混合版本。

首版仅列出文件夹中的 `docx` 和 `file`。适配器过滤子目录、快捷方式、旧版文档、在线表格和多维表格，仍须保留后续页游标。飞书知识库的 [Wiki 节点标识](https://open.feishu.cn/document/faq/trouble-shooting/how-to-get-docs-tokens) 与云盘文件夹标识分开处理。若已获授权，宿主可先将单个 Wiki 节点解析为实际的新版文档 ID，再走单篇入口。首版不遍历 Wiki 树。

#### 执行与失败边界

1. **输入和权限。** `DocumentID`、`FolderToken` 必须且只能提供一个非空白值。拒绝空目标，避免意外扫描根目录。检查 `ctx`、`ReadDocument`、`Save`、`Select` 和 `yield`。只有目录模式要求 `ListFolder`。宿主按当前身份和库范围选择连接，并分别校验列目录、读文档、下载和向目标库导入的权限。所有回调支持并发分发，游标与附件清单仅属于当前调用。
2. **分页。** 首次传空游标，当前页全部交付后才请求下一页。空页有后续游标时继续，空游标表示结束。宿主将飞书返回的 `has_more` 与下一页标识归一，声明有后续页却缺少游标时返回错误。处理器在交付当前页前检查返回的非空游标，若本次分发已经见过该游标则报错。每个条目只允许一个有效的文档 ID 或文件打开回调，遇到空条目或两者并存时停止。空目录成功返回，交付数为零。宿主限制页数、单篇正文大小、附件数量及实际下载字节数。
3. **正文与附件。** 交付正文前检查标题、Markdown 编码及附件回调。标题不能为空白，正文须为有效 UTF-8，附件回调不能为 nil。正文为空白且有附件时只交付附件，两者均空时报错。宿主应显式处理无法转换的正文块，禁止把转换失败当成空正文。附件按文件块出现顺序交付，同名文件不合并。每份资料浅拷贝输入元数据，嵌套值只读。凭据、下载地址、游标和打开文件的回调不得进入资料或错误文本。
4. **所有权和中止。** 每次外部调用前检查取消。打开失败由宿主清理并返回空流，成功必须返回非空流。处理器在当前文件交付或失败后关闭流一次，再处理下一件。选择失败不消费文件流。关闭错误和原错误都应可用 `errors.Is` 检查。遇到首个错误或取消即停，不预取、不自动重放、不回滚已交付的资料。例如第二个附件下载失败，正文和第一个附件仍然有效。重新分发整个目录可能重复导入。

#### 验收

- 单篇模式不访问目录。用一篇正文、一个 Excel 和一个 PDF 验证交付顺序、解析器实例、原件字节及独立 URI。调换解析器注册顺序不影响结果。
- 模拟多页目录，覆盖中间空页、重复游标、同名附件、只有附件的文档，以及在线文档和 Word 文件混合的情况。
- 覆盖跨租户拒绝、分页期间版本变化、正文交付失败、第二个附件下载失败、取消和关流失败。断言停止后不再发起下载或翻页，已打开的流只关闭一次。
- [分发测试](feishu_test.go) 和[处理器测试](source/feishu/handler_test.go) 使用模拟适配器，验证不同实例可注册不同飞书连接。无需真实凭据。首版不引入通用外部数据源接口，不修改 Store、Worker 或分发核心。

## 3. Knowledge 如何调用 Source

### 3.1 保存解析选择

`knowledge_item.parser_key` 与原件 URI 同时写入，保存本次选定的注册标识。部署前先执行 [PostgreSQL 和 ParadeDB 迁移](store/postgres/migrations/004_parser_key.sql) 或 [MySQL 迁移](store/mysql/migrations/004_parser_key.sql)。旧记录默认为空。`UpdateItem` 收到空标识会保留原值。旧记录首次重解析前由宿主显式补选解析器，缺失时处理失败。

### 3.2 执行与恢复

[`Add` 和 `HandleTask`](DESIGN.md#82-任务粒度) 由 Knowledge 提供。复用 [`BindSource[T]`](dispatch.go) 中已经确定的输入类型 `T`。绑定内部按该类型进行 JSON 编解码，保持公开的 `source.Handler[T].Read` 与 `source.Material` 不变。

| 阶段 | Knowledge 执行的操作 |
|---|---|
| 提交 | 按来源标识找到绑定，校验输入为 `T`，将参数编码为字节交给 Worker |
| 消费 | 按同一标识找到兼容的绑定，将字节还原为 `T`，用消费端上下文调用 `DispatchSource` |
| 分发 | 核对库范围后调用处理器的 `Read`。对每次 `yield(m)`，按 `m.Parser` 查找解析器并调用 Knowledge 的单件处理函数 |

新增来源只需注册对应处理器。提交端与消费端的类型和编码必须兼容。Worker 不导入具体来源包，消息中不传客户端、凭据、回调或解析器实例。

**哪些输入可以异步提交**

首版只支持能按注册类型完成 JSON 往返、适合放入所选队列的输入。直接调用 `DispatchSource` 仍支持原有的进程内输入。

| 来源 | 适合入队的参数 | 留在消费端的能力 |
|---|---|---|
| Text、URL、飞书 | 可进入队列的短文本、公开 URL、文档或文件夹标识 | 抓取、授权、下载、保存和解析选择 |
| File | 已保存的 `file.Input.URI` | 通过 `Resolve` 核验原件，避免重复上传 |
| Directory、Repo、Auto | 授权范围内的目录标识、仓库参数、过滤规则或混合值 | 访问文件系统、检出仓库和读取文件 |

`io.Reader` 和 `fs.FS` 不能跨进程恢复。即使 JSON 能将实例编码成空对象，`Add` 也应在投递前拒绝。文件流需要先保存为可重读的原件。异步扫描时将 `Root` 留空，在 `dir.Handler` 或 `auto.Handler` 上注册 `ResolveRoot`，由消费端按作用域返回授权的文件系统。

### 3.3 批量结果与失败边界

- 来源为空时任务成功，知识创建次数为零。每个回调完成后才读取下一份，整个任务共用后端配置的执行时限。
- 读取、处理或回调失败时，沿用 `Read` 的首错停止契约。已完成的资料保留，后面的资料尚未处理。取消消费上下文时同样停止。取消提交端上下文不能撤回已受理的任务。
- 已创建知识后发生错误，通过 `errors.As` 提取 `*knowledge.ItemError` 和其中的 `ItemID`。调用方可按 ID 单独重试，无需重新抓取来源。此操作不恢复未读取部分。
- 任务可能重复投递。库不承诺恰好一次执行，也不为整批建立事务、任务表或检查点。

## 4. 迁移与验收

这是一次破坏性变更。移除 `source.Source`、`WithSources`、`Load`、来源列表管理、增量同步、进度回调及旧文本流提取接口。宿主改用 `WithSourceHandlers` 和 `WithParsers` 注册，调用 `Add`，由 Asynq 或 Hatchet 消费端执行 `HandleTask`。已上传文件传入授权 URI，目录由消费端解析授权根目录。任务不会回退到同步执行。

代码仓库默认逐文件交付。跨文件分析使用 `repo.Handler{Snapshot: true}`，将选定文件保存成一份 tar 原件。消费端注册 [code.Parser](extractor/code/parser.go) 和对应语言的目录解析器，解析结果同时包含代码块和图关系。使用稳定且唯一的 `RepoName`，为不同访问范围隔离图和向量索引。`WithGraphIndex` 在提交分块前写图和种子向量，外部写入不随数据库事务回滚。`WithEmbeddingBatchSize` 控制每条知识内的向量化批次。代码工具的仓库说明由 `WithCodeSearchRepoInfos` 提供。

首版只实现添加知识。独立 Importer、镜像同步、按缺失记录清理和后台定时抓取留待有明确需求后评审。持有原件和知识 ID 的业务流程可继续直接使用 Store，不强制注册来源。

| 顺序 | 实施范围 | 验收条件 |
|---|---|---|
| 1 | 注册与分发（已实现） | 两个实例的同名来源独立。错误输入在访问外部资源前失败。自定义处理器无需改核心分发代码 |
| 2 | 统一资料与解析选择（Text、File、Directory、URL、Auto、Repo、飞书已实现） | 粘贴文本、文件上传和混合目录逐份产出相同结构。模拟飞书一次产出正文和附件，验证每份资料在解析前完成选择 |
| 3 | 异步接入（已实现） | 无 Worker、错误类型和不可传输的输入均零投递。有效添加只投递一次，提交端不读取来源 |
| 4 | 后台处理（已实现） | 飞书正文和两个附件触发一次分发、三次处理、零次再次投递。第二份失败时不读取第三份，按 ID 重试不再调用 Source |
| 5 | 扩展与检索 | 自定义来源可复用解析器。仓库快照保留跨文件调用关系，索引重试复用分块和向量输入 |
