package postgres_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func TestItems(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	other := base(t, s)
	newItem := input("标题")
	item, err := s.CreateItem(ctx, scope, newItem)
	check(t, err)
	if item.Metadata["fonds"] != "001" || item.Scope != scope {
		t.Fatal(item)
	}
	same, err := s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{})
	check(t, err)
	if !reflect.DeepEqual(same, item) {
		t.Fatal("空补丁不应改写知识", same)
	}
	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Set: store.Metadata{"year": 0}, Unset: []string{"year"}})
	want(t, err, store.ErrInvalid)
	second, err := s.CreateItem(ctx, scope, newItem)
	check(t, err)
	if second.ID == item.ID {
		t.Fatal("相同内容应能独立创建")
	}
	_, err = s.CreateItem(ctx, other, newItem)
	check(t, err)
	_, err = s.GetItem(ctx, other, item.ID)
	want(t, err, store.ErrNotFound)
	_, err = s.GetItem(ctx, store.Scope{TenantID: 2, KnowledgeID: scope.KnowledgeID}, item.ID)
	want(t, err, store.ErrNotFound)
	item, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{
		Set:   store.Metadata{"year": 0, "subjects": []string{}, "open": false},
		Unset: []string{"fonds", "fonds"},
	})
	check(t, err)
	if item.Metadata["year"] != json.Number("0") || item.Metadata["open"] != false || item.Metadata["fonds"] != nil {
		t.Fatal(item)
	}
	_, err = s.UpdateItem(ctx, other, item.ID, newItem.ItemSpec)
	want(t, err, store.ErrNotFound)
	want(t, s.DeleteItem(ctx, other, item.ID), store.ErrNotFound)
	rows, err := s.GetItems(ctx, scope, []int64{second.ID, item.ID, second.ID, 999})
	check(t, err)
	if len(rows) != 2 || rows[0].ID != second.ID {
		t.Fatal(rows)
	}
	check(t, s.DeleteItem(ctx, scope, second.ID))
	want(t, s.DeleteItem(ctx, scope, second.ID), store.ErrNotFound)
	_, err = s.UpdateItem(ctx, scope, second.ID, newItem.ItemSpec)
	want(t, err, store.ErrNotFound)
	_, err = s.GetItem(ctx, scope, item.ID)
	check(t, err)
	check(t, s.DeleteItem(ctx, scope, item.ID))
	_, err = s.GetItem(ctx, scope, item.ID)
	want(t, err, store.ErrNotFound)
}

func TestItemVisibilityAndProcessing(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	newItem := input("自定义格式")
	newItem.ContentType = "application/vnd.example.archive"
	item, err := s.CreateItem(ctx, scope, newItem)
	check(t, err)
	if item.Status != store.StatusEnabled || item.ProcessStatus != store.ProcessStatusPending {
		t.Fatal(item)
	}
	checkPreview(t, s, scope, item.ID, []store.Chunk{})
	for _, status := range []string{store.ProcessStatusReady, store.StatusDisabled, ""} {
		_, err = s.SetItemProcessStatus(ctx, scope, item.ID, status)
		want(t, err, store.ErrInvalid)
	}
	item, err = s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusFailed)
	check(t, err)
	if item.ProcessStatus != store.ProcessStatusFailed || item.Status != store.StatusEnabled {
		t.Fatal(item)
	}
	newItem.Title = "修改标题"
	item, err = s.UpdateItem(ctx, scope, item.ID, newItem.ItemSpec)
	check(t, err)
	if item.Title != newItem.Title || item.ProcessStatus != store.ProcessStatusFailed {
		t.Fatal(item)
	}
	same, err := s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusFailed)
	check(t, err)
	if !reflect.DeepEqual(same, item) {
		t.Fatal(same)
	}
	item, err = s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusPending)
	check(t, err)
	if item.ProcessStatus != store.ProcessStatusPending {
		t.Fatal(item)
	}

	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{{Type: "text", Content: "内容"}}, nil)
	check(t, err)
	ids := []int64{chunks[0].ID}
	item, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	check(t, err)
	if item.Status != store.StatusDisabled || item.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(item)
	}
	_, err = s.SetItemStatus(ctx, base(t, s), item.ID, store.StatusEnabled)
	want(t, err, store.ErrNotFound)
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.ProcessStatusPending)
	want(t, err, store.ErrInvalid)
	unchanged, err := s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	check(t, err)
	if !unchanged.UpdatedAt.Equal(item.UpdatedAt) || unchanged.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(unchanged)
	}
	hits, err := s.GetChunks(ctx, scope, ids)
	check(t, err)
	if len(hits) != 0 {
		t.Fatal("停用的知识仍可检索")
	}
	checkPreview(t, s, scope, item.ID, chunks)
	query := store.ItemQuery{
		ContentType:   newItem.ContentType,
		Status:        store.StatusDisabled,
		ProcessStatus: store.ProcessStatusReady,
	}
	page, err := s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Status != store.StatusDisabled ||
		page.Rows[0].ProcessStatus != store.ProcessStatusReady || page.Rows[0].ContentType != newItem.ContentType {
		t.Fatal(page.Rows)
	}
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusEnabled)
	check(t, err)
	hits, err = s.GetChunks(ctx, scope, ids)
	check(t, err)
	if len(hits) != 1 || hits[0].ID != ids[0] {
		t.Fatal("重新启用后未恢复原分块")
	}
	page, err = s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 0 {
		t.Fatal(page.Rows)
	}

	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusDisabled)
	check(t, err)
	newItem.ContentType = "text/markdown"
	item, err = s.UpdateItem(ctx, scope, item.ID, newItem.ItemSpec)
	check(t, err)
	if item.Status != store.StatusDisabled || item.ProcessStatus != store.ProcessStatusReady || item.ContentType != newItem.ContentType {
		t.Fatal(item)
	}
	_, err = s.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusPending)
	check(t, err)
	query.ContentType = newItem.ContentType
	page, err = s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 0 {
		t.Fatal(page.Rows)
	}
	_, err = s.SetItemStatus(ctx, scope, item.ID, store.StatusEnabled)
	check(t, err)
	hits, err = s.GetChunks(ctx, scope, ids)
	check(t, err)
	if len(hits) != 0 {
		t.Fatal("待处理知识仍可检索")
	}
	checkPreview(t, s, scope, item.ID, chunks)
}

