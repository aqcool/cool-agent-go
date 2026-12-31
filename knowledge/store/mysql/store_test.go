package mysql_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	adapter "github.com/aqcool/cool-agent-go/knowledge/store/mysql"
	driver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("KNOWLEDGE_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set KNOWLEDGE_MYSQL_TEST_DSN to a MySQL test server")
	}
	cfg, err := driver.ParseDSN(dsn)
	check(t, err)
	cfg.ParseTime, cfg.MultiStatements = true, true
	connect := func() *gorm.DB {
		db, err := gorm.Open(mysql.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		check(t, err)
		pool, err := db.DB()
		check(t, err)
		t.Cleanup(func() { pool.Close() })
		return db
	}
	admin := connect()
	name := fmt.Sprintf("knowledge_test_%d", time.Now().UnixNano())
	check(t, admin.Exec("CREATE DATABASE "+name).Error)
	t.Cleanup(func() { check(t, admin.Exec("DROP DATABASE "+name).Error) })
	cfg.DBName = name
	db := connect()
	for _, path := range []string{"migrations/001_store.sql", "migrations/002_ngram.sql", "migrations/003_item_updated.sql", "migrations/004_parser_key.sql"} {
		ddl, err := os.ReadFile(path)
		check(t, err)
		check(t, db.Exec(string(ddl)).Error)
	}
	return db
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMySQLMetadata(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	s, err := adapter.New(db)
	check(t, err)
	k, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{MetadataSchema: store.MetadataSchema{
		{Key: "ref", Type: store.FieldTypeInteger, Filterable: true, Sortable: true},
		{Key: "tags", Type: store.FieldTypeString, Multiple: true, Filterable: true},
	}})
	check(t, err)
	for _, ref := range []int64{math.MaxInt64, math.MaxInt64 - 1, 2} {
		_, err := s.CreateItem(ctx, k.Scope, store.NewItem{Metadata: store.Metadata{"ref": ref, "tags": []string{"档案", "A"}}})
		check(t, err)
	}
	q := store.ItemQuery{
		Filter: searchfilter.And(
			searchfilter.In("metadata.tags", "未命中", "档案"),
			searchfilter.Between("metadata.ref", int64(math.MaxInt64-1), int64(math.MaxInt64)),
		),
		SortBy: "metadata.ref",
		Page:   store.Page{Limit: 1, WithTotal: true},
	}
	for _, ref := range []json.Number{"9223372036854775806", "9223372036854775807"} {
		page, err := s.ListItems(ctx, k.Scope, q)
		check(t, err)
		if len(page.Rows) != 1 || *page.Total != 2 || page.Rows[0].Metadata["ref"] != ref {
			t.Fatal(page)
		}
		q.Page.Cursor = page.NextCursor
	}
	page, err := s.ListItems(ctx, k.Scope, store.ItemQuery{
		Filter: searchfilter.In("metadata.ref", int64(math.MaxInt64), int64(7)),
	})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Metadata["ref"] != json.Number("9223372036854775807") {
		t.Fatal(page.Rows)
	}

	k.MetadataSchema[1].Multiple = false
	_, err = s.UpdateKnowledge(ctx, k.Scope, k.KnowledgeSpec)
	check(t, err)
	page, err = s.ListItems(ctx, k.Scope, store.ItemQuery{Filter: searchfilter.Equal("metadata.tags", "档案")})
	check(t, err)
	if len(page.Rows) != 0 {
		t.Fatal(page.Rows)
	}

	_, err = s.CreateItem(ctx, k.Scope, store.NewItem{Metadata: store.Metadata{"tags": "旧值"}})
	check(t, err)
	k.MetadataSchema[1].Multiple = true
	_, err = s.UpdateKnowledge(ctx, k.Scope, k.KnowledgeSpec)
	check(t, err)
	page, err = s.ListItems(ctx, k.Scope, store.ItemQuery{Filter: searchfilter.In("metadata.tags", "旧值", "未知")})
	check(t, err)
	if len(page.Rows) != 0 {
		t.Fatal(page.Rows)
	}

	duplicate, err := adapter.New(db, adapter.WithIDGenerator(func(context.Context) (int64, error) { return k.KnowledgeID, nil }))
	check(t, err)
	_, err = duplicate.CreateKnowledge(ctx, 1, store.KnowledgeSpec{})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
}

