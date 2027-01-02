package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	pg "github.com/aqcool/cool-agent-go/knowledge/store/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var ctx = context.Background()

// 每个测试只创建和清理自己的独立数据库模式，避免相互干扰。
func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("KNOWLEDGE_TEST_DSN")
	if dsn == "" {
		t.Skip("set KNOWLEDGE_TEST_DSN to a PostgreSQL test database")
	}
	connect := func(dsn string) *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		check(t, err)
		sqlDB, err := db.DB()
		check(t, err)
		t.Cleanup(func() { sqlDB.Close() })
		return db
	}
	admin := connect(dsn)
	name := fmt.Sprintf("knowledge_test_%d", time.Now().UnixNano())
	check(t, admin.Exec("CREATE SCHEMA "+name).Error)
	t.Cleanup(func() { check(t, admin.Exec("DROP SCHEMA "+name+" CASCADE").Error) })
	db := connect(dsn + " search_path=" + name)
	for _, path := range []string{"migrations/001_store.sql", "migrations/002_item_updated.sql", "migrations/004_parser_key.sql"} {
		ddl, err := os.ReadFile(path)
		check(t, err)
		check(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(ddl)).Error }))
	}
	return db
}

func open(t *testing.T) *pg.Store {
	t.Helper()
	s, err := pg.New(openDB(t))
	check(t, err)
	return s
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got %v, want %v", err, target)
	}
}

func base(t *testing.T, s *pg.Store) store.Scope {
	t.Helper()
	knowledge, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{
		Name: "档案",
		MetadataSchema: store.MetadataSchema{
			{Key: "year", Name: "年度", Type: store.FieldTypeInteger, Filterable: true, Sortable: true},
			{Key: "subjects", Name: "主题", Type: store.FieldTypeString, Multiple: true, Filterable: true},
			{Key: "fonds", Name: "全宗", Type: store.FieldTypeString, Filterable: true, Default: "001"},
			{Key: "open", Name: "开放", Type: store.FieldTypeBoolean, Default: true},
		},
	})
	check(t, err)
	if knowledge.KnowledgeID <= 0 || knowledge.Status != store.StatusEnabled || knowledge.TenantID != 1 {
		t.Fatalf("invalid base %+v", knowledge)
	}
	return knowledge.Scope
}

func input(title string) store.NewItem {
	return store.NewItem{
		ItemSpec: store.ItemSpec{Title: title, ContentType: "text/plain", URI: "/data/input.txt"},
		Metadata: store.Metadata{"year": 2024, "subjects": []string{"教育", "建设"}},
	}
}

func TestZeroIDDoesNotMatchOtherRecords(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("原文"))
	check(t, err)
	zero, err := s.CreateKnowledge(ctx, 0, store.KnowledgeSpec{Name: "零号租户"})
	check(t, err)
	page, err := s.ListKnowledge(ctx, 0, store.Page{})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Scope != zero.Scope {
		t.Fatal(page.Rows)
	}
	_, err = s.GetKnowledge(ctx, store.Scope{KnowledgeID: scope.KnowledgeID})
	want(t, err, store.ErrNotFound)
	_, err = s.GetItem(ctx, scope, 0)
	want(t, err, store.ErrNotFound)
	want(t, s.DeleteItem(ctx, scope, 0), store.ErrNotFound)
	_, err = s.GetItem(ctx, scope, item.ID)
	check(t, err)
}

func TestUpdateAndDeleteScope(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("原文"))
	check(t, err)
	checkMissing := func(missingScope store.Scope) {
		t.Helper()
		_, err := s.UpdateKnowledge(ctx, missingScope, store.KnowledgeSpec{Name: "改名"})
		want(t, err, store.ErrNotFound)
		want(t, s.DeleteKnowledge(ctx, missingScope), store.ErrNotFound)
		_, err = s.UpdateItem(ctx, missingScope, item.ID, store.ItemSpec{Title: "修改"})
		want(t, err, store.ErrNotFound)
		want(t, s.DeleteItem(ctx, missingScope, item.ID), store.ErrNotFound)
	}
	checkMissing(store.Scope{TenantID: scope.TenantID + 1, KnowledgeID: scope.KnowledgeID})
	check(t, s.DeleteKnowledge(ctx, scope))
	checkMissing(scope)
}

