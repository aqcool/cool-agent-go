# Document Source Configuration

![Knowledge Chunking Viewer](../../assets/img/knowledge/chunk-viewer.png)

> **Example Code**: [examples/knowledge/sources](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources)

The source module provides various document source types, each supporting rich configuration options.

## Register and dispatch sources per instance

Register text, file, directory, URL, auto and repository handlers on the instance. Here `urlsource` aliases `knowledge/source/url`. The host authorizes `scope` and provides the store `db`, storage service `originals`, fetch callback `web.Fetch`, repository authorization callback `authorizeRepo` and three parsers. The selector uses the extension for plain text, HTML and PDF when the media type is unknown.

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

Configure the submitter and consumer as shown in [Knowledge processing tasks](index.md). For queued uploads, save the original first and pass its URI. Supply `ResolveRoot` on the consumer for directory and auto inputs. The low-level `DispatchSource` callback can inspect materials directly. It does not enqueue tasks or ingest items. The stream and filesystem examples below describe handler inputs only.

- `text.Input` requires a title and nonblank UTF-8 content. It defaults to `text/plain`. For Markdown, set `ContentType: "text/markdown"` and configure a route and parser for `.md`.
- For uploads, supply verified `Info` and a `Reader`. The handler calls `Select` before `Save`. The saver must consume the stream synchronously, check its size and contents, and return a durable URI and optional hash. The caller closes the stream.
- To reuse an original, supply only the `URI` and optional title and metadata. `Resolve` must authorize access in scope before returning file information and an optional hash. The handler skips saving.
- The host authorizes `dir.Input.Root` for this scope. Use `os.DirFS` only with trusted, stable directories. The handler scans one level by default, skips symlinks and special files, and uses relative paths as titles. It selects and saves one file at a time. The media type is `application/octet-stream`, so the saver must verify the contents. Errors or cancellation stop the scan and leave earlier deliveries intact.
- `urlsource.Input` accepts one HTTP(S) address without user information. Supply `Fetch(ctx, scope, target)` returning `(source.FileInfo, io.ReadCloser, error)`. The host authorizes the target and each redirect, bounds time and decoded size, and cleans up on failure. The handler strips the fragment, preserves the signed query and closes the stream after a successful fetch. It delivers a durable snapshot URI and leaves the source URL out of metadata.
- `auto.Input.Values` processes URLs, files, directories and plain text in order. Path detection is confined to the authorized `Root`. Omit it to disable filesystem access. Directory scans default to one level. Unmatched strings become plain text. A failure in a recognized source stops the batch.
- `repo.Handler.Authorize(ctx, scope, repository)` must approve the location, transport, revision and subdirectory before access. Allow only trusted, stable local trees and trusted remotes. Set `Dir` to read the working tree or `URL` for a temporary Git checkout. Commit takes precedence over Tag, then Branch. Recursive scans skip `.git` and use repository-relative titles. Filter by extension, directory name or filename suffix. Use `Snapshot: true` and `code.Parser` for cross-file AST and graph indexing.
- `Select` should return a registered key. Dispatch rejects unknown keys at delivery time, when the original may already have been saved.

`WithSourceHandlers` and `WithParsers` each accept a slice. Use `BindSource` to combine handlers with different input types in one slice. Each option takes a shallow copy. Empty slices leave existing registrations unchanged.

`DispatchSource` matches exact keys within the instance. Invalid input types, duplicate registrations, a missing store or an invalid scope prevent the handler from running. The callback receives each material and its selected parser in order. An unknown parser, callback error or cancellation stops dispatch. Handlers must check source content and access to originals. Dispatch does not parse, persist or enqueue materials.

### Feishu documents and Drive folders

Import `github.com/aqcool/cool-agent-go/knowledge/source/feishu`. The host supplies a Feishu adapter called `client` that authorizes every request in `scope`. Configure `selectParser` and `parsers` for `content.md` (`text/markdown`) and the attachment formats you accept.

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

Use `feishu.Input{FolderToken: folderToken}` to page through the immediate documents and files in a Drive folder. Specify exactly one target. For single documents, you can omit `ListFolder`.

