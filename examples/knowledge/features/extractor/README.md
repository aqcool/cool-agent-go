# DocBolt and MinerU

Run these commands from this directory with a local file and the appropriate HTTP server. Each invocation sends the file to the selected endpoint. Use a trusted deployment for private documents.

```sh
# DocBolt native OCR, including word coordinates and confidence
go run . -engine ocr -endpoint http://localhost:8000 scan.png

# DocBolt layout (requires the layout model)
go run . -engine docbolt -endpoint http://localhost:8000 scan.pdf > layout.json

# MinerU 4.1+ API server (optional MINERU_API_KEY)
go run . -engine mineru -endpoint http://localhost:8000 report.pdf > layout.json

# Standalone MinerU file-parse server
go run . -engine mineru-file -endpoint http://localhost:8003 report.pdf > layout.json
```

The layout modes emit `extractor.Document`. The example leaves MinerU archive images unsaved. Pass a per-document `extractor.Input.SaveAsset` callback to write those files to your storage and return their URIs. The OCR mode returns the original DocBolt page and requires a single image.

To save extracted images in a document-specific location, reuse the client and pass a callback for each input. Here `saveImage` writes to your storage and returns a URI.

```go
client := mineru.New(
    mineru.WithEndpoint(endpoint),
    mineru.WithParseOptions(mineru.ParseOptions{OCRMode: "auto"}),
    mineru.WithLimits(mineru.Limits{MaxImageBytes: 64 << 20}),
)
doc, err := client.Parse(ctx, extractor.Input{
    Filename:  "report.pdf",
    Reader:    file,
    SaveAsset: saveImage,
})
```

To enable table recognition for layout parsing, use the shared DocBolt options.

```go
on := true
parser := docbolt.New(docbolt.WithParseOptions(docbolt.ParseOptions{
    Options: docbolt.Options{Tables: &on},
    DPI:     150,
}))
```

With a MinerU result ZIP already open as a `*zip.Reader`, call `mineru.Convert(ctx, archive, saveImage, mineru.Limits{})` to use the default limits and skip the HTTP request.
