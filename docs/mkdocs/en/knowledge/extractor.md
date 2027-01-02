# Document parsing

[Runnable example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/features/extractor)

Use CoolDoc for local files. Call DocBolt or MinerU directly for native OCR, tasks and exports. Use `Parse` for a layout or `Convert` to reuse an existing result without running recognition again.

## Shared layout

```go
var parser extractor.Parser = docbolt.New(docbolt.WithEndpoint(endpoint))
// Alternatively, use mineru.New(mineru.WithEndpoint(endpoint)).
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

The caller closes the input and sets a context deadline. `Size` is optional and measured in bytes. DocBolt and MinerU default to `http://localhost:8000`. Configure a trusted service and transport with `WithEndpoint` and `WithHTTPClient`.

`extractor.Document` describes both paged documents and media. `Pages` records page dimensions, rotation, name and hidden state; `Media` records duration, display size, rotation, codecs, sample rate and channels; `Blocks` lists layout units in reading order with document-wide IDs. Each block uses unified `Locations` (`location.Span`) with a one-based page, normalized `[left, top, right, bottom]` box, original polygon, sheet `range`, and half-open time or byte intervals; fields for different axes may coexist. A page-only location is retained when dimensions are unknown. Tables retain HTML and display equations retain LaTeX.

## Local parsing with CoolDoc

The separate `github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc` module requires Go 1.26. [CoolDoc Go v1.8.0](https://github.com/aqcool/cool-doc-go/releases/tag/v1.8.0) selects a parser by filename extension for DOC, XLS, PPT, modern Office formats, CAD drawings, Markdown and more. Check support with `extractor.Supports(parser, ".doc")`. The `.json` extension accepts only the shared layout.

CoolDoc v1.8.0 removed PDF parsing and OCR. Raster images such as PNG and JPEG yield an image block with its position and no recognized text. Without `SaveAsset`, its URI is empty. Select DocBolt or MinerU for PDFs and OCR.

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

Supply an `extractor.AssetSaver` as `saveImage` to store each distinct embedded resource once per document. Omitting `SaveAsset` keeps the image blocks and positions but drops inline data. External URIs pass through without downloading. Call `cooldoc.Convert(ctx, result, saveImage)` to reuse a native layout.

The parser reads the input into memory with a default cap of 128 MiB. Format-specific limits also apply. The example limits the input to 64 MiB and individual embedded images to 4 MiB. Use `MaxCADPagePixels` and `MaxXLSXCells` to limit pixels per CAD page and cells per workbook. Cancellation can stop subsequent stages but cannot interrupt an active native parse.

## DocBolt

```go
client := docbolt.New(docbolt.WithEndpoint(endpoint))
page, err := client.Recognize(ctx, imageReader, docbolt.Options{Words: true})
if err != nil {
    return err
}
// page.Results contains native lines, words, confidence and pixel coordinates.
doc, err := docbolt.Convert([]docbolt.Page{*page})
```

- Image OCR supports `Recognize`, `RecognizeBase64`, `RecognizePixels` and `RecognizeBatch`. Check batch errors per image.
- Use `RecognizePDF` with `PDFOptions` for native pages, images or Markdown. Pass regular JSON pages to `docbolt.Convert(result.Pages)`. GPU deployments also support `Stream`, `Markdown` for images and `InferRegion` for tables or formulas. Check stream errors before converting out-of-order pages.
- Inspect a deployment with `Health`, `Live`, `Ready`, `Capabilities`, `Metrics` and CPU-only `Profile`.

`Parse` requires the layout model for paragraph aggregation. PDF parsing defaults to automatic per-page text layer or OCR selection. Enable optional table and formula backends with `WithParseOptions`. Plain OCR works independently. When image dimensions are absent the client tries registered Go image decoders, including JPEG, PNG and GIF. For other formats, register a decoder or supply page dimensions before conversion.

Set shared fields such as `Tables`, `Formulas` and `Text` inside `ParseOptions.Options`. The parser sets `Layout` and `Blocks` itself. Backend routing applies only to images.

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

Each complete table or formula appears once per region. Uncovered OCR lines are inserted by vertical position, preserving the relative order of paragraphs and of OCR lines. Where positions cannot be compared, existing order is retained.

## MinerU 4.1+

`Parse` uses [Tasks](https://opendatalab.github.io/MinerU/usage/tasks/) by default. It creates a manifest, uploads when needed, polls and downloads the archive. If the file is marked `waiting-file` without an upload URL, `Parse` returns an error before polling. The result ZIP and non-seekable input of unknown size use temporary files removed after use. For the standalone [file-parse service](https://opendatalab.github.io/MinerU/usage/file_parse/) use `mineru.WithFileParse()` and its endpoint, typically port 8003.

- Use `CreateTask`, `Upload`, `GetTask`, `WaitTask` and `CancelTask` for batch and URL inputs. Check each file for partial failure using status constants such as `mineru.StatusCompleted`. Canceling a context stops local polling. Use `CancelTask` for server cancellation.
- Use `FileInfo`, `FileContent` and `Download` for artifacts. Set `OutputFormats` on native requests for DOCX, HTML or LaTeX exports. The standalone service provides `ParseFile`, `FileStatus` and `FileResult`. Close returned streams.
- Inspect a deployment with `Health`, `Models`, `Model`, `Tiers` and `Usage`.

Pass a base URL without `/v1`. `WithAPIKey` authenticates same-origin requests. Use only trusted service links for uploads and downloads.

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

`Input.SaveAsset` is scoped to one document, so concurrent calls can use different storage destinations. The callback `saveImage(ctx, name, reader)` consumes the image before returning a persistent URI and error. Scope object names per document. Without it, local asset paths are omitted and image blocks retain their captions and positions.

For an existing ZIP, pass a `*zip.Reader` to `mineru.Convert(ctx, archive, saveImage, mineru.Limits{})`. The fourth argument is required. Use `mineru.Limits{}` for defaults. Conversion reads `structured_content.json` and preserves page numbers, captions, footnotes and explicit continuations. Once page numbers are validated, each image source is saved once per document.

`MaxPages` defaults to a maximum original page number of 1,000,000. `MaxContentBytes` and `MaxImageBytes` default to 128 MiB each for layout JSON and individual images. Nonpositive values keep the defaults.

## Source integration

The source selects a parser key for each original. Register the matching `extractor.Parser` on the consumer and configure splitting with `knowledge.WithChunker`. CoolDoc requires Go 1.26. Register DocBolt or MinerU separately for PDFs.

`code.Parser{}` accepts individual Go, Python and Protobuf files and trusted repository tar snapshots. Python requires a local interpreter. Pass CoolDoc to `Documents` to include documentation from the snapshot.

```go
docs := cooldoc.New()
knowledge.WithParsers([]knowledge.ParserBinding{
    {Key: "cooldoc", Parser: docs},
    {Key: "code", Parser: code.Parser{Documents: docs}},
})
```
