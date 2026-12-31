package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	pg "github.com/aqcool/cool-agent-go/knowledge/store/postgres"
)

func TestPurgeDeleted(t *testing.T) {
	db := openDB(t)
	s, err := pg.New(db)
	check(t, err)
	scope, other := base(t, s), base(t, s)
	add := func(scope store.Scope) int64 {
		item, err := s.CreateItem(ctx, scope, input("item"))
		check(t, err)
		_, err = s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{{Type: "text", Content: "one"}}, map[string]string{"layout": "layout.json"})
		check(t, err)
		return item.ID
	}
	first, second, third, foreign := add(scope), add(scope), add(scope), add(other)
	calls := map[int64]int{}
	retry := errors.New("retry")
	release := func(_ context.Context, item store.Item, chunks []store.Chunk) error {
		if item.Scope != scope || item.Artifacts["layout"] != "layout.json" || len(chunks) != 1 || chunks[0].ItemID != item.ID {
			t.Fatalf("unexpected release %+v, %+v", item, chunks)
		}
		calls[item.ID]++
		if item.ID == first && calls[first] == 1 {
			return retry
		}
		return nil
	}
	check(t, s.PurgeDeleted(ctx, scope, first, release))
	check(t, s.PurgeDeleted(ctx, scope, 0, release))
	check(t, s.DeleteItem(ctx, scope, first))
	wrong := store.Scope{TenantID: scope.TenantID + 1, KnowledgeID: scope.KnowledgeID}
	check(t, s.PurgeDeleted(ctx, wrong, first, release))
	check(t, s.PurgeDeleted(ctx, scope, 0, release))
	if len(calls) != 0 {
		t.Fatal("released a live or unauthorized target")
	}
	want(t, s.PurgeDeleted(ctx, scope, first, release), retry)
	check(t, s.PurgeDeleted(ctx, scope, first, release))
	check(t, s.PurgeDeleted(ctx, scope, first, release))
	_, err = s.GetItem(ctx, scope, second)
	check(t, err)
	check(t, s.DeleteKnowledge(ctx, scope))
	check(t, s.PurgeDeleted(ctx, wrong, 0, release))
	check(t, s.PurgeDeleted(ctx, scope, 0, release))
	check(t, s.PurgeDeleted(ctx, scope, 0, release))
	if calls[first] != 2 || calls[second] != 1 || calls[third] != 1 || len(calls) != 3 {
		t.Fatal(calls)
	}
	for _, table := range []string{"knowledge_item", "knowledge_chunk"} {
		var count int64
		check(t, db.Table(table).Where("knowledge_id = ?", scope.KnowledgeID).Count(&count).Error)
		if count != 0 {
			t.Fatalf("%s: %d rows left", table, count)
		}
	}
	page, err := s.ListChunks(ctx, other, foreign, store.Page{})
	check(t, err)
	if len(page.Rows) != 1 {
		t.Fatal("unrelated item changed")
	}
}
