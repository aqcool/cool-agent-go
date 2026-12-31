# 文档源配置

![Knowledge Chunking Viewer](../../assets/img/knowledge/chunk-viewer.png)

> **示例代码**: [examples/knowledge/sources](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources)

源模块提供了多种文档源类型，每种类型都支持丰富的配置选项。

## 按实例注册与分发

下例注册文本、文件、目录、URL、自动识别和仓库六个处理器，`urlsource` 是 `knowledge/source/url` 的导入别名。宿主授权 `scope`，提供业务存储 `db`、原件服务 `originals`、抓取回调 `web.Fetch`、仓库授权回调 `authorizeRepo` 及三个解析器。选择规则支持纯文本、HTML 和 PDF，缺少已验证的 MIME 时按扩展名匹配。

```go
selectParser := func(_ context.Context, _ store.Scope, info source.FileInfo) (string, error) {
    unknown := info.ContentType == "application/octet-stream"
    switch strings.ToLower(filepath.Ext(info.Filename)) {
    case ".txt":
        if unknown || info.ContentType == "text/plain" {
            return "plain", nil
        }
    case ".html", ".htm":
        if unknown || info.ContentType == "text/html" {
            return "html", nil
        }
    case ".pdf":
        if unknown || info.ContentType == "application/pdf" {
            return "ocr", nil
        }
    }
    return "", errors.New("unsupported file type")
}

kb := knowledge.New(
    knowledge.WithKnowStore(db), knowledge.WithWorker(submitter),
    knowledge.WithOriginalOpener(openOriginal),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("text", text.Handler{Save: originals.Save, Select: selectParser}),
        knowledge.BindSource("file", file.Handler{
            Save: originals.Save, Resolve: originals.Resolve, Select: selectParser,
        }),
        knowledge.BindSource("folder", dir.Handler{ResolveRoot: resolveRoot, Save: originals.Save, Select: selectParser}),
        knowledge.BindSource("url", urlsource.Handler{
            Fetch: web.Fetch, Save: originals.Save, Select: selectParser,
        }),
        knowledge.BindSource("auto", auto.Handler{
            ResolveRoot: resolveRoot, Fetch: web.Fetch, Save: originals.Save, Select: selectParser,
        }),
        knowledge.BindSource("repo", repo.Handler{
            Authorize: authorizeRepo, Save: originals.Save, Select: selectParser,
        }),
    }),
    knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "plain", Parser: textParser},
        {Key: "html", Parser: htmlParser},
        {Key: "ocr", Parser: ocrParser},
    }),
)
id, err := kb.Add(ctx, scope, "file", file.Input{URI: "db://originals/42"})
if err != nil { return err }
fmt.Println(id)
```

按[知识处理任务](index.md)配置提交端和消费端。上传文件先保存原件，再提交 URI。目录和自动识别通过消费端的 `ResolveRoot` 获取授权根目录。底层 `DispatchSource` 仅分发资料给回调，不投递任务或执行入库。下文的流和文件系统参数仅供处理器直接读取。

- `text.Input` 需要标题和非空白 UTF-8 正文，默认按 `text/plain` 保存。使用 Markdown 时设置 `ContentType: "text/markdown"`，并为 `.md` 配置选择规则和解析器。
- 上传时传入已核验的 `Info` 和 `Reader`。处理器先调用 `Select`，再调用 `Save`。保存端应同步读取、校验实际大小和内容，返回持久 URI 及可选哈希。调用方负责关闭流。
- 复用原件时只传 `URI` 和可选的标题、元数据。`Resolve` 必须先在指定库内鉴权，再返回文件信息和可选哈希。处理器跳过保存。
- `dir.Input.Root` 由宿主按当前库授权。仅对可信、稳定的目录使用 `os.DirFS`。目录处理器默认只扫描当前层，跳过符号链接和特殊文件，按相对路径命名，逐个文件选择解析器和保存。选择器收到的 MIME 为 `application/octet-stream`，保存前仍需核验内容。出错或取消时停止，之前的交付保留。
- `urlsource.Input` 每次接收一个不含用户信息的 HTTP(S) 地址。`Fetch(ctx, scope, target)` 返回 `(source.FileInfo, io.ReadCloser, error)`。宿主负责授权初始地址及每次重定向、限制耗时和解压后大小，失败时清理资源。成功后处理器负责关闭流。它保留签名查询串并去掉片段，将快照保存到持久 URI。原始链接不会自动写入元数据。
- `auto.Input.Values` 按顺序识别 URL、文件、目录和文本。路径探测只在传入的授权 `Root` 内进行，未设置时不访问本地文件系统。目录默认不递归。未匹配的普通字符串按纯文本交付。已识别的来源失败时立即停止。
- `repo.Handler.Authorize(ctx, scope, repository)` 必须在访问前批准仓库位置、传输方式、版本和子目录。仅允许可信的稳定工作树和远程仓库。`Dir` 读取当前工作树，`URL` 使用 Git 临时检出，版本优先级为 Commit、Tag、Branch。递归扫描跳过 `.git`，以仓库相对路径为标题。按需配置扩展名、排除目录和文件后缀。使用 `Snapshot: true` 和 `code.Parser` 处理跨文件 AST 和图谱。
- `Select` 应返回已注册标识。若注册表中没有该标识，分发会拒绝交付，此时原件可能已经保存。

