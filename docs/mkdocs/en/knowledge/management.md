# Knowledge Base Management

The host authorizes a `store.Scope` and injects the database with `knowledge.WithKnowStore(db)`. Source handlers are instance configuration. Each [Add](index.md) submits one task. A directory or repository can yield many items. Submitting it again appends items and can create duplicates.

## Inspect items and edit metadata

```go
items, err := db.ListItems(ctx, scope, store.ItemQuery{})
if err != nil { return err }
for _, item := range items.Rows {
    chunks, err := db.ListChunks(ctx, scope, item.ID, store.Page{WithTotal: true})
    if err != nil { return err }
    fmt.Println(item.ID, item.Title, item.ProcessStatus, chunks.Total)
}
updated, err := db.PatchMetadata(ctx, scope, itemID, store.MetadataPatch{
    Set: store.Metadata{"category": "documentation"},
})
```

Declare metadata fields in the knowledge schema first. Use `NextCursor` for further pages. Patching metadata leaves stored chunks intact. Refresh the external index separately.

## Recovery

Queue completion and item status are distinct. `ready` means the database committed the chunks. If vector indexing fails, enqueue `worker.ItemIngest` with the item ID to index the same chunks again. For an item that failed during parsing, the same task reopens its original and uses its saved parser key. Earlier items remain committed. The host controls retention of originals and external indexes.
