# MinerU extraction

`mineru.New()` uses the Tasks API. Select the deployment protocol when constructing the client. The last protocol option wins.

| Option | Request | Result |
| --- | --- | --- |
| Default | Tasks API | Structured content |
| `WithFileParse()` | `/v1/file_parse` | Structured content |
| `WithLegacyFileParse(backend)` | `/file_parse` | Content-list ZIP |
| `WithBatchUpload(model)` | `/api/v4/file-urls/batch` | Signed upload and content-list ZIP |

Use `WithEndpoint` for the service root and `WithAPIKey` for its token. Pass a policy-aware client via `WithHTTPClient` for deployments that restrict outbound hosts, including signed storage URLs.

The two content-list protocols accept one original up to 250 MiB and a ZIP up to 100 MiB with at most 4096 entries. They prefer the page-oriented v2 list, then the flat list, and use Markdown when there are no readable blocks. Batch uploads require an API key and have a 30-minute deadline unless the caller cancels sooner.
