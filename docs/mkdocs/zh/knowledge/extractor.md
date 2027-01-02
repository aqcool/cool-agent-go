# 文档解析

[完整示例](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/extractor)

CoolDoc 在本地解析文件。DocBolt 和 MinerU 提供 HTTP 客户端，支持独立调用。只需要 OCR、导出文件或查询任务时，可以直接使用原生方法。要做知识库分块时，用 `Parse` 获取布局。已有原生结果也可以调用 `Convert`，无需重复识别。

## 统一布局

```go
var parser extractor.Parser = docbolt.New(docbolt.WithEndpoint(endpoint))
// 也可以使用 mineru.New(mineru.WithEndpoint(endpoint))。
doc, err := parser.Parse(ctx, extractor.Input{
    Filename:    "archive.pdf",
    ContentType: "application/pdf",
    Reader:      file,
})
if err != nil {
    return err
}
return json.NewEncoder(output).Encode(doc)
```

调用方打开和关闭原件，通过 context 设置截止时间。`Size` 是可选的原件字节数。DocBolt 和 MinerU 的默认根地址均为 `http://localhost:8000`，可通过 `WithEndpoint` 和 `WithHTTPClient` 指定可信服务与传输策略。

`extractor.Document` 同时描述文档和媒体：`Pages` 保存页面宽高、旋转、名称与隐藏标记，`Media` 保存媒体时长、显示尺寸、旋转、编码、采样率和声道数，`Blocks` 按阅读顺序排列且 ID 在文档内唯一。每个块通过统一的 `Locations`（`location.Span`）定位，包含页码、归一化边界框 `[left, top, right, bottom]`、原始多边形、单元格 `range` 以及半开的时间或字节区间；不同类型的字段可以同时存在。无法确定尺寸时保留页码位置。表格保留 HTML，独立公式保留 LaTeX。

## CoolDoc 本地解析