func TestItemURIAndArtifacts(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	newItem := input("scan")
	newItem.URI, newItem.ContentType = "", ""
	item, err := s.CreateItem(ctx, scope, newItem)
	check(t, err)
	if item.URI != "" || item.ContentType != "" {
		t.Fatal(item)
	}
	newItem.ContentType = "application/pdf"
	for _, uri := range []string{"/data/a.pdf", "s3://bucket/archive/a.pdf", "archive:2026/001", "原件/a.pdf"} {
		newItem.URI = uri
		item, err = s.UpdateItem(ctx, scope, item.ID, newItem.ItemSpec)
		check(t, err)
		if item.URI != uri {
			t.Fatal(item.URI)
		}
	}
	span := location.Span{BlockID: "block_1", Page: 1}
	chunk := store.ChunkSpec{Type: "text", Content: "A", Locations: []location.Span{span}}
	if item.Artifacts == nil || len(item.Artifacts) != 0 {
		t.Fatal(item.Artifacts)
	}
	dir := "解析结果/2026/"
	artifacts := map[string]string{"layout": dir + "layout.json.gz", "markdown": dir + "content.md"}
	chunks, err := s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{chunk}, artifacts)
	check(t, err)
	hits, err := s.GetChunks(ctx, scope, []int64{chunks[0].ID})
	check(t, err)
	if len(hits) != 1 || !reflect.DeepEqual(hits[0].Locations, chunk.Locations) {
		t.Fatal(hits)
	}
	ready, err := s.GetItem(ctx, scope, item.ID)
	check(t, err)
	if ready.URI != newItem.URI || !reflect.DeepEqual(ready.Artifacts, artifacts) {
		t.Fatal(ready)
	}
	artifacts = map[string]string{"layout": "s3://archive/results/new.json.gz"}
	_, err = s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{chunk}, artifacts)
	check(t, err)
	ready, err = s.GetItem(ctx, scope, item.ID)
	check(t, err)
	if !reflect.DeepEqual(ready.Artifacts, artifacts) {
		t.Fatal(ready.Artifacts)
	}
	_, err = s.ReplaceChunks(ctx, scope, item.ID, []store.ChunkSpec{chunk}, nil)
	check(t, err)
	ready, err = s.GetItem(ctx, scope, item.ID)
	check(t, err)
	if ready.Artifacts == nil || len(ready.Artifacts) != 0 {
		t.Fatal(ready)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.GetItem(canceled, scope, item.ID)
	want(t, err, context.Canceled)
}