`WithSourceHandlers` 和 `WithParsers` 分别接收一个切片。可使用 `BindSource` 将不同输入类型的处理器放入同一个切片。选项会浅拷贝切片，空切片不改变已有注册。

`DispatchSource` 按实例中的精确标识查找处理器。输入类型不匹配、注册重复、未配置业务存储或库范围无效时，处理器不会读取资料。回调按顺序接收每份资料和选中的解析器，未注册的解析器、回调错误或取消会中止分发。处理器负责校验来源内容及原件访问权限。分发本身不解析、不写库、不投递任务。

### 飞书文档与云盘文件夹

从 `github.com/aqcool/cool-agent-go/knowledge/source/feishu` 导入处理器。宿主提供飞书适配器 `client`，在每次请求时按 `scope` 鉴权。为 `content.md`（`text/markdown`）和允许的附件类型配置 `selectParser` 和解析器列表 `parsers`。

```go
kb := knowledge.New(
    knowledge.WithKnowStore(db), knowledge.WithWorker(submitter),
    knowledge.WithOriginalOpener(openOriginal),
    knowledge.WithParsers(parsers),
    knowledge.WithSourceHandlers([]knowledge.SourceBinding{
        knowledge.BindSource("feishu", feishu.Handler{
            ListFolder: client.ListFolder, ReadDocument: client.ReadDocument,
            Save: originals.Save, Select: selectParser,
        }),
    }),
)
id, err := kb.Add(ctx, scope, "feishu", feishu.Input{DocumentID: documentID})
```

将输入换为 `feishu.Input{FolderToken: folderToken}` 可逐页导入云盘文件夹的直属文档和普通文件。两个目标只能选一个。仅导入单篇文档时可省略 `ListFolder`。

- `ListFolder` 按顺序返回一页 `[]feishu.Entry` 和下一页游标。首次传入空游标，返回空游标表示结束。每项只填 `DocumentID` 或 `OpenFile`。宿主过滤子目录和快捷方式，限制页数。
- `ReadDocument` 从同一版本生成 `feishu.Document`，包含标题、UTF-8 Markdown 和按正文顺序排列的附件回调。处理器先交付正文，再逐个打开附件。只有附件时跳过空白正文。
- `feishu.OpenFile` 在轮到文件时鉴权并下载，返回文件信息和流。宿主限制下载大小，失败时清理资源。成功后由处理器关闭流。每份资料独立选择解析器并保存。出错或取消时停止，已交付的资料保留，重复导入可能产生重复记录。

## 支持的文档源类型

| 源类型 | 说明 | 示例 |
|-------|------|------|
| **文件源 (file)** | 单个文件处理 | [示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/file-source) |
| **目录源 (dir)** | 批量处理目录 | [示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/directory-source) |
| **仓库源 (repo)** | Git 仓库 / 本地仓库目录 | [AST 示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/ast) |
| **URL 源 (url)** | 从网页获取内容 | [示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/url-source) |
| **自动源 (auto)** | 智能识别类型 | [示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/auto-source) |

仓库快照见[代码检索](code-rag.md)，元数据见[过滤器](filter.md)。

## 分块策略 (Chunking Strategy)

> **示例代码**: [交互式 Chunking Viewer](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/chunking) | [fixed-chunking](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/fixed-chunking) | [recursive-chunking](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/recursive-chunking)

分块（Chunking）是将长文档拆分为较小片段的过程，这对于向量检索至关重要。框架提供了多种内置分块策略，同时支持自定义分块策略。

### 内置分块策略

| 策略 | 说明 | 适用场景 |
|-----|------|---------|
| **FixedSizeChunking** | 限制大小，并优先选择附近的自然边界 | 通用文本，简单快速 |
| **RecursiveChunking** | 按分隔符层级递归拆分并合并小片段 | 保持语义完整性 |
| **MarkdownChunking** | 按 Markdown 结构分块 | Markdown 文档（默认） |
| **JSONChunking** | 按 JSON 结构分块 | JSON 文件（默认） |

