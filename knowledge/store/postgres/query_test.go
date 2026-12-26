package postgres_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func TestKnowledgePageTotal(t *testing.T) {
	s := open(t)
	first := base(t, s)
	_, err := s.CreateKnowledge(ctx, 2, store.KnowledgeSpec{Name: "其他租户"})
	check(t, err)
	second := base(t, s)

	page, err := s.ListKnowledge(ctx, first.TenantID, store.Page{Limit: 1})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Scope != first || page.Total != nil || page.NextCursor == "" {
		t.Fatalf("首页应只返回第一个知识库，跳过总数统计，实际为 %+v", page)
	}

	page, err = s.ListKnowledge(ctx, first.TenantID, store.Page{Cursor: page.NextCursor, WithTotal: true})
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Scope != second || page.Total == nil || *page.Total != 2 {
		t.Fatalf("第二页应只返回第二个知识库，总数仍为当前租户的两个知识库，实际为 %+v", page)
	}
}

func TestMetadataFieldNames(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	item, err := s.CreateItem(ctx, scope, input("原文"))
	check(t, err)

	// 查询需要 metadata. 前缀，更新元数据只接受原始键名。
	_, err = s.ListItems(ctx, scope, store.ItemQuery{Filter: searchfilter.Equal("year", 2024)})
	want(t, err, store.ErrInvalid)
	_, err = s.ListItems(ctx, scope, store.ItemQuery{
		Filter: searchfilter.Equal("metadata.year", 2024),
		SortBy: "year",
	})
	want(t, err, store.ErrInvalid)
	_, err = s.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Unset: []string{"metadata.year"}})
	want(t, err, store.ErrInvalid)
}

func TestFilterPages(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	for _, limit := range []int{-1, math.MaxInt} {
		_, err := s.ListItems(ctx, scope, store.ItemQuery{Page: store.Page{Limit: limit}})
		want(t, err, store.ErrInvalid)
	}
	for i, year := range []int{2020, 2023, 2023, 0, 0, 2026} {
		newItem := input(fmt.Sprint(i))
		if year > 0 {
			newItem.Metadata["year"] = year
		} else {
			delete(newItem.Metadata, "year")
		}
		_, err := s.CreateItem(ctx, scope, newItem)
		check(t, err)
	}
	query := store.ItemQuery{
		Filter: searchfilter.And(
			searchfilter.In("metadata.fonds", "001", "002"),
			searchfilter.In("metadata.subjects", "教育"),
			searchfilter.Between("metadata.year", 2020, 2025),
		),
		SortBy: "metadata.year",
		Desc:   true,
		Page:   store.Page{Limit: 1, WithTotal: true},
	}
	page, err := s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Title != "2" || *page.Total != 3 || page.NextCursor == "" {
		t.Fatal(page)
	}
	// 改名不会改变过滤条件和排序，原游标仍然有效。
	knowledge, err := s.GetKnowledge(ctx, scope)
	check(t, err)
	knowledge.Name = "新库名"
	_, err = s.UpdateKnowledge(ctx, scope, knowledge.KnowledgeSpec)
	check(t, err)
	query.Page.Cursor = page.NextCursor
	page, err = s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Title != "1" || *page.Total != 3 {
		t.Fatal(page)
	}
	// 普通游标只记录位置，调用方更换筛选条件时应清空游标。
	query.Filter = nil
	page, err = s.ListItems(ctx, scope, query)
	check(t, err)
	if *page.Total != 6 || len(page.Rows) != 1 || page.Rows[0].Title != "1" {
		t.Fatal(page)
	}
	_, err = s.ListItems(ctx, scope, store.ItemQuery{SortBy: "position"})
	want(t, err, store.ErrInvalid)
	for _, key := range []string{"metadata.year", "id", "updated_at"} {
		query.SortBy = key
		query.Page = store.Page{Limit: 1}
		seen := map[int64]bool{}
		for {
			page, err = s.ListItems(ctx, scope, query)
			check(t, err)
			if len(page.Rows) != 1 || seen[page.Rows[0].ID] || page.Total != nil {
				t.Fatalf("%s %+v", key, page)
			}
			seen[page.Rows[0].ID] = true
			if page.NextCursor == "" {
				break
			}
			query.Page.Cursor = page.NextCursor
		}
		if len(seen) != 6 {
			t.Fatal(key, len(seen))
		}
	}
	for _, filter := range []*searchfilter.UniversalFilterCondition{
		searchfilter.In("metadata.year"),
		searchfilter.Equal("metadata.year", "2020"),
		searchfilter.Equal("metadata.open", true),
		searchfilter.Equal("metadata.year' OR TRUE --", 0),
	} {
		_, err = s.ListItems(ctx, scope, store.ItemQuery{Filter: filter})
		want(t, err, store.ErrInvalid)
	}
}

