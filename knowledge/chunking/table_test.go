package chunking

import (
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestTableHeadersAndContinuation(t *testing.T) {
	doc := &extractor.Document{
		Pages: []extractor.Page{{Name: "清单"}, {Name: "续表"}},
		Blocks: []extractor.Block{
			{ID: "a", Type: extractor.BlockTable, Text: "preview", EmbeddingText: "whole table", Regions: []extractor.Region{{Page: 1, Range: "B2:C5"}},
				Table: &extractor.Table{HeaderRows: 2, Rows: [][]string{{"人员", ""}, {"工号", "姓名"}, {"001", "甲"}, {"002", "乙"}}, Merges: [][4]int{{0, 0, 1, 2}}}},
			{ID: "b", Type: extractor.BlockTable, ContinuedFrom: "a", Regions: []extractor.Region{{Page: 2}}, Table: &extractor.Table{Rows: [][]string{{"003", "丙"}}}},
			{ID: "c", Type: extractor.BlockTable, ContinuedFrom: "b", Table: &extractor.Table{Rows: [][]string{{"004", "丁"}}}},
		}}
	for _, strategy := range []Strategy{Table{Size: 15}, Auto{Size: 15}, ParentChild{Parent: Auto{Size: 15}, Child: NewFixedSizeChunking(WithChunkSize(2))}} {
		parts, err := Chunk(context.Background(), doc, strategy)
		require.NoError(t, err)
		require.Len(t, parts, 4)
		for i, row := range []string{"001\t甲", "002\t乙", "003\t丙", "004\t丁"} {
			require.Equal(t, "人员\t\n工号\t姓名\n"+row, parts[i].Content)
			require.Equal(t, "table", parts[i].Type)
			require.NotContains(t, parts[i].Metadata, source.MetaEmbeddingText)
			require.Nil(t, parts[i].ParentIndex)
		}
		require.Equal(t, "清单", parts[0].Metadata["sheet_name"])
		require.Equal(t, "B2:C5", parts[0].Metadata["source_range"])
		require.Equal(t, 3, parts[0].Metadata["row_start"])
		require.Equal(t, 4, parts[1].Metadata["row_end"])
		require.Equal(t, "a", parts[2].Metadata["continued_from"])
		require.Equal(t, 1, parts[2].Metadata["row_start"])
		require.Equal(t, []store.PageSpan{{Page: 2, BlockIDs: []string{"b"}}}, parts[2].Locator.Pages)
	}
	require.Equal(t, "preview", doc.Blocks[0].Text)
}

func TestTableKeepsMergedRowsAndHTML(t *testing.T) {
	html := "<table><tr><td>原表</td></tr></table>"
	doc := &extractor.Document{Blocks: []extractor.Block{
		{Type: extractor.BlockHeading, Text: "档案"},
		{Type: extractor.BlockTable, Table: &extractor.Table{
			Rows:       [][]string{{"A", "B"}, {"1", "2"}, {"3", "4"}, {"", "5"}, {"6", ""}, {"7", "8"}},
			HeaderRows: 1, Merges: [][4]int{{2, 0, 2, 1}, {3, 1, 2, 1}},
		}},
		{Type: extractor.BlockTable, Text: "preview", Table: &extractor.Table{HTML: html}},
		{Type: extractor.BlockText, Text: "尾注"},
	}}
	got, err := Chunk(context.Background(), doc, Auto{Size: 11})
	require.NoError(t, err)
	require.Len(t, got, 5)
	require.Equal(t, "A\tB\n1\t2", got[0].Content)
	require.Equal(t, "A\tB\n3\t4\n\t5\n6\t", got[1].Content)
	require.Equal(t, 3, got[1].Metadata["row_start"])
	require.Equal(t, 5, got[1].Metadata["row_end"])
	require.Equal(t, "档案", got[1].Metadata[source.MetaMarkdownHeaderPath])
	require.Equal(t, "A\tB\n7\t8", got[2].Content)
	require.Equal(t, html, got[3].Content)
	require.Equal(t, "尾注", got[4].Content)
}

func TestTableBoundaries(t *testing.T) {
	d := &extractor.Document{Blocks: []extractor.Block{{Table: &extractor.Table{Rows: [][]string{{"甲"}, {"乙"}, {"丙"}}}}}}
	got, err := Chunk(context.Background(), d, Table{Size: 3})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "甲\n乙", got[0].Content)
	require.Equal(t, "丙", got[1].Content)
	for _, table := range []extractor.Table{
		{Rows: [][]string{{"x"}}, HeaderRows: -1},
		{Rows: [][]string{{"x"}}, HeaderRows: 2},
		{Rows: [][]string{{"x"}}, Merges: [][4]int{{0, 0, 2, 1}}},
		{Rows: [][]string{{"x"}}, Merges: [][4]int{{-1, 0, 1, 1}}},
	} {
		d.Blocks[0].Table = &table
		_, err := Chunk(context.Background(), d, Table{})
		require.Error(t, err)
	}
}