### 默认行为

多数应用只需要配置 Reader，不需要直接创建 Chunking
Strategy。Reader 会按文档类型选择默认行为：

| 文档类型 | Reader 默认行为 |
|---------|----------------|
| `.md`、`.markdown` | MarkdownChunking（标题层级 H1→H6→段落→自然文本边界） |
| `.json` | JSONChunking（JSON 结构） |
| `.txt`、`.text` | 使用自然文本边界的 FixedSizeChunking |
| `.csv` | 保留完整行的 FixedSizeChunking；仅当单条记录超过当前新正文预算时拆分 |
| `.pdf`、`.doc`、`.docx` | 导入可选格式 Reader 后使用 FixedSizeChunking |
| `.proto` | ProtoReader 按 AST 实体分块 |
| `.go`、`.py` | 导入可选语言 Reader 后按 AST 实体分块 |

如果普通文本需要按分隔符层级处理，可以显式使用 RecursiveChunking
作为自定义策略。

PDF、DOCX、Go 和 Python Reader 都是按需导入的包。应用需要显式导入所需
Reader，让它注册到 Reader registry。

Python AST 实体签名和类骨架会保留仅限位置（`/`）、可变参数及仅限关键字（`*`）
参数，包括参数的类型注解和默认值。

**默认参数**：

| 参数 | 默认值 | 说明 |
|-----|-------|------|
| ChunkSize | 1024 | FixedSizeChunking、RecursiveChunking、MarkdownChunking 的最大 Unicode rune 数 |
| JSON ChunkSize | 2000 | JSONChunking 序列化后的最大字节数 |
| Overlap | 0 | 相邻分块之间的最大 Unicode rune 数 |

> `overlap` 仅对 FixedSizeChunking、RecursiveChunking、MarkdownChunking 生效。它表示上限：策略可以把 overlap 起点移动到自然边界，也可以缩小实际 overlap，以保证最终分块不超过 `chunkSize`。较大的 overlap 会压缩新正文的空间，因此产生更多 chunk。JSONChunking 不支持 overlap。

Overlap 是前一个 chunk 尾部与后一个 chunk 头部共享的内容，并不是在单个
chunk 的头尾分别追加一段重叠内容。

文本策略的隐式 overlap 默认值从 `128` 改为 `0`。没有显式配置 overlap
的已有知识库会受到影响，其 chunk 边界和 embedding 输入都会变化。如果仍需
重叠窗口，请通过 `WithChunkOverlap` 或对应策略的 overlap option 显式配置
所需值，然后重新导入受影响的文档。由于 overlap 现在计入 `chunkSize`，
即使显式配置为 `128`，也不一定能逐字节复现旧的超预算 chunk。

FixedSizeChunking、RecursiveChunking 和 MarkdownChunking 默认保留源文本
每行首尾的空格与 Tab，避免破坏 Python、YAML、Makefile、Markdown 嵌套结构
以及 fenced code 的缩进。策略仍会统一文本编码和 `CRLF`/`CR` 换行，并拒绝
只包含空白字符的文档。所有输出 chunk 都至少包含一个非空白字符，并且在计入
配置的 overlap 后不超过 `chunkSize`。纯空白片段会在当前预算允许时附着到相邻
有效内容；如果首尾空白或超长空白无法在不产生纯空白、超预算 chunk 的前提下
附着，则会被丢弃。

这是项目明确采用的默认行为变更。相较于逐行裁剪空白的旧版本，它会改变 chunk
正文、边界、metadata 大小和 embedding 输入。升级后应清理持久化向量数据并
重新导入，不能混用两种行为生成的索引。对于必须保留旧有损规范化结果的应用，
必要的 opt-in 兼容模式仍然保留，可使用对应选项构造自定义策略：

```go
fixed := chunking.NewFixedSizeChunking(
    chunking.WithWhitespaceTrimming(),
)
recursive := chunking.NewRecursiveChunking(
    chunking.WithRecursiveWhitespaceTrimming(),
)
markdown := chunking.NewMarkdownChunking(
    chunking.WithMarkdownWhitespaceTrimming(),
)
```

通过 `knowledge.WithChunker` 传入实际使用的策略。每个兼容选项都会按
旧版本行为裁剪整个文档、每一行和保留的 chunk 边界。

