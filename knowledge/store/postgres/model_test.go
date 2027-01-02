package postgres_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/model"
	pg "github.com/aqcool/cool-agent-go/knowledge/store/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// 检查表名、主键和字段标签。此测试不依赖真实数据库。
func TestModelTags(t *testing.T) {
	for name, row := range map[string]any{
		"knowledge":       model.Knowledge{},
		"knowledge_item":  model.KnowledgeItem{},
		"knowledge_chunk": model.KnowledgeChunk{},
	} {
		def, err := schema.Parse(row, &sync.Map{}, schema.NamingStrategy{})
		check(t, err)
		if def.Table != name || len(def.PrimaryFields) != 1 || def.PrimaryFields[0].DBName != "id" {
			t.Fatalf("表名或主键不匹配 %s", name)
		}
		if def.PrimaryFields[0].AutoIncrement {
			t.Fatalf("%s 主键不能自增", name)
		}
		for _, field := range def.Fields {
			if field.TagSettings["COLUMN"] != field.DBName || field.DBName == "" {
				t.Errorf("%s.%s 缺少列映射", name, field.Name)
			}
			if field.Comment == "" || field.Comment != field.Tag.Get("desc") {
				t.Errorf("%s.%s 的 GORM 注释缺失或与 desc 不一致", name, field.Name)
			}
		}
	}
}

// 使用迁移脚本创建的表核对模型，避免字段重命名后查询仍能成功但读到零值。
func TestModelColumns(t *testing.T) {
	db := openDB(t)
	for _, row := range []any{&model.Knowledge{}, &model.KnowledgeItem{}, &model.KnowledgeChunk{}} {
		stmt := &gorm.Statement{DB: db}
		check(t, stmt.Parse(row))
		var assigned bool
		check(t, db.Raw(`SELECT is_identity='NO' AND column_default IS NULL
 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=? AND column_name='id'`, stmt.Table).Row().Scan(&assigned))
		if !assigned {
			t.Fatalf("%s 主键应由调用方填写", stmt.Table)
		}
		columns, err := db.Migrator().ColumnTypes(row)
		check(t, err)
		if len(columns) != len(stmt.Schema.DBNames) {
			t.Fatalf("%s 列数不符 %d", stmt.Table, len(columns))
		}
		for _, column := range columns {
			field := stmt.Schema.FieldsByDBName[column.Name()]
			if field == nil {
				t.Fatalf("%s 缺少列 %s", stmt.Table, column.Name())
			}
			if comment, ok := column.Comment(); !ok || comment != field.Comment {
				t.Errorf("%s.%s 数据库注释为 %q，模型注释为 %q", stmt.Table, column.Name(), comment, field.Comment)
			}
		}
	}
}

