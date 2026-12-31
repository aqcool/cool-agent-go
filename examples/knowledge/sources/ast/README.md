# Repository and Proto ingestion

Follow the [demo setup](../../README.md#environment). The example submits a
trusted GitHub repository and a local Proto directory as two source tasks.
The repository handler saves one tar snapshot containing Go files, module
descriptors and Markdown. The registered Go parser resolves symbols across
files. The directory handler sends individual originals to the Proto reader.
After consumption, the example prints and dumps chunks read from Store.

## Usage

```bash
export OPENAI_API_KEY=sk-xxxx
export OPENAI_BASE_URL=https://api.openai.com/v1
export MODEL_NAME=deepseek-v4-flash
go run main.go

# force mock embedder for chunk preview without real embeddings
go run main.go -embedder mock

# require real OpenAI embeddings
go run main.go -embedder openai

# or customize the dump directory
mkdir -p /tmp/ast-demo-output
go run main.go -dumpdir /tmp/ast-demo-output
```

The default dump directory is `chunked/repo-source/`. The example groups
chunks by repository-relative path or item title.

The `-embedder` option controls embedding behavior.

- `auto`: use OpenAI when `OPENAI_API_KEY` is available, otherwise fall back to mock
- `mock`: always use the in-process mock embedder
- `openai`: require a real OpenAI embedder

When using the mock embedder, semantic similarity is **not reliable**, but AST parsing, chunk generation, metadata extraction, repository loading, and dump output are still valid. This makes it suitable for previewing chunking behavior locally.

## Related Examples

- [auto-source](../auto-source/) - Mixed content types (text, file, URL)
- [file-source](../file-source/) - Basic file source usage
- [directory-source](../directory-source/) - Directory source with recursive loading