文本分块策略会在调用 `Chunk` 时校验配置：`chunkSize` 必须大于 0，
`overlap` 必须位于 `[0, chunkSize)`。无效配置会返回
`ErrInvalidChunkSize`、`ErrInvalidOverlap` 或 `ErrOverlapTooLarge`，而不是
静默调整参数。

JSONChunking 会按确定顺序遍历对象字段，并按数值顺序遍历数组索引。当
字符串值连同 JSON path 无法放入一个分块时，策略会在 UTF-8 安全边界上
继续拆分。如果不可拆分的值连同路径仍然无法放入 byte 预算，chunking 会
返回错误，而不是输出 over-budget chunk。

可通过 `WithChunkSize` 和 `WithChunkOverlap` 调整默认策略的参数：

```go
parser := reader.Parser{Reader: textreader.New(reader.WithChunkSize(512), reader.WithChunkOverlap(64))}
```

### 整份文档分块

`WithChunker` 在解析后处理完整的 `extractor.Document`，默认每个非空布局块入库一次。解析器注册项上的 `Chunker` 优先于实例默认策略。使用 Reader 作为解析器时，传入 `reader.WithChunk(false)` 避免提前分块。

`chunking.Auto{}` 按标题组织段落，保留代码、表格、图片边界和页码。单块文本会尝试 JSON、Markdown、编号章节，剩余文本递归拆分。默认大小为 1024 个字符，JSON 按字节计算。无法满足 JSON 预算时回退到文本分块。需要严格的 JSON 输出时，显式使用 `NewJSONChunking`。

```go
parser := reader.Parser{Reader: textreader.New(reader.WithChunk(false))}
kb := knowledge.New(
    knowledge.WithKnowStore(db),
    knowledge.WithSearchScope(scope),
    knowledge.WithVectorStore(index),
    knowledge.WithChunker(chunking.Auto{}),
    knowledge.WithParsers([]knowledge.ParserBinding{{
        Key: "text", Parser: parser,
        Chunker: chunking.ParentChild{
            Parent: chunking.Auto{Size: 1600},
            Child: chunking.NewRecursiveChunking(
                chunking.WithRecursiveChunkSize(400),
                chunking.WithRecursiveOverlap(40),
            ),
        },
    }}),
)
```

父块仅在拆出多个子块时保存。子块继承父块的定位信息。宿主将已授权的范围传给 `WithSearchScope` 后，Search 回查可见分块并合并同一父块的命中。启用混合融合时在统一重排前合并，其他查询在检索器返回后合并。返回的 `chunk_id` 标识命中子块，`context_chunk_id` 标识实际正文。省略该选项时直接返回检索器结果。

### 表格、音频和视频分块

`Auto` 会在混合文档中识别结构化表格和连续的带时间戳片段。有场景或关键帧时使用视频规则，其余片段使用音频规则。使用 `Auto.Size` 作为字符预算，默认 1024。需要单独控制时可按解析器注册策略。

```go
knowledge.WithParsers([]knowledge.ParserBinding{
    {Key: "sheet", Parser: sheetParser, Chunker: chunking.Table{Size: 1024}},
    {Key: "audio", Parser: audioParser, Chunker: chunking.Audio{Duration: 30 * time.Second}},
    {Key: "video", Parser: videoParser, Chunker: chunking.Video{}},
})
```

- `Table` 读取 `extractor.Table.Rows`，以制表符分列。每块重复 `HeaderRows` 指定的表头，续表没有表头时沿用 `ContinuedFrom` 所指前表的表头。默认 1024 字符，含表头和分隔符。整行、跨行合并区域和只有 HTML 的表格可以超出预算。没有行结构的文本不会被猜测为表格。
- `Audio` 按时间排序，相邻同类片段累计到 30 秒或 800 字符时分组，单个片段保持完整。转录和声音事件分别成块。
- `Video` 每个明确的场景生成一块，合并与之有时间交集的转录、声音事件和关键帧描述。跨场景的语音会关联多个场景。没有场景边界或未被场景覆盖的片段按时间和字符预算聚合，默认值与 `Audio` 相同。明确的场景不受这两个预算限制。
- `ParentChild` 跳过表格和时间片段的二次文本切分。需要限制它们的大小时，请给父策略设置预算。

数据行的 `row_start`、`row_end` 是源布局块内从 1 开始的行号，含首尾，计入原表头行。页码和布局块 ID 在 `Locator.Pages` 中。单个区域可另带工作表名 `sheet_name` 和原始区域 `source_range`。

音视频解析器提供下列布局。每个片段使用原件时间轴上的毫秒区间 `[start_ms, end_ms)`，必须满足 `0 <= start_ms < end_ms`。分块策略只处理已有描述，不执行转录或抽帧。

