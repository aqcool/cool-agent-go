# OCR extractors

Use a parser directly or register it with `knowledge.WithParser`. Each call reads one original and returns ordered `extractor.Block` values with one-based pages and `Locations` spans. Coordinates, when available, are page-relative normalized boxes and polygons in `Locations`; page sizes are stored in `Document.Pages` and provider extras remain in `Metadata`. Paddle uses Markdown only on pages without usable structured text. The caller owns the input stream.

```go
p := ocr.Paddle{
    Endpoint: endpoint,
    Model: model,
    Token: token,
    Client: httpClient,
    SelfHosted: true,
    Document: true,
}
opt := knowledge.WithParser("document", p)
```

- `Paddle` uses the official SDK by default. Set `SelfHosted` for PaddleX. Set `Document` for layout parsing.
- `Hunyuan` calls a chat completions endpoint. It returns line boxes by default or Markdown for an image in document mode.
- `Turbo` uses gRPC. Supply the features advertised by the service, including `grpc` and, for PDFs, `pdf`. Use `grpcs://` for TLS.

Pass a network-policy-aware HTTP client to Paddle and Hunyuan. The client controls timeouts and access to provider-supplied page images. Use a context deadline for the full operation. Image OCR accepts up to 64 MiB. PDF and document parsing accept up to 250 MiB.