独立模块 `github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc` 使用 Go 1.26。按文件名扩展名调用 [CoolDoc Go v1.8.0](https://github.com/aqcool/cool-doc-go/releases/tag/v1.8.0) 解析 DOC、XLS、PPT、新版 Office、CAD、Markdown 等文件。可通过 `extractor.Supports(parser, ".doc")` 查询支持情况。`.json` 仅用于读取统一布局。

CoolDoc v1.8.0 已移除 PDF 解析和 OCR。解析 PNG、JPEG 等图片时只返回图片块和位置，省略 `SaveAsset` 后图片块没有 URI。需要解析 PDF 或识别扫描件文字时，请直接选择 DocBolt 或 MinerU。

```go
parser := cooldoc.New(cooldoc.WithParseOptions(cooldoc.ParseOptions{
    MaxFileBytes:  64 << 20,
    MaxImageBytes: 4 << 20,
}))
doc, err := parser.Parse(ctx, extractor.Input{
    Filename:  "report.doc",
    Reader:    file,
    SaveAsset: saveImage,
})
```

`saveImage` 是调用方提供的 `extractor.AssetSaver`。同一份文档中相同的内嵌资源只保存一次。省略 `SaveAsset` 时保留图片块和位置，去掉内嵌数据。外部 URI 原样保留，不会主动下载。已有原生布局时可直接调用 `cooldoc.Convert(ctx, result, saveImage)`。

解析前会把原件读入内存，默认最多读取 128 MiB，各格式另有自身限制。上例限制原件为 64 MiB、单张内嵌图片为 4 MiB。可用 `MaxCADPagePixels` 和 `MaxXLSXCells` 分别限制 CAD 单页像素数和工作簿单元格总数。取消请求可以阻止后续步骤，无法中断正在执行的原生解析。

## DocBolt

```go
client := docbolt.New(docbolt.WithEndpoint(endpoint))
page, err := client.Recognize(ctx, imageReader, docbolt.Options{Words: true})
if err != nil {
    return err
}
// page.Results 保留行、词、置信度和像素四边形。
doc, err := docbolt.Convert([]docbolt.Page{*page})
```

| 用途 | 方法 |
|---|---|
| 单图、Base64、像素、批量 OCR | `Recognize`、`RecognizeBase64`、`RecognizePixels`、`RecognizeBatch` |
| PDF、逐页流式识别 | `RecognizePDF`、`Stream` |
| 图片 Markdown、区域表格或公式 | `Markdown`、`InferRegion` |
| 服务探测 | `Health`、`Live`、`Ready`、`Capabilities`、`Metrics`、`Profile` |

`Parse` 请求段落聚合，需要服务启用布局模型。PDF 默认按页自动选择文本层或 OCR。表格和公式后端启用后，可通过 `WithParseOptions` 设置 `Tables` 与 `Formulas`。普通 OCR 可以独立使用，不要求加载布局模型。

构造 `ParseOptions` 时，把 `Tables`、`Formulas`、`Text` 等通用参数放进 `Options`。`Parse` 自行设置 `Layout` 和 `Blocks`，表格和公式的后端路由只用于图片。

```go
on := true
parser := docbolt.New(
    docbolt.WithEndpoint(endpoint),
    docbolt.WithParseOptions(docbolt.ParseOptions{
        Options: docbolt.Options{Tables: &on},
        DPI:     150,
    }),
)
```

原生 PDF 可设置 `PDFOptions.Markdown`、`AsPages` 或 `Images` 导出其他产物。要转换布局，使用普通 JSON 结果并传入 `docbolt.Convert(result.Pages)`。流式识别、图片 Markdown 和区域推理依赖 GPU 服务。收到乱序页面时，先检查 `Stream` 的返回错误，再转换收集的页面。批量请求要逐项检查 `Errors`。

单图接口缺少尺寸时，客户端使用 Go 已注册的图片解码器读取图像头，内置 JPEG、PNG 和 GIF。其他格式可由应用注册解码器，或在调用 `Convert` 前填入 `Page.Width` 与 `Page.Height`。

同一个区域中的完整表格或公式只输出一次。段落没有覆盖的 OCR 行会按纵坐标插入，保留段落和文字行各自的阅读顺序。无法比较位置时保留已有顺序。

## MinerU 4.1+

`Parse` 默认连接 [Tasks 服务](https://opendatalab.github.io/MinerU/usage/tasks/)，依次提交清单、按需上传、轮询并下载 ZIP。若文件状态为 `waiting-file` 却没有上传地址，`Parse` 会直接报错，避免无效轮询。原件无法定位且未知大小时会暂存到临时文件。结果 ZIP 也使用临时文件，转换结束自动清理。独立部署的 [file-parse 服务](https://opendatalab.github.io/MinerU/usage/file_parse/) 使用 `mineru.WithFileParse()`，端口通常是 8003。

| 用途 | 方法 |
|---|---|
| 原生批量、URL 输入、取消 | `CreateTask`、`Upload`、`GetTask`、`WaitTask`、`CancelTask` |
| 文件及导出产物 | `FileInfo`、`FileContent`、`Download` |
| 独立单文件服务 | `ParseFile`、`FileStatus`、`FileResult` |
| 服务信息 | `Health`、`Models`、`Model`、`Tiers`、`Usage` |

传入服务根地址，不含 `/v1`。通过 `WithAPIKey` 设置同源令牌。仅对服务返回的上传和下载地址使用 `Upload` 和 `Download`。任务可能部分成功，逐项检查 `Task.Files`，例如 `file.Status == mineru.StatusCompleted`。取消 context 仅停止本地等待。要取消服务端任务，使用任务 ID 调用 `CancelTask`。原生附件的读取流由调用方关闭。

```go
client := mineru.New(
    mineru.WithEndpoint(endpoint),
    mineru.WithParseOptions(mineru.ParseOptions{Tier: "standard"}),
    mineru.WithLimits(mineru.Limits{MaxImageBytes: 64 << 20}),
)
doc, err := client.Parse(ctx, extractor.Input{
    Filename:  "report.pdf",
    Reader:    file,
    SaveAsset: saveImage,
})
```

`Input.SaveAsset` 只对当前文档生效，同一客户端可并发使用不同的保存函数。`saveImage(ctx, name, reader)` 在返回前保存图片并返回持久 URI 和错误。业务端负责给不同文档分配独立的存储路径。不传回调时，保留图片块、图注和位置，省略 ZIP 内的临时地址。

已有默认格式的 ZIP 时调用 `mineru.Convert(ctx, archive, saveImage, mineru.Limits{})`，其中 `archive` 是 `*zip.Reader`。第四个参数必填，传 `mineru.Limits{}` 使用默认值。转换读取 `structured_content.json`，保留原文页码、图注、脚注和明确的续段关系。页码检查通过后，同一文档内相同的图片来源只保存一次。

`MaxPages` 默认限制原文页码为 100 万，`MaxContentBytes` 和 `MaxImageBytes` 分别限制布局 JSON 和单张图片大小，默认各为 128 MiB。非正值沿用默认值。

只需要 DOCX、HTML、LaTeX 等原生导出时，通过原生请求设置 `OutputFormats`。

## 与 Source 的关系

Source 为每份原件选择解析器标识。消费端注册对应的 `extractor.Parser`，通过 `knowledge.WithChunker` 指定分块策略。CoolDoc 需要 Go 1.26。解析 PDF 时请单独注册 DocBolt 或 MinerU。

`code.Parser{}` 支持 Go、Python、Protobuf 单文件和可信仓库的 tar 快照。Python 需要本机解释器。快照包含说明文档时，把 CoolDoc 传给 `Documents`。

```go
docs := cooldoc.New()
knowledge.WithParsers([]knowledge.ParserBinding{
    {Key: "cooldoc", Parser: docs},
    {Key: "code", Parser: code.Parser{Documents: docs}},
})
```