func TestItemRangeFilters(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	for _, year := range []int{2022, 2023, 2024, 2025} {
		newItem := input(fmt.Sprint(year))
		newItem.Metadata["year"] = year
		_, err := s.CreateItem(ctx, scope, newItem)
		check(t, err)
	}

	// 两种边界写法都应只命中 2023、2024 两条知识。
	for _, condition := range []*searchfilter.UniversalFilterCondition{
		searchfilter.And(searchfilter.GreaterThan("metadata.year", 2022), searchfilter.LessThan("metadata.year", 2025)),
		searchfilter.And(searchfilter.GreaterThanOrEqual("metadata.year", 2023), searchfilter.LessThanOrEqual("metadata.year", 2024)),
	} {
		page, err := s.ListItems(ctx, scope, store.ItemQuery{Filter: condition, SortBy: "metadata.year"})
		check(t, err)
		if len(page.Rows) != 2 || page.Rows[0].Title != "2023" || page.Rows[1].Title != "2024" {
			t.Fatal(page.Rows)
		}
	}
}

func TestItemPageScope(t *testing.T) {
	s := open(t)
	scope := base(t, s)
	_, err := s.CreateItem(ctx, scope, input("甲"))
	check(t, err)
	_, err = s.CreateItem(ctx, scope, input("乙"))
	check(t, err)
	query := store.ItemQuery{Desc: true, Page: store.Page{Limit: 1}}
	page, err := s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Title != "乙" || page.NextCursor == "" {
		t.Fatal(page)
	}
	query.Page.Cursor = page.NextCursor
	query.Page.WithTotal = true
	page, err = s.ListItems(ctx, scope, query)
	check(t, err)
	if len(page.Rows) != 1 || page.Rows[0].Title != "甲" || *page.Total != 2 || page.NextCursor != "" {
		t.Fatal(page)
	}
	query.Page.WithTotal = false
	_, err = s.ListItems(ctx, store.Scope{TenantID: 2, KnowledgeID: scope.KnowledgeID}, query)
	want(t, err, store.ErrNotFound)
	check(t, s.DeleteKnowledge(ctx, scope))
	_, err = s.ListItems(ctx, scope, query)
	want(t, err, store.ErrNotFound)
	_, err = s.ListKnowledge(ctx, 1, store.Page{Cursor: "!"})
	want(t, err, store.ErrInvalid)
}

func TestMetadataPageAfterTypeChange(t *testing.T) {
	s := open(t)
	spec := store.KnowledgeSpec{MetadataSchema: store.MetadataSchema{{Key: "year", Type: store.FieldTypeString, Sortable: true}}}
	knowledge, err := s.CreateKnowledge(ctx, 1, spec)
	check(t, err)
	add := func(year any) int64 {
		t.Helper()
		item, err := s.CreateItem(ctx, knowledge.Scope, store.NewItem{Metadata: store.Metadata{"year": year}})
		check(t, err)
		return item.ID
	}
	oldYearID, unknownYearID := add("2022"), add("未知")
	spec.MetadataSchema[0].Type = store.FieldTypeInteger
	_, err = s.UpdateKnowledge(ctx, knowledge.Scope, spec)
	check(t, err)
	numericYearID := add(2024)
	// 两条旧记录在数据库里都按 NULL 排序，翻页时必须按 ID 继续。
	query := store.ItemQuery{SortBy: "metadata.year", Page: store.Page{Limit: 1}}
	for _, id := range []int64{numericYearID, oldYearID, unknownYearID} {
		page, err := s.ListItems(ctx, knowledge.Scope, query)
		check(t, err)
		if len(page.Rows) != 1 || page.Rows[0].ID != id || (page.NextCursor == "") != (id == unknownYearID) {
			t.Fatal(page)
		}
		query.Page.Cursor = page.NextCursor
	}
}