```json
{"blocks":[
  {"id":"s1","type":"video_scene","start_ms":0,"end_ms":6000,"text":"Meeting"},
  {"id":"f1","type":"keyframe","start_ms":1000,"end_ms":1001,"text":"Budget chart"},
  {"id":"t1","type":"transcript","start_ms":1500,"end_ms":4000,"text":"Revenue grew","metadata":{"speaker_id":"A"}},
  {"id":"a1","type":"audio_event","start_ms":4500,"end_ms":4900,"text":"Applause","metadata":{"label":"applause"}}
]}
```

该样例产生一条覆盖 0 至 6000 毫秒的场景块。`Locator.StartMS` 与 `EndMS` 用于播放定位。`source_segment_ids` 关联原始片段，元数据按需记录 `scene_id`、`frame_ids`、`frame_timestamps_ms`、`speaker_ids` 和 `event_labels`。

### 自定义分块策略

自定义 `chunking.Strategy` 实现 `Chunk(context.Context, *extractor.Document) ([]store.ChunkSpec, error)`。结果按序从 0 编号，正文不能为空。子块的 `ParentIndex` 指向前面的 `store.ChunkTypeParent`。策略必须支持并发调用并保持输入不变。

原先只处理单段文本的 `Chunk(doc)` 迁移到 `chunking.Splitter.Split(doc)`，适用于 Reader 和子块拆分。固定、递归、Markdown 和 JSON 四种算法同时支持这两个接口。

#### FixedSizeChunking - 固定大小分块

在大小上限附近切分，并优先选择附近的换行、句子、标点或单词边界，同时支持 overlap：

```go
import (
    "github.com/aqcool/cool-agent-go/knowledge/chunking"
    "github.com/aqcool/cool-agent-go/knowledge"
)

// 创建固定大小分块策略
fixedChunking := chunking.NewFixedSizeChunking(
    chunking.WithChunkSize(512),   // 每块最大 512 个 Unicode rune
    chunking.WithOverlap(64),      // 最大重叠 64 个 Unicode rune
)

opt := knowledge.WithChunker(fixedChunking)
```

当输入中的每一行都是一条逻辑记录时，可以配置
`chunking.WithPreserveLines()`。能够放入当前新正文预算的完整行不会被
拆开；单行自身超预算时，才继续按句子、标点、空白和 UTF-8 安全的 rune
边界切分。CSVReader 默认启用这个选项。

#### RecursiveChunking - 递归分块

按分隔符层级递归拆分，尽量在自然边界处分割：

```go
import (
    "github.com/aqcool/cool-agent-go/knowledge/chunking"
    "github.com/aqcool/cool-agent-go/knowledge"
)

// 创建递归分块策略
recursiveChunking := chunking.NewRecursiveChunking(
    chunking.WithRecursiveChunkSize(512),   // 最大块大小
    chunking.WithRecursiveOverlap(64),      // 块间重叠
    // 自定义分隔符优先级（可选）
    chunking.WithRecursiveSeparators([]string{"\n\n", "\n", ". ", " "}),
)

opt := knowledge.WithChunker(recursiveChunking)
```

**分隔符优先级说明**：

1. `\n\n` - 优先按段落分割
2. `\n` - 其次按行分割
3. `. ` - 再按句子分割
4. ` ` - 按空格分割

递归分块会尝试使用更高优先级的分隔符，仅当分块仍超过最大大小时才使用下一级分隔符。若所有分隔符都无法将文本切分到 chunkSize 以内，则按 chunkSize 强制切分。

对于同一个超长逻辑块，内置文本策略会对小于一半 chunk budget 的尾块
进行重平衡。普通文本优先选择附近的自然边界；Markdown 长段落优先按
句子和标点，长表格与 fenced code block 优先按完整行切分；连续 token
找不到自然边界时，才回退到 UTF-8 安全的 rune 边界。重平衡不会跨越
Markdown 标题作用域或无关的结构化记录，因此语义完整的短章节仍可能
保留为较小的 chunk。


## 内容转换器与可选 Reader

```go
parser := reader.Parser{Reader: markdown.New(reader.WithTransformers(
    transform.NewCharFilter("\t"), transform.NewCharDedup(" ", "\n"),
))}
```

在 Reader 上配置分块前后的处理。使用 PDF 时显式导入 PDF Reader。将需要的解析器标识注册到消费端。

```go
import _ "github.com/aqcool/cool-agent-go/knowledge/document/reader/pdf"
```
