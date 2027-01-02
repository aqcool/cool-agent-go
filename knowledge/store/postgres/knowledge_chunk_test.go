package postgres_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	pg "github.com/aqcool/cool-agent-go/knowledge/store/postgres"
	"gorm.io/gorm"
)

func checkPreview(t *testing.T, s *pg.Store, scope store.Scope, itemID int64, expected []store.Chunk) {
	t.Helper()
	page, err := s.ListChunks(ctx, scope, itemID, store.Page{WithTotal: true})
	check(t, err)
	if !reflect.DeepEqual(page.Rows, expected) || page.Total == nil || *page.Total != int64(len(expected)) {
		t.Fatal(page)
	}
}

func TestReplaceChunks(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("正文"))
	check(t, err)
	other, err := s.CreateItem(ctx, scope, input("另一件"))
	check(t, err)
	parent := 0
	specs := []store.ChunkSpec{
		{Type: "text", Content: "旧正文"},
		{Type: "text", Index: 1, ParentIndex: &parent, Status: store.StatusDisabled},
	}
	original, err := s.ReplaceChunks(ctx, scope, item.ID, specs, nil)
	check(t, err)
	if original[0].Status != store.StatusEnabled || original[1].Status != store.StatusDisabled {
		t.Fatal(original)
	}
	keep, err := s.ReplaceChunks(ctx, scope, other.ID, specs[:1], nil)
	check(t, err)
	_, err = s.ReplaceChunks(ctx, base(t, s), item.ID, specs, nil)
	want(t, err, store.ErrNotFound)
	ready, err := s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Set: store.Metadata{"year": 2000}})
	check(t, err)
	if ready.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(ready)
	}
	for _, invalid := range [][]store.ChunkSpec{
		nil, {{Index: -1}}, specs[1:], {specs[0], specs[0]},
		{{Type: "text", ParentIndex: &parent}},
		{{Type: "text", Status: store.ProcessStatusPending}},
	} {
		_, err = s.ReplaceChunks(ctx, scope, item.ID, invalid, nil)
		want(t, err, store.ErrInvalid)
	}
	hits, err := s.GetChunks(ctx, scope, []int64{original[1].ID, original[0].ID})
	check(t, err)
	if len(hits) != 1 || hits[0].ID != original[0].ID {
		t.Fatal(hits)
	}
	page, err := s.ListChunks(ctx, scope, item.ID, store.Page{WithTotal: true, Limit: 1})
	check(t, err)
	if *page.Total != 2 || page.NextCursor == "" {
		t.Fatal(page)
	}
	children, err := s.ListChunks(ctx, scope, item.ID, store.Page{Cursor: page.NextCursor})
	check(t, err)
	if len(children.Rows) != 1 || children.Rows[0].Index != 1 || children.Rows[0].Status != store.StatusDisabled ||
		children.Rows[0].ParentIndex == nil || *children.Rows[0].ParentIndex != parent {
		t.Fatal(children)
	}
	ready.URI = "/data/updated.txt"
	ready.ContentHash = "updated"
	updated, err := s.UpdateItem(ctx, scope, item.ID, ready.ItemSpec)
	check(t, err)
	if updated.ItemSpec != ready.ItemSpec || updated.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(updated)
	}
	hits, err = s.GetChunks(ctx, scope, []int64{original[0].ID})
	check(t, err)
	if len(hits) != 1 || hits[0].ID != original[0].ID {
		t.Fatal("仅更新知识内容不应影响原分块检索")
	}
	next, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{{Type: "text", Content: "新正文"}}, nil)
	check(t, err)
	_, err = s.ListChunks(ctx, scope, item.ID, store.Page{Cursor: page.NextCursor})
	want(t, err, store.ErrConflict)
	hits, err = s.GetChunks(ctx, scope, []int64{original[0].ID, next[0].ID, keep[0].ID})
	check(t, err)
	if len(hits) != 2 || hits[0].Content != "新正文" || hits[1].ItemID != other.ID {
		t.Fatal(hits)
	}
	_, err = s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusFailed)
	check(t, err)
	hits, err = s.GetChunks(ctx, scope, []int64{next[0].ID})
	check(t, err)
	if len(hits) != 0 {
		t.Fatal("处理失败的知识仍可检索")
	}
	checkPreview(t, s, scope, item.ID, next)
}