func TestPatchMetadataAfterFieldRemoval(t *testing.T) {
	s := open(t)
	fonds := store.FieldDefinition{Key: "fonds", Type: store.FieldTypeString, Required: true}
	knowledge, err := s.CreateKnowledge(ctx, 1, store.KnowledgeSpec{
		MetadataSchema: store.MetadataSchema{
			fonds,
			{Key: "year", Type: store.FieldTypeInteger, Filterable: true, Sortable: true},
		},
	})
	check(t, err)
	scope := knowledge.Scope
	newItem := store.NewItem{Metadata: store.Metadata{"year": 2024, "fonds": "001"}}
	item, err := s.CreateItem(ctx, scope, newItem)
	check(t, err)

	knowledge.MetadataSchema = store.MetadataSchema{fonds}
	_, err = s.UpdateKnowledge(ctx, scope, knowledge.KnowledgeSpec)
	check(t, err)

	updated, err := s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{
		Set: store.Metadata{"fonds": "002"},
	})
	check(t, err)
	if updated.Metadata["year"] != json.Number("2024") || updated.Metadata["fonds"] != "002" {
		t.Fatalf("修改全宗号应保留原年度，实际为 %v", updated.Metadata)
	}

	page, err := s.ListItems(ctx, scope, store.ItemQuery{})
	check(t, err)
	if len(page.Rows) != 1 || !reflect.DeepEqual(page.Rows[0].Metadata, updated.Metadata) {
		t.Fatalf("列表应返回保留的历史值，实际为 %v", page.Rows)
	}

	_, err = s.CreateItem(ctx, scope, newItem)
	want(t, err, store.ErrInvalid)
	_, err = s.ListItems(ctx, scope, store.ItemQuery{Filter: searchfilter.Equal("metadata.year", 2024)})
	want(t, err, store.ErrInvalid)
	_, err = s.ListItems(ctx, scope, store.ItemQuery{SortBy: "metadata.year"})
	want(t, err, store.ErrInvalid)
	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{
		Set: store.Metadata{"year": 2025, "fonds": "003"},
	})
	want(t, err, store.ErrInvalid)

	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Unset: []string{"year", "fonds"}})
	want(t, err, store.ErrInvalid)

	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Unset: []string{"year", "year"}})
	check(t, err)
	stored, err := s.GetItem(ctx, scope, item.ID)
	check(t, err)
	if _, exists := stored.Metadata["year"]; exists || stored.Metadata["fonds"] != "002" {
		t.Fatalf("只应清理年度，失败的修改不应写入，实际为 %v", stored.Metadata)
	}
}

func TestPatchMetadataChecksOnlyChangedFields(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("原文"))
	check(t, err)
	_, err = s.UpdateKnowledge(ctx, scope, store.KnowledgeSpec{
		MetadataSchema: store.MetadataSchema{
			{Key: "year", Type: store.FieldTypeString},
			{Key: "open", Type: store.FieldTypeBoolean, Required: true},
		},
	})
	check(t, err)

	// 旧年度是整数，只有主动修改年度时才要求传入字符串。
	updated, err := s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Set: store.Metadata{"open": false}})
	check(t, err)
	if updated.Metadata["year"] != json.Number("2024") || updated.Metadata["open"] != false {
		t.Fatal(updated.Metadata)
	}
	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Set: store.Metadata{"year": 2025}})
	want(t, err, store.ErrInvalid)
	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Set: store.Metadata{"year": "2025"}})
	check(t, err)
}

func TestMetadataContract(t *testing.T) {
	s := open(t)
	knowledge, err := s.CreateKnowledge(ctx, 2, store.KnowledgeSpec{
		Name:       "typed",
		Processing: map[string]any{"embedding_fields": []string{"topic"}},
		MetadataSchema: store.MetadataSchema{
			{Key: "topic", Name: "Topic", Type: store.FieldTypeString, Required: true, Filterable: true, Sortable: true},
			{Key: "ref", Name: "Ref", Type: store.FieldTypeInteger, Filterable: true},
			{Key: "when", Name: "Date", Type: store.FieldTypeDateTime, Filterable: true, Sortable: true},
		},
	})
	check(t, err)
	newItem := input("typed")
	newItem.Metadata = store.Metadata{"topic": "paper", "ref": int64(9223372036854775807), "when": "2024-02-29T01:00:00+01:00"}
	item, err := s.CreateItem(ctx, knowledge.Scope, newItem)
	check(t, err)
	if item.Metadata["ref"] != json.Number("9223372036854775807") {
		t.Fatal(item.Metadata)
	}
	query := store.ItemQuery{
		Filter: searchfilter.And(
			searchfilter.Equal("metadata.ref", int64(9223372036854775807)),
			searchfilter.Between("metadata.when", "2024-02-29T00:00:00Z", "2024-03-01T00:00:00Z"),
		),
		SortBy: "metadata.topic",
	}
	results, err := s.ListItems(ctx, knowledge.Scope, query)
	check(t, err)
	if len(results.Rows) != 1 || results.Rows[0].Metadata["ref"] != json.Number("9223372036854775807") {
		t.Fatalf("知识摘要应保留大整数原值，实际为 %+v", results.Rows)
	}
	_, err = s.ReplaceChunks(ctx, knowledge.Scope, item.ID, []store.ChunkSpec{{Type: "text", Content: "input"}}, nil)
	check(t, err)
	_, err = s.PatchMetadata(ctx, knowledge.Scope, item.ID, store.MetadataPatch{Unset: []string{"topic"}})
	want(t, err, store.ErrInvalid)
	item, err = s.PatchMetadata(ctx, knowledge.Scope, item.ID, store.MetadataPatch{Set: store.Metadata{"topic": "new"}})
	check(t, err)
	if item.Metadata["topic"] != "new" || item.ProcessStatus != store.ProcessStatusReady {
		t.Fatal(item)
	}
	page, err := s.ListChunks(ctx, knowledge.Scope, item.ID, store.Page{})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Content != "input" {
		t.Fatal(page.Rows)
	}
}