- `ListFolder` returns one ordered page of `[]feishu.Entry` and the next page token. The first request uses an empty token. An empty response token ends pagination. Set either `DocumentID` or `OpenFile` on each entry. The host filters out subfolders and shortcuts and limits page counts.
- `ReadDocument` returns a `feishu.Document` with a title, UTF-8 Markdown and ordered attachment callbacks from one revision. The handler delivers the body before opening attachments, skipping blank bodies when attachments exist.
- `feishu.OpenFile` authorizes and downloads each file on demand, returning file information and a stream. The host limits download sizes and cleans up on failure. The handler closes successful streams. Each original gets its own parser selection and save operation. Errors and cancellation stop delivery. Earlier deliveries remain valid and rerunning an import may create duplicates.

## Supported Document Source Types

| Source Type | Description | Example |
|-------------|-------------|---------|
| **File Source (file)** | Single file processing | [Example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/file-source) |
| **Directory Source (dir)** | Batch directory processing | [Example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/directory-source) |
| **Repo Source (repo)** | Git repository / local repo directory | [AST Example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/ast) |
| **URL Source (url)** | Fetch content from web pages | [Example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/url-source) |
| **Auto Source (auto)** | Intelligent type detection | [Example](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/auto-source) |

See [code retrieval](code-rag.md) for repository snapshots and [filters](filter.md) for metadata.

## Chunking Strategy