func TestKnowledgeMetadataIsolation(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	other, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{
		Name:         "Other",
		Type:         store.KnowledgeTypeWiki,
		GraphEnabled: true,
		MetadataSchema: store.MetadataSchema{
			{Key: "year", Name: "Fiscal", Type: store.FieldTypeString, Filterable: true},
		},
	})
	check(t, err)
	if !other.GraphEnabled || other.Type != store.KnowledgeTypeWiki {
		t.Fatal(other)
	}
	alt := input("other")
	alt.Metadata = store.Metadata{"year": "FY-24"}
	_, err = s.CreateItem(ctx, other.Scope, alt)
	check(t, err)
	list, err := s.ListKnowledge(ctx, 1, store.Page{Limit: 1, WithTotal: true})
	check(t, err)
	if *list.Total != 2 || list.Rows[0].Scope != scope {
		t.Fatal(list)
	}
	list, err = s.ListKnowledge(ctx, 1, store.Page{Cursor: list.NextCursor})
	check(t, err)
	if len(list.Rows) != 1 || list.Rows[0].Scope != other.Scope {
		t.Fatal(list)
	}
	item, err := s.CreateItem(ctx, scope, input("test"))
	check(t, err)
	query := store.ItemQuery{
		Filter: searchfilter.Or(
			searchfilter.Between("metadata.year", 2020, 2026),
			searchfilter.Equal("metadata.fonds", "002"),
		),
	}
	found, err := s.ListItems(ctx, scope, query)
	check(t, err)
	if len(found.Rows) != 1 || found.Rows[0].ID != item.ID {
		t.Fatal(found)
	}
	_, err = s.ListItems(ctx, other.Scope, query)
	want(t, err, store.ErrInvalid)
}

func TestUpdateKnowledgePreservesItemMetadata(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("test"))
	check(t, err)
	_, err = s.UpdateKnowledge(ctx, scope, store.KnowledgeSpec{
		MetadataSchema: store.MetadataSchema{{Key: "year", Type: "unknown"}},
	})
	want(t, err, store.ErrInvalid)
	knowledge, err := s.UpdateKnowledge(ctx, scope, store.KnowledgeSpec{Name: "移除字段"})
	check(t, err)
	stored, err := s.GetItem(ctx, scope, item.ID)
	check(t, err)
	if len(knowledge.MetadataSchema) != 0 || !reflect.DeepEqual(stored.Metadata, item.Metadata) {
		t.Fatal(knowledge.MetadataSchema, stored.Metadata)
	}
}

func TestReplaceChunksWhileDisabled(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("test"))
	check(t, err)
	specs := []store.ChunkSpec{{Type: "text", Content: "内容"}}
	item, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	check(t, err)
	if item.Status != store.StatusDisabled {
		t.Fatal(item.Status)
	}
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, specs, nil)
	check(t, err)
	checkPreview(t, s, scope, item.ID, chunks)
	ids := []int64{chunks[0].ID}
	hits, err := s.GetChunks(ctx, scope, ids)
	check(t, err)
	if len(hits) != 0 {
		t.Fatal("替换分块后停用的知识仍应退出检索")
	}
	item, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusEnabled)
	check(t, err)
	if item.Status != store.StatusEnabled || item.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(item)
	}

	knowledge, err := s.GetKnowledge(ctx, scope)
	check(t, err)
	_, err = s.SetKnowledgeStatus(ctx, scope, store.ProcessStatusPending)
	want(t, err, store.ErrInvalid)
	unchanged, err := s.SetKnowledgeStatus(ctx, scope, store.StatusEnabled)
	check(t, err)
	if !unchanged.UpdatedAt.Equal(knowledge.UpdatedAt) || unchanged.Status != store.StatusEnabled {
		t.Fatal(unchanged)
	}
	knowledge, err = s.SetKnowledgeStatus(ctx, scope, store.StatusDisabled)
	check(t, err)
	if knowledge.Status != store.StatusDisabled {
		t.Fatal(knowledge)
	}
	specs[0].Content = "停用期间更新"
	chunks, err = s.ReplaceChunks(ctx, scope, item.ID, specs, nil)
	check(t, err)
	checkPreview(t, s, scope, item.ID, chunks)
	ids[0] = chunks[0].ID
	hits, err = s.GetChunks(ctx, scope, ids)
	check(t, err)
	if len(hits) != 0 {
		t.Fatal("停用的知识库仍可检索")
	}
	knowledge, err = s.SetKnowledgeStatus(ctx, scope, store.StatusEnabled)
	check(t, err)
	hits, err = s.GetChunks(ctx, scope, ids)
	check(t, err)
	if knowledge.Status != store.StatusEnabled || len(hits) != 1 || hits[0].Content != specs[0].Content {
		t.Fatal(knowledge, hits)
	}
}