func TestModelRoundTrip(t *testing.T) {
	db := openDB(t)
	s, err := pg.New(db)
	check(t, err)
	const large = json.Number("9223372036854775807")
	spec := store.KnowledgeSpec{
		Name:           "示例",
		GraphEnabled:   true,
		MetadataSchema: store.MetadataSchema{{Key: "ref", Name: "编号", Type: store.FieldTypeInteger, Default: large}},
		Processing:     map[string]any{"ref": large},
		Models:         map[string]string{"vision": "sample"},
	}
	knowledge, err := s.CreateKnowledge(ctx, 3, spec)
	check(t, err)
	scope := knowledge.Scope
	expected := spec
	expected.Type = store.KnowledgeTypeGeneral
	if !reflect.DeepEqual(knowledge.KnowledgeSpec, expected) {
		t.Fatalf("创建后配置不一致 %+v", knowledge)
	}
	spec.Type = store.KnowledgeTypeFAQ
	spec.GraphEnabled = false
	spec.Processing = nil
	spec.Models = nil
	knowledge, err = s.UpdateKnowledge(ctx, scope, spec)
	check(t, err)
	saved, err := s.GetKnowledge(ctx, scope)
	check(t, err)
	if !reflect.DeepEqual(knowledge, saved) || saved.Type != store.KnowledgeTypeFAQ || saved.GraphEnabled ||
		len(saved.Processing) != 0 || len(saved.Models) != 0 || saved.MetadataSchema[0].Default != large {
		t.Fatalf("更新后配置不一致 %+v %+v", knowledge, saved)
	}

	uri := "https://example.com/档案.pdf?year=2026"
	item, err := s.CreateItem(ctx, scope, store.NewItem{
		ItemSpec: store.ItemSpec{Title: "扫描件", ContentType: "application/pdf", URI: uri, ParserKey: "ocr"},
	})
	check(t, err)
	if item.Metadata["ref"] != large || item.URI != uri {
		t.Fatal(item)
	}
	item, err = s.UpdateItem(ctx, scope, item.ID, store.ItemSpec{Title: "正文", ContentType: "text/plain", URI: "/data/updated.txt"})
	check(t, err)
	got, err := s.GetItem(ctx, scope, item.ID)
	check(t, err)
	if got.ParserKey != "ocr" || got.ContentType != "text/plain" || got.URI != "/data/updated.txt" || !reflect.DeepEqual(item, got) {
		t.Fatalf("资源地址未更新 %+v %+v", item, got)
	}

	got.ParserKey = "text"
	updated, err := s.UpdateItem(ctx, scope, got.ID, got.ItemSpec)
	check(t, err)
	if updated.ParserKey != "text" {
		t.Fatal("parser selection was not updated")
	}

	page, err := s.ListItems(ctx, scope, store.ItemQuery{ContentType: "text/plain"})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].ContentType != "text/plain" {
		t.Fatal(page.Rows)
	}
	page, err = s.ListItems(ctx, scope, store.ItemQuery{ContentType: "application/pdf"})
	check(t, err)
	if len(page.Rows) != 0 {
		t.Fatal(page.Rows)
	}

	batch := []store.ChunkSpec{{
		Type:      "text",
		Status:    store.StatusEnabled,
		Content:   "正文",
		Metadata:  store.Metadata{"ref": large},
		Locations: []location.Span{{Page: 1}},
	}}
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, batch, nil)
	check(t, err)
	hits, err := s.GetChunks(ctx, scope, []int64{chunks[0].ID})
	check(t, err)
	if len(hits) != 1 || !reflect.DeepEqual(hits[0].ChunkSpec, batch[0]) {
		t.Fatal(hits)
	}
	check(t, s.DeleteItem(ctx, scope, item.ID))
	var deleted model.KnowledgeItem
	want(t, db.First(&deleted, item.ID).Error, gorm.ErrRecordNotFound)
	check(t, db.Unscoped().First(&deleted, item.ID).Error)
	if !deleted.DeletedAt.Valid {
		t.Fatal(deleted)
	}
	check(t, s.DeleteKnowledge(ctx, scope))
	var deletedBase model.Knowledge
	want(t, db.First(&deletedBase, knowledge.KnowledgeID).Error, gorm.ErrRecordNotFound)
	check(t, db.Unscoped().First(&deletedBase, knowledge.KnowledgeID).Error)
	if !deletedBase.DeletedAt.Valid {
		t.Fatal(deletedBase)
	}
}

// 分多条 SQL 写入后再换为一条，直接检查表中没有残留的旧分块。
func TestReplaceLargeItem(t *testing.T) {
	db := openDB(t)
	s, err := pg.New(db)
	check(t, err)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("扫描件"))
	check(t, err)
	batch := make([]store.ChunkSpec, 503)
	for i := range batch {
		batch[i] = store.ChunkSpec{Index: i, Type: "text", Content: fmt.Sprint(i)}
	}
	got, err := s.ReplaceChunks(ctx, scope, item.ID, batch, nil)
	check(t, err)
	if len(got) != len(batch) {
		t.Fatal(len(got))
	}
	for i, chunk := range got {
		if chunk.ID == 0 || chunk.Index != i || chunk.Content != batch[i].Content {
			t.Fatalf("分块 %d 与输入不符 %+v", i, chunk)
		}
	}
	page, err := s.ListChunks(ctx, scope, item.ID, store.Page{Limit: 300})
	check(t, err)
	if len(page.Rows) != 300 || page.NextCursor == "" {
		t.Fatal(len(page.Rows), page.NextCursor)
	}
	page, err = s.ListChunks(ctx, scope, item.ID, store.Page{Limit: 300, Cursor: page.NextCursor})
	check(t, err)
	if len(page.Rows) != 203 || page.Rows[0].Index != 300 || page.NextCursor != "" {
		t.Fatal(len(page.Rows), page.NextCursor)
	}
	next, err := s.ReplaceChunks(ctx, scope, item.ID, batch[:1], nil)
	check(t, err)
	var rows []model.KnowledgeChunk
	check(t, db.Where("item_id = ?", item.ID).Find(&rows).Error)
	if len(rows) != 1 || rows[0].ID != next[0].ID || next[0].ID == got[0].ID {
		t.Fatalf("未完整替换旧分块 %v", rows)
	}
}