func TestChunkReader(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("分块预览"))
	check(t, err)
	other, err := s.CreateItem(ctx, scope, input("其他知识"))
	check(t, err)
	parent := 0
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{
		{Type: "text", Content: "根"},
		{Index: 1, Type: "text", Content: "子一", ParentIndex: &parent, Status: store.StatusDisabled},
		{Index: 2, Type: "text", Content: "子二", ParentIndex: &parent},
	}, nil)
	check(t, err)
	otherChunks, err := s.ReplaceChunks(ctx, scope, other.ID, []store.ChunkSpec{{Type: "text", Content: "其他"}}, nil)
	check(t, err)

	got, err := s.GetChunk(ctx, scope, chunks[1].ID)
	check(t, err)
	if !reflect.DeepEqual(*got, chunks[1]) || got.Status != store.StatusDisabled {
		t.Fatal(got)
	}
	_, err = s.GetChunk(ctx, scope, 0)
	want(t, err, store.ErrNotFound)
	_, err = s.GetChunk(ctx, base(t, s), chunks[0].ID)
	want(t, err, store.ErrNotFound)

	all, err := s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID, Page: store.Page{WithTotal: true}})
	check(t, err)
	if !reflect.DeepEqual(all.Rows, chunks) || all.Total == nil || *all.Total != 3 {
		t.Fatal(all)
	}
	roots, err := s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID, RootOnly: true, Page: store.Page{WithTotal: true}})
	check(t, err)
	if !reflect.DeepEqual(roots.Rows, chunks[:1]) || roots.Total == nil || *roots.Total != 1 {
		t.Fatal(roots)
	}
	children, err := s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID, ParentID: chunks[0].ID, Page: store.Page{WithTotal: true}})
	check(t, err)
	if !reflect.DeepEqual(children.Rows, chunks[1:]) || children.Total == nil || *children.Total != 2 {
		t.Fatal(children)
	}
	empty, err := s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID, ParentID: chunks[1].ID, Page: store.Page{WithTotal: true}})
	check(t, err)
	if len(empty.Rows) != 0 || empty.Total == nil || *empty.Total != 0 {
		t.Fatal(empty)
	}
	page, err := s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID, ParentID: chunks[0].ID, Page: store.Page{Limit: 1, WithTotal: true}})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].ID != chunks[1].ID || page.Total == nil || *page.Total != 2 || page.NextCursor == "" {
		t.Fatal(page)
	}
	next, err := s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID, ParentID: chunks[0].ID, Page: store.Page{Limit: 1, Cursor: page.NextCursor}})
	check(t, err)
	if len(next.Rows) != 1 || next.Rows[0].ID != chunks[2].ID || next.NextCursor != "" {
		t.Fatal(next)
	}
	for _, invalid := range []store.ChunkQuery{
		{ItemID: item.ID, ParentID: -1},
		{ItemID: item.ID, ParentID: chunks[0].ID, RootOnly: true},
	} {
		_, err = s.QueryChunks(ctx, scope, invalid)
		want(t, err, store.ErrInvalid)
	}
	for _, missing := range []store.ChunkQuery{
		{ItemID: item.ID, ParentID: otherChunks[0].ID},
		{ItemID: int64(1) << 62},
	} {
		_, err = s.QueryChunks(ctx, scope, missing)
		want(t, err, store.ErrNotFound)
	}
	_, err = s.QueryChunks(ctx, base(t, s), store.ChunkQuery{ItemID: item.ID})
	want(t, err, store.ErrNotFound)

	check(t, s.DeleteItem(ctx, scope, item.ID))
	_, err = s.GetChunk(ctx, scope, chunks[1].ID)
	want(t, err, store.ErrNotFound)
	_, err = s.QueryChunks(ctx, scope, store.ChunkQuery{ItemID: item.ID})
	want(t, err, store.ErrNotFound)
}

