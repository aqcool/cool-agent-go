# Manage stored knowledge

Follow the [demo setup](../../README.md#environment) and set `OPENAI_API_KEY`.
From `examples/knowledge`, run `go run ./features/management -vectorstore inmemory`.

The demo submits two file URIs and waits for the Asynq consumer. It calls
`ListItems` and `ListChunks` in the new knowledge base, then patches the
category of the LLM document with `PatchMetadata`. The schema declares
`topic` and `category`. This patch only changes stored metadata. Enqueue
`worker.ItemIngest` to refresh the vector index after an edit.