> **Example Code**: [interactive chunking viewer](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/chunking) | [fixed-chunking](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/fixed-chunking) | [recursive-chunking](https://github.com/aqcool/cool-agent-go/tree/main/examples/knowledge/sources/recursive-chunking)

Chunking is the process of splitting long documents into smaller fragments, which is crucial for vector retrieval. The framework provides multiple built-in chunking strategies and supports custom strategies.

### Built-in Chunking Strategies

| Strategy | Description | Use Case |
|----------|-------------|----------|
| **FixedSizeChunking** | Size-bounded chunking with nearby natural boundaries | General text, simple and fast |
| **RecursiveChunking** | Recursive splitting and merging by separator hierarchy | Preserving semantic integrity |
| **MarkdownChunking** | Chunk by Markdown structure | Markdown documents (default) |
| **JSONChunking** | Chunk by JSON structure | JSON files (default) |

### Default Behavior

Most applications configure a Reader and do not need to construct a
strategy directly. The Reader selects the default behavior:

| Document type | Default Reader behavior |
|---------------|-------------------------|
| `.md`, `.markdown` | MarkdownChunking (heading levels H1→H6→paragraph→natural text boundary) |
| `.json` | JSONChunking (JSON structure) |
| `.txt`, `.text` | FixedSizeChunking with natural text boundaries |
| `.csv` | Line-preserving FixedSizeChunking; a record is split only when it exceeds the active new-content budget |
| `.pdf`, `.doc`, `.docx` | The optional format Reader uses FixedSizeChunking when its package is imported |
| `.proto` | ProtoReader creates AST entity chunks |
| `.go`, `.py` | The optional language Reader creates AST entity chunks when imported |

RecursiveChunking is available as an explicit custom strategy when
separator-aware plain-text splitting is preferred.

PDF, DOCX, Go, and Python Readers are opt-in packages. Import the Reader package
for the formats an application needs so it registers itself with the Reader
registry.

Python AST entity signatures and class skeletons preserve positional-only (`/`),
variadic, and keyword-only (`*`) parameters, including their annotations and
default values.

**Default Parameters**:

| Parameter | Default | Description |
|-----------|---------|-------------|
| ChunkSize | 1024 | Maximum Unicode runes for FixedSizeChunking, RecursiveChunking, and MarkdownChunking |
| JSON ChunkSize | 2000 | Maximum serialized bytes for JSONChunking |
| Overlap | 0 | Maximum overlapping Unicode runes between adjacent chunks |

> `overlap` only applies to FixedSizeChunking, RecursiveChunking, and MarkdownChunking. It is a maximum: the strategy may move the overlap start to a natural boundary or reduce it so the final chunk remains within `chunkSize`. A large overlap leaves less room for new content and produces more chunks. JSONChunking does not support overlap.

Overlap is the content shared by the end of one chunk and the beginning of the
next. It does not add separate overlap regions to both ends of a single chunk.

The implicit text-strategy overlap changed from `128` to `0`. This affects
knowledge bases created without an explicit overlap: chunk boundaries and
embedding inputs will change. To keep an overlapping window, configure the
desired value explicitly with `WithChunkOverlap` or the strategy-specific
overlap option, then re-ingest the affected documents. Because overlap now
counts inside `chunkSize`, even an explicit value of `128` may not reproduce
the old over-budget chunks byte for byte.

FixedSizeChunking, RecursiveChunking, and MarkdownChunking preserve leading and
trailing spaces and tabs in source lines by default. This keeps indentation in
Python, YAML, Makefiles, nested Markdown, and fenced code intact. The strategies
still normalize text encoding and `CRLF`/`CR` line endings, and reject documents
that contain only whitespace. Every emitted chunk contains at least one
non-whitespace character and stays within `chunkSize`, including configured
overlap. Whitespace-only fragments are attached to adjacent semantic content
when the active chunk budget permits. Leading, trailing, or unusually long
whitespace that cannot be attached without producing an empty or oversized
chunk is discarded.

This is an intentional default behavior change. It changes chunk content,
boundaries, metadata sizes, and embedding inputs compared with releases that
trimmed every line. Clear and re-ingest persistent vector data after upgrading;
do not mix chunks produced by the two behaviors. The opt-in compatibility mode
remains available for applications that must retain the previous lossy
normalization:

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

Pass the selected strategy through `knowledge.WithChunker`. Each option
trims the document, every line, and retained chunk boundaries as earlier
releases did.

The text strategies validate their configuration when `Chunk` is called:
`chunkSize` must be greater than zero, and `overlap` must be in
`[0, chunkSize)`. Invalid values return `ErrInvalidChunkSize`,
`ErrInvalidOverlap`, or `ErrOverlapTooLarge` instead of being adjusted
silently.

JSONChunking traverses object keys deterministically and array indices in
numeric order. When a string value cannot fit together with its JSON path, it
is split at UTF-8-safe boundaries. If an indivisible value plus its path cannot
fit within the byte budget, chunking returns an error instead of emitting an
over-budget chunk.

Adjust default strategy parameters via `WithChunkSize` and `WithChunkOverlap`:

```go
parser := reader.Parser{Reader: textreader.New(reader.WithChunkSize(512), reader.WithChunkOverlap(64))}
```

### Whole-document chunking

`WithChunker` processes a complete `extractor.Document` after parsing. By default each nonblank block becomes one chunk. A parser binding's `Chunker` overrides the instance default. Use `reader.WithChunk(false)` to avoid splitting input twice.

`chunking.Auto{}` groups paragraphs under headings and preserves code, table, image and page boundaries. It detects JSON, Markdown and numbered sections in single text blocks and recursively splits ordinary text. Size defaults to 1024 runes, or bytes for JSON. Auto falls back to text if JSON cannot fit the budget. Use `NewJSONChunking` for strict JSON output.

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

A parent is stored only for sections that produce multiple children. Children inherit the parent locator. With a host-authorized `WithSearchScope`, Search reads visible chunks and returns each parent once. Hybrid fusion merges children before reranking. Other searches merge them after the retriever returns. The matched child's ID remains in `chunk_id` and `context_chunk_id` identifies the returned text. Without the option, Search returns retriever results directly.

### Table, audio and video chunking

`Auto` handles structured tables and runs of timed blocks in mixed documents. It uses video rules when a run includes scenes or keyframes, and audio rules otherwise. The target is `Auto.Size` (1024 runes by default). For separate settings, bind strategies to parsers.

```go
knowledge.WithParsers([]knowledge.ParserBinding{
    {Key: "sheet", Parser: sheetParser, Chunker: chunking.Table{Size: 1024}},
    {Key: "audio", Parser: audioParser, Chunker: chunking.Audio{Duration: 30 * time.Second}},
    {Key: "video", Parser: videoParser, Chunker: chunking.Video{}},
})
```

- `Table` renders `extractor.Table.Rows` as tab-separated rows. It repeats the declared `HeaderRows` and inherits missing headers from an earlier table via `ContinuedFrom`. The 1024-rune default includes headers and separators. A row, a merged group or an HTML-only table can exceed that target. Plain text is not parsed into cells.
- `Audio` orders segments by time and groups consecutive segments of the same kind up to 30 seconds or 800 runes. Individual segments stay whole. Speech and audio events form separate groups.
- `Video` combines each explicit scene with overlapping transcripts, sound events and keyframe captions. Speech spanning a cut belongs to both scenes. Segments outside scenes use the same default time and size targets as `Audio`. Explicit scenes stay whole regardless of these targets.
- `ParentChild` leaves tables and timed chunks intact. Set their budgets on the parent strategy.

Data row numbers `row_start` and `row_end` are one-based, inclusive and relative to the source block, counting its original header rows. `Locator.Pages` holds pages and block IDs. A single region can also provide `sheet_name` and `source_range`.

Media parsers supply the layout below. Each interval uses milliseconds on the original timeline, with `0 <= start_ms < end_ms` and an exclusive end. Chunking consumes descriptions supplied by the parser. It performs no transcription or frame extraction.

```json
{"blocks":[
  {"id":"s1","type":"video_scene","start_ms":0,"end_ms":6000,"text":"Meeting"},
  {"id":"f1","type":"keyframe","start_ms":1000,"end_ms":1001,"text":"Budget chart"},
  {"id":"t1","type":"transcript","start_ms":1500,"end_ms":4000,"text":"Revenue grew","metadata":{"speaker_id":"A"}},
  {"id":"a1","type":"audio_event","start_ms":4500,"end_ms":4900,"text":"Applause","metadata":{"label":"applause"}}
]}
```

This example produces one scene covering 0 to 6000 milliseconds. Use `Locator.StartMS` and `EndMS` for playback. Metadata links the original `source_segment_ids` and records `scene_id`, `frame_ids`, `frame_timestamps_ms`, `speaker_ids` and `event_labels` when present.

### Custom Chunking Strategy

Implement `Chunk(context.Context, *extractor.Document) ([]store.ChunkSpec, error)` for a custom `chunking.Strategy`. Return nonblank chunks numbered consecutively from zero. Each `ParentIndex` must refer to an earlier `store.ChunkTypeParent`. Strategies must support concurrent calls and leave the input unchanged.

Migrate single-document `Chunk(doc)` calls to `chunking.Splitter.Split(doc)` for Readers and child splitting. Fixed, recursive, Markdown and JSON strategies implement both interfaces.

#### FixedSizeChunking - Fixed Size Chunking

Splits text near the size limit, preferring a nearby line, sentence,
punctuation, or word boundary, with optional overlap:

```go
import (
    "github.com/aqcool/cool-agent-go/knowledge/chunking"
    "github.com/aqcool/cool-agent-go/knowledge"
)

// Create fixed-size chunking strategy
fixedChunking := chunking.NewFixedSizeChunking(
    chunking.WithChunkSize(512),   // Max 512 Unicode runes per chunk
    chunking.WithOverlap(64),      // Max 64 Unicode runes of overlap
)

opt := knowledge.WithChunker(fixedChunking)
```

Use `chunking.WithPreserveLines()` when each input line is a logical record.
Complete lines are packed without splitting whenever they fit the active
new-content budget; an oversized line still falls back to sentence,
punctuation, whitespace, and UTF-8-safe rune boundaries. CSVReader enables this
option by default.

#### RecursiveChunking - Recursive Chunking

Recursively splits by separator hierarchy, preferring natural boundaries:

```go
import (
    "github.com/aqcool/cool-agent-go/knowledge/chunking"
    "github.com/aqcool/cool-agent-go/knowledge"
)

// Create recursive chunking strategy
recursiveChunking := chunking.NewRecursiveChunking(
    chunking.WithRecursiveChunkSize(512),   // Max chunk size
    chunking.WithRecursiveOverlap(64),      // Overlap between chunks
    // Custom separator priority (optional)
    chunking.WithRecursiveSeparators([]string{"\n\n", "\n", ". ", " "}),
)

opt := knowledge.WithChunker(recursiveChunking)
```

**Separator Priority Explanation**:

1. `\n\n` - First try to split by paragraph
2. `\n` - Then split by line
3. `. ` - Then split by sentence
4. ` ` - Split by space

Recursive chunking attempts to use higher priority separators, only using the next level separator when chunks still exceed the maximum size. If all separators fail to split text within chunkSize, it will force split by chunkSize.

For oversized logical blocks, the built-in text strategies rebalance a final
piece smaller than half the chunk budget. Plain text prefers nearby natural
boundaries; Markdown paragraphs prefer sentences and punctuation, while tables
and fenced code blocks prefer complete lines. An unbroken token falls back to a
UTF-8-safe rune boundary. Rebalancing does not cross Markdown heading scope or
unrelated structured records, so a complete short section may remain a small
chunk.

## Content transformers and optional readers

```go
parser := reader.Parser{Reader: markdown.New(reader.WithTransformers(
    transform.NewCharFilter("\t"), transform.NewCharDedup(" ", "\n"),
))}
```

Configure preprocessing and postprocessing on the reader. Import the PDF reader explicitly if needed. Register each parser key on the consumer.

```go
import _ "github.com/aqcool/cool-agent-go/knowledge/document/reader/pdf"
```