func TestSetChunkStatus(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("分块启停"))
	check(t, err)
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{
		{Type: "text", Content: "甲"}, {Index: 1, Type: "text", Content: "乙"},
	}, nil)
	check(t, err)
	id := chunks[0].ID
	for _, status := range []string{"", store.ProcessStatusPending} {
		_, err = s.SetChunkStatus(ctx, scope, id, status)
		want(t, err, store.ErrInvalid)
	}
	_, err = s.SetChunkStatus(ctx, base(t, s), id, store.StatusDisabled)
	want(t, err, store.ErrNotFound)
	for i := 0; i < 2; i++ {
		chunk, err := s.SetChunkStatus(ctx, scope, id, store.StatusDisabled)
		check(t, err)
		if chunk.ID != id || chunk.Status != store.StatusDisabled || chunk.Content != "甲" {
			t.Fatal(chunk)
		}
	}
	page, err := s.ListChunks(ctx, scope, item.ID, store.Page{})
	check(t, err)
	if len(page.Rows) != 2 || page.Rows[0].Status != store.StatusDisabled {
		t.Fatal(page.Rows)
	}
	hits, err := s.GetChunks(ctx, scope, []int64{id, chunks[1].ID})
	check(t, err)
	if len(hits) != 1 || hits[0].ID != chunks[1].ID {
		t.Fatal(hits)
	}
	_, err = s.SetChunkStatus(ctx, scope, id, store.StatusEnabled)
	check(t, err)
	hits, err = s.GetChunks(ctx, scope, []int64{chunks[1].ID, id, chunks[1].ID})
	check(t, err)
	if len(hits) != 2 || hits[0].ID != chunks[1].ID || hits[1].ID != id {
		t.Fatal(hits)
	}
	check(t, s.DeleteItem(ctx, scope, item.ID))
	_, err = s.ListChunks(ctx, scope, item.ID, store.Page{})
	want(t, err, store.ErrNotFound)
	_, err = s.SetChunkStatus(ctx, scope, id, store.StatusDisabled)
	want(t, err, store.ErrNotFound)
}

func TestConcurrentReplaceChunks(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("并发替换"))
	check(t, err)
	// 两次替换在知识记录的行锁下串行完成，最终分块只能来自同一次写入。
	done := make(chan error, 2)
	for _, text := range []string{"甲", "乙"} {
		go func(content string) {
			_, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{
				{Type: "text", Content: content}, {Index: 1, Type: "text", Content: content},
			}, nil)
			done <- err
		}(text)
	}
	check(t, <-done)
	check(t, <-done)
	page, err := s.ListChunks(ctx, scope, item.ID, store.Page{})
	check(t, err)
	if len(page.Rows) != 2 || page.Rows[0].Content != page.Rows[1].Content {
		t.Fatal(page)
	}
}

func TestChunkIDCollisionRollsBack(t *testing.T) {
	db := openDB(t)
	backend, err := pg.New(db)
	check(t, err)
	scope := base(t, backend)
	item, err := backend.CreateItem(ctx, scope, input("重复主键"))
	check(t, err)
	artifacts := map[string]string{"layout": fmt.Sprintf("%d/%d/layout.json", scope.TenantID, scope.KnowledgeID)}
	old, err := backend.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{{Type: "text", Content: "原分块"}}, artifacts)
	check(t, err)
	batch := make([]store.ChunkSpec, 501)
	for i := range batch {
		batch[i] = store.ChunkSpec{Index: i, Type: "text"}
	}
	var next int64
	s, err := pg.New(db, pg.WithIDGenerator(func(context.Context) (int64, error) {
		next++
		return (next-1)%500 + 1, nil
	}))
	check(t, err)
	_, err = s.ReplaceChunks(ctx, scope, item.ID, batch, nil)
	want(t, err, store.ErrConflict)
	page, err := backend.ListChunks(ctx, scope, item.ID, store.Page{WithTotal: true})
	check(t, err)
	saved, err := backend.GetItem(ctx, scope, item.ID)
	check(t, err)
	if *page.Total != 1 || !reflect.DeepEqual(page.Rows, old) ||
		saved.ProcessStatus != store.ProcessStatusReady || !reflect.DeepEqual(saved.Artifacts, artifacts) {
		t.Fatalf("第二批写入失败后旧数据未恢复 %v %v", page, saved)
	}
}