func TestMySQLWriteReadback(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	now := time.Now()
	db.NowFunc = func() time.Time { return now }
	s, err := adapter.New(db)
	check(t, err)
	kb, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{})
	check(t, err)
	item, err := s.CreateItem(ctx, kb.Scope, store.NewItem{})
	check(t, err)
	parent := 0
	specs := []store.ChunkSpec{
		{Index: 1, ParentIndex: &parent, Metadata: store.Metadata{"page": 2}},
		{Index: 0, Content: "原文"},
	}
	for i := 0; i < 2; i++ {
		chunks, err := s.ReplaceChunks(ctx, kb.Scope, item.ID, specs, nil)
		check(t, err)
		if len(chunks) != 2 || chunks[0].Index != 1 || chunks[0].ParentIndex == nil || chunks[0].ParentIndex == &parent ||
			chunks[0].Metadata["page"] != json.Number("2") || chunks[1].Content != "原文" {
			t.Fatal(chunks)
		}
	}
	updated, err := s.UpdateItem(ctx, kb.Scope, item.ID, item.ItemSpec)
	check(t, err)
	if updated.ID != item.ID || updated.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(updated)
	}
}

func TestSearchChunksInvalid(t *testing.T) {
	s, err := adapter.New(nil)
	check(t, err)
	for _, q := range []struct {
		text  string
		limit int
	}{{"  ", 1}, {"档案", 0}, {"档案", -1}} {
		if _, err := s.SearchChunks(context.Background(), store.Scope{}, q.text, q.limit); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("query %+v: %v", q, err)
		}
	}
}

func TestSearchChunks(t *testing.T) {
	ctx := context.Background()
	s, err := adapter.New(openDB(t))
	check(t, err)
	kb, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{})
	check(t, err)
	item, err := s.CreateItem(ctx, kb.Scope, store.NewItem{})
	check(t, err)
	chunks, err := s.ReplaceChunks(ctx, kb.Scope, item.ID, []store.ChunkSpec{
		{Index: 0, Content: "大数据治理与档案管理"},
		{Index: 1, Content: "档案档案档案"},
		{Index: 2, Content: "档案档案档案档案", Status: store.StatusDisabled},
		{Index: 3, Content: "文件保存"},
	}, nil)
	check(t, err)
	hits, err := s.SearchChunks(ctx, kb.Scope, "档案", 2)
	check(t, err)
	if len(hits) != 2 || hits[0].ID != chunks[1].ID || hits[1].ID != chunks[0].ID ||
		hits[0].Score <= hits[1].Score || hits[1].Score <= 0 {
		t.Fatal(hits)
	}
	hits, err = s.SearchChunks(ctx, kb.Scope, "档案", 1)
	check(t, err)
	if len(hits) != 1 || hits[0].ID != chunks[1].ID {
		t.Fatal(hits)
	}
	empty := func(scope store.Scope) {
		t.Helper()
		hits, err := s.SearchChunks(ctx, scope, "档案", 2)
		check(t, err)
		if len(hits) != 0 {
			t.Fatal(hits)
		}
	}
	empty(store.Scope{TenantID: 2, KnowledgeID: kb.KnowledgeID})
	_, err = s.SetItemProcessStatus(ctx, kb.Scope, item.ID, store.ProcessStatusPending)
	check(t, err)
	empty(kb.Scope)
	_, err = s.ReplaceChunks(ctx, kb.Scope, item.ID, []store.ChunkSpec{{Content: "新版正文"}}, nil)
	check(t, err)
	empty(kb.Scope)
}

func TestUpdatedAtCursor(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	now := time.Unix(1700000000, 123456000).UTC()
	db.NowFunc = func() time.Time { return now }
	s, err := adapter.New(db)
	check(t, err)
	k, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{})
	check(t, err)
	for i := 0; i < 4; i++ {
		if i == 2 {
			now = now.Add(time.Microsecond)
		}
		_, err := s.CreateItem(ctx, k.Scope, store.NewItem{ItemSpec: store.ItemSpec{Title: fmt.Sprint(i)}})
		check(t, err)
	}
	for _, desc := range []bool{false, true} {
		q := store.ItemQuery{SortBy: "updated_at", Desc: desc, Page: store.Page{Limit: 1}}
		for i := 0; i < 4; i++ {
			want := i
			if desc {
				want = 3 - i
			}
			page, err := s.ListItems(ctx, k.Scope, q)
			check(t, err)
			if len(page.Rows) != 1 || page.Rows[0].Title != fmt.Sprint(want) || (page.NextCursor == "") != (i == 3) {
				t.Fatalf("descending=%t page=%d: %+v", desc, i, page)
			}
			q.Page.Cursor = page.NextCursor
		}
	}
}
