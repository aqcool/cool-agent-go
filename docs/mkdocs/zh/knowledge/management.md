# 知识库管理

宿主校验 `store.Scope`，通过 `knowledge.WithKnowStore(db)` 注入存储。来源处理器按实例注册。每次 [Add](index.md) 投递一个任务。目录或仓库可以产出多条知识。再次提交会追加知识，可能产生重复记录。

## 查看知识与修改元数据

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

元数据字段需在知识库中预先声明。用 `NextCursor` 读取后续页。修改元数据会保留分块，需要另行刷新外部索引。

## 失败恢复

任务状态由队列后端管理。知识状态 `ready` 表示数据库已提交分块，外部向量索引仍可能失败。使用知识 ID 投递 `worker.ItemIngest` 可以重写这些分块的索引。解析失败时，同一任务会按已存的解析器标识重新打开原件。之前成功的知识会保留。宿主管理原件与外部索引的保留周期。