func TestSearchChunks(t *testing.T) {
	db := openDB(t)
	s, err := pg.New(db)
	check(t, err)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("资料"))
	check(t, err)
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{
		{Index: 0, Content: "大数据治理与档案管理"},
		{Index: 1, Content: "档案档案档案"},
		{Index: 2, Content: "档案档案档案档案", Status: store.StatusDisabled},
		{Index: 3, Content: "档，案 PostgreSQL17"},
		{Index: 4, Type: store.ChunkTypeParent, Content: "档案档案档案档案"},
	}, nil)
	check(t, err)

	// Existing chunks must become searchable without re-ingestion.
	ddl, err := os.ReadFile("migrations/003_fulltext.sql")
	check(t, err)
	check(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(ddl)).Error }))

	_, err = s.SearchChunks(ctx, scope, "  ", 10)
	want(t, err, store.ErrInvalid)
	_, err = s.SearchChunks(ctx, scope, "档案", 0)
	want(t, err, store.ErrInvalid)
	checkPreview(t, s, scope, item.ID, chunks)
	parents, err := s.GetChunks(ctx, scope, []int64{chunks[4].ID})
	check(t, err)
	if len(parents) != 1 || parents[0].Type != store.ChunkTypeParent {
		t.Fatal(parents)
	}
	hits, err := s.SearchChunks(ctx, scope, "档案", 10)
	check(t, err)
	if len(hits) != 2 || hits[0].ID != chunks[1].ID || hits[1].ID != chunks[0].ID ||
		hits[0].Score <= hits[1].Score || hits[1].Score <= 0 {
		t.Fatal(hits)
	}
	hits, err = s.SearchChunks(ctx, scope, "档案", 1)
	check(t, err)
	if len(hits) != 1 || hits[0].ID != chunks[1].ID {
		t.Fatal(hits)
	}
	hits, err = s.SearchChunks(ctx, scope, "不存在 | !postgresql17", 10)
	check(t, err)
	if len(hits) != 1 || hits[0].ID != chunks[3].ID {
		t.Fatal(hits)
	}

	empty := func(scope store.Scope, text string) {
		t.Helper()
		got, err := s.SearchChunks(ctx, scope, text, 10)
		check(t, err)
		if len(got) != 0 {
			t.Fatal(got)
		}
	}
	empty(scope, "' & ! | :*")
	empty(store.Scope{TenantID: 2, KnowledgeID: scope.KnowledgeID}, "档案")
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	check(t, err)
	empty(scope, "档案")
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusEnabled)
	check(t, err)
	_, err = s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{{Content: "新版正文"}, {Index: 1, Content: "新版正文"}}, nil)
	check(t, err)
	empty(scope, "档案")
	hits, err = s.SearchChunks(ctx, scope, "新版", 10)
	check(t, err)
	if len(hits) != 2 || hits[0].Score != hits[1].Score || hits[0].ID >= hits[1].ID {
		t.Fatal(hits)
	}
	check(t, s.DeleteKnowledge(ctx, scope))
	empty(scope, "新版")
}

func TestGetChunkParents(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	parent := 0
	makeChunks := func(title string) []store.Chunk {
		item, err := s.CreateItem(ctx, scope, input(title))
		check(t, err)
		rows, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{
			{Type: store.ChunkTypeParent, Content: title},
			{Index: 1, Type: "text", ParentIndex: &parent, Content: "first"},
			{Index: 2, Type: "text", ParentIndex: &parent, Content: "second"},
		}, nil)
		check(t, err)
		return rows
	}
	a, b := makeChunks("one"), makeChunks("two")
	ids := []int64{a[1].ID, a[2].ID, b[1].ID}
	_, err := s.SetChunkStatus(ctx, scope, b[1].ID, store.StatusDisabled)
	check(t, err)
	got, err := s.GetChunkParents(ctx, scope, ids)
	check(t, err)
	if len(got) != 1 || got[0].ID != a[0].ID {
		t.Fatal(got)
	}
	_, err = s.SetChunkStatus(ctx, scope, a[0].ID, store.StatusDisabled)
	check(t, err)
	got, err = s.GetChunkParents(ctx, scope, ids)
	check(t, err)
	if len(got) != 0 {
		t.Fatal(got)
	}
}