func TestKnowledgeAccessOutsideScopeAndAfterDeletion(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("test"))
	check(t, err)
	specs := []store.ChunkSpec{{Type: "text", Content: "内容"}}
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, specs, nil)
	check(t, err)

	other := base(t, s)
	wrongTenant := store.Scope{TenantID: scope.TenantID + 1, KnowledgeID: scope.KnowledgeID}
	_, err = s.ListChunks(ctx, wrongTenant, item.ID, store.Page{})
	want(t, err, store.ErrNotFound)
	_, err = s.ListChunks(ctx, other, item.ID, store.Page{})
	want(t, err, store.ErrNotFound)
	_, err = s.SetKnowledgeStatus(ctx, wrongTenant, store.StatusDisabled)
	want(t, err, store.ErrNotFound)
	_, err = s.SetItemProcessStatus(ctx, wrongTenant, item.ID, store.ProcessStatusPending)
	want(t, err, store.ErrNotFound)

	check(t, s.DeleteKnowledge(ctx, scope))
	_, err = s.ReplaceChunks(ctx, scope, item.ID, specs, nil)
	want(t, err, store.ErrNotFound)
	_, err = s.ListChunks(ctx, scope, item.ID, store.Page{})
	want(t, err, store.ErrNotFound)
	_, err = s.SetKnowledgeStatus(ctx, scope, store.StatusDisabled)
	want(t, err, store.ErrNotFound)
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	want(t, err, store.ErrNotFound)
	_, err = s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusFailed)
	want(t, err, store.ErrNotFound)
	_, err = s.SetChunkStatus(ctx, scope, chunks[0].ID, store.StatusDisabled)
	want(t, err, store.ErrNotFound)
	_, err = s.GetItem(ctx, scope, item.ID)
	want(t, err, store.ErrNotFound)
	_, err = s.GetKnowledge(ctx, scope)
	want(t, err, store.ErrNotFound)
}

func TestStorePreservesCallerValues(t *testing.T) {
	s := open(t)
	knowledge, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{
		MetadataSchema: store.MetadataSchema{{Key: "year", Type: store.FieldTypeInteger}},
	})
	check(t, err)
	item, err := s.CreateItem(ctx, knowledge.Scope, store.NewItem{
		ItemSpec: store.ItemSpec{ContentType: "text/plain", URI: "original.txt"},
	})
	check(t, err)
	start := int64(0)
	locations := []location.Span{{Page: 1, StartByte: &start}}
	artifacts := map[string]string{"layout": ""}
	_, err = s.ReplaceChunks(ctx, knowledge.Scope, item.ID, []store.ChunkSpec{{Content: "正文", Locations: locations}}, artifacts)
	check(t, err)
	page, err := s.ListChunks(ctx, knowledge.Scope, item.ID, store.Page{})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Type != "" || !reflect.DeepEqual(page.Rows[0].Locations, locations) {
		t.Fatal(page.Rows)
	}
	got, err := s.GetItem(ctx, knowledge.Scope, item.ID)
	check(t, err)
	if got.Title != "" || !reflect.DeepEqual(got.Artifacts, artifacts) {
		t.Fatal(got)
	}
}

func TestInjectedIDs(t *testing.T) {
	db := openDB(t)
	backend, err := pg.New(db)
	check(t, err)
	const first int64 = 9007199254740993
	ids := []int64{first, first + 1, first + 2, first + 3}
	exhausted := errors.New("生成器不可用")
	s, err := pg.New(db, pg.WithIDGenerator(func(context.Context) (int64, error) {
		if len(ids) == 0 {
			return 0, exhausted
		}
		id := ids[0]
		ids = ids[1:]
		return id, nil
	}))
	check(t, err)
	spec := store.KnowledgeSpec{Name: "示例"}
	knowledge, err := s.CreateKnowledge(ctx, 1, spec)
	check(t, err)
	item, err := s.CreateItem(ctx, knowledge.Scope, store.NewItem{ItemSpec: input("测试").ItemSpec})
	check(t, err)
	batch := []store.ChunkSpec{
		{Type: "text", Metadata: store.Metadata{"ref": first}},
		{Type: "text", Index: 1},
	}
	chunks, err := s.ReplaceChunks(ctx, knowledge.Scope, item.ID, batch, nil)
	check(t, err)
	if knowledge.KnowledgeID != first || item.ID != first+1 || chunks[0].ID != first+2 || chunks[1].ID != first+3 ||
		chunks[0].Metadata["ref"] != json.Number("9007199254740993") {
		t.Fatal(knowledge, item, chunks)
	}
	_, err = s.ReplaceChunks(ctx, knowledge.Scope, item.ID, batch, nil)
	want(t, err, exhausted)
	_, err = s.CreateKnowledge(ctx, 1, spec)
	want(t, err, exhausted)
	_, err = backend.CreateKnowledge(ctx, 1, spec)
	check(t, err)
	fixed := pg.WithIDGenerator(func(context.Context) (int64, error) { return first, nil })
	duplicate, err := pg.New(db, fixed)
	check(t, err)
	_, err = duplicate.CreateKnowledge(ctx, 1, spec)
	want(t, err, store.ErrConflict)
	reset, err := pg.New(db, fixed, nil, pg.WithIDGenerator(nil))
	check(t, err)
	_, err = reset.CreateKnowledge(ctx, 1, spec)
	check(t, err)
}
