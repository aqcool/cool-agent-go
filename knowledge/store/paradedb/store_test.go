package paradedb_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/paradedb"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("KNOWLEDGE_PARADEDB_TEST_DSN")
	if dsn == "" {
		t.Skip("set KNOWLEDGE_PARADEDB_TEST_DSN to a ParadeDB test database")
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
	db := connect(dsn + " search_path=" + name + ",public")
	for _, path := range []string{"../postgres/migrations/001_store.sql", "migrations/002_bm25.sql", "../postgres/migrations/004_parser_key.sql"} {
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

func TestSearchChunks(t *testing.T) {
	t.Run("base", func(t *testing.T) { testSearchChunks(t, openDB(t)) })
	t.Run("join_scan", func(t *testing.T) {
		db := openDB(t)
		ddl, err := os.ReadFile("migrations/003_join_scan.sql")
		check(t, err)
		check(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(ddl)).Error }))
		testSearchChunks(t, db)
	})
}

func testSearchChunks(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	s, err := paradedb.New(db)
	check(t, err)
	kb, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{})
	check(t, err)
	scope := kb.Scope
	item, err := s.CreateItem(ctx, scope, store.NewItem{})
	check(t, err)
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{
		{Index: 0, Content: "大数据治理与档案管理"},
		{Index: 1, Content: "档案 档案 档案"},
		{Index: 2, Content: "档案 档案 档案 档案", Status: store.StatusDisabled},
		{Index: 3, Content: "文件保存"},
	}, nil)
	check(t, err)
	hits, err := s.SearchChunks(ctx, scope, "档案", 2)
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
	empty := func(scope store.Scope) {
		t.Helper()
		got, err := s.SearchChunks(ctx, scope, "档案", 1)
		check(t, err)
		if len(got) != 0 {
			t.Fatal(got)
		}
	}
	empty(store.Scope{TenantID: 2, KnowledgeID: scope.KnowledgeID})
	_, err = s.SetKnowledgeStatus(ctx, scope, store.StatusDisabled)
	check(t, err)
	empty(scope)
	_, err = s.SetKnowledgeStatus(ctx, scope, store.StatusEnabled)
	check(t, err)
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	check(t, err)
	empty(scope)
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusEnabled)
	check(t, err)
	hits, err = s.SearchChunks(ctx, scope, "档案", 2)
	check(t, err)
	if len(hits) != 2 {
		t.Fatal(hits)
	}
	_, err = s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusFailed)
	check(t, err)
	empty(scope)
	_, err = s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{{Content: "新版正文"}}, nil)
	check(t, err)
	empty(scope)
	check(t, s.DeleteKnowledge(ctx, scope))
	hits, err = s.SearchChunks(ctx, scope, "新版", 1)
	check(t, err)
	if len(hits) != 0 {
		t.Fatal(hits)
	}
}
