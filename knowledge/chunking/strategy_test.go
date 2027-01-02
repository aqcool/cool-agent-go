package chunking

import (
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func TestAutoLayout(t *testing.T) {
	d := &extractor.Document{Blocks: []extractor.Block{
		{Type: extractor.BlockTitle, Text: "指南"},
		{Type: extractor.BlockHeading, Level: 2, Text: "申请条件"},
		{ID: "a", Type: extractor.BlockText, Text: "第一段", Locations: []location.Span{{Page: 1}}},
		{ID: "b", Type: extractor.BlockText, Text: "第二段", Locations: []location.Span{{Page: 1}, {Page: 2}}},
		{Type: extractor.BlockHeading, Level: 2, Text: "所需材料"},
		{Type: extractor.BlockText, Text: "身份证"},
		{Type: extractor.BlockTable, Table: &extractor.Table{Rows: [][]string{{"a", "b"}}}},
		{Type: extractor.BlockCode, Text: "func example() {}", EmbeddingText: "package.example", Metadata: map[string]any{"symbol": "example"}},
		{Type: extractor.BlockHeading, Text: "附录"},
	}}
	ctx := context.Background()
	raw, err := Chunk(ctx, d, nil)
	require.NoError(t, err)
	require.Len(t, raw, len(d.Blocks))
	got, err := Chunk(ctx, d, Auto{Size: 10})
	require.NoError(t, err)
	require.Len(t, got, 5)
	require.Equal(t, "第一段\n\n第二段", got[0].Content)
	require.Equal(t, "指南 > 申请条件", got[0].Metadata[source.MetaMarkdownHeaderPath])
	require.Equal(t, []location.Span{{BlockID: "a", Page: 1}, {BlockID: "b", Page: 1}, {BlockID: "b", Page: 2}}, got[0].Locations)
	require.Equal(t, "指南 > 所需材料", got[1].Metadata[source.MetaMarkdownHeaderPath])
	require.Equal(t, "a\tb", got[2].Content)
	require.Equal(t, "func example() {}", got[3].Content)
	require.Equal(t, "package.example", got[3].Metadata[source.MetaEmbeddingText])
	require.NotContains(t, d.Blocks[7].Metadata, source.MetaMarkdownHeaderPath)
	require.Equal(t, "附录", got[4].Content)
}

func TestAutoDetect(t *testing.T) {
	ctx := context.Background()
	run := func(text string, size int) []store.ChunkSpec {
		t.Helper()
		got, err := Chunk(ctx, &extractor.Document{Blocks: []extractor.Block{{Text: text}}}, Auto{Size: size})
		require.NoError(t, err)
		return got
	}
	got := run("前言\n第一章 条件\n正文一\n第二章 材料\n正文二", 100)
	require.Len(t, got, 3)
	require.Equal(t, "正文一", got[1].Content)
	require.Equal(t, "第二章 材料", got[2].Metadata[source.MetaMarkdownHeaderPath])
	list := "一、牛奶\n二、面包\n三、黄油"
	require.Equal(t, list, run(list, 100)[0].Content)
	require.Equal(t, "json", run(`{"a":1234567890123456789}`, 100)[0].Metadata[source.MetaChunkType])
	require.Equal(t, "{broken}", run("{broken}", 100)[0].Content)
	require.Equal(t, "{}", run("{}", 100)[0].Content)
	require.Greater(t, len(run(`{"key":123456789}`, 5)), 1)
	require.Greater(t, len(run("甲乙丙丁戊己", 3)), 1)
	md := "# 标题\n\n这里是足够长的正文，需要分成几块。"
	want, err := NewMarkdownChunking(WithMarkdownChunkSize(9)).Chunk(ctx, &extractor.Document{Blocks: []extractor.Block{{Text: md}}})
	require.NoError(t, err)
	require.Equal(t, want, run(md, 9))
}

type testStrategy []store.ChunkSpec

func (s testStrategy) Chunk(context.Context, *extractor.Document) ([]store.ChunkSpec, error) {
	return s, nil
}

func TestStrategyValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	d := &extractor.Document{Blocks: []extractor.Block{{Text: "hello"}}}
	zero := 0
	for _, s := range []testStrategy{
		nil,
		{{Content: " "}},
		{{Index: 1, Content: "x"}},
		{{Content: "x", ParentIndex: &zero}},
		{{Content: "x", Type: store.ChunkTypeParent}},
		{{Content: "x", Locations: []location.Span{{StartMS: new(int64)}}}},
		{{Content: "x", Locations: []location.Span{{Box: &[4]float32{0, 0, 1, 1}}}}},
		{{Content: "x", Locations: []location.Span{{Page: 1, Box: &[4]float32{1, 0, 0, 1}}}}},
	} {
		_, err := Chunk(ctx, d, s)
		require.Error(t, err)
	}
	_, err := NewJSONChunking().Split(nil)
	require.ErrorIs(t, err, ErrNilDocument)
	_, err = Chunk(ctx, d, Auto{Size: 2, Overlap: 2})
	require.ErrorIs(t, err, ErrOverlapTooLarge)
	cancel()
	_, err = Chunk(ctx, d, Auto{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestParentChildSingle(t *testing.T) {
	d := &extractor.Document{Blocks: []extractor.Block{{Text: "one", EmbeddingText: "context"}}}
	got, err := Chunk(context.Background(), d, ParentChild{Child: NewFixedSizeChunking()})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Nil(t, got[0].ParentIndex)
	require.Equal(t, "context", got[0].Metadata[source.MetaEmbeddingText])
	require.Equal(t, 0, got[0].Metadata[source.MetaChunkIndex])
}

type emptySplitter struct{}

func (emptySplitter) Split(*document.Document) ([]*document.Document, error) { return nil, nil }

func TestParentChildRejectsMissingOutput(t *testing.T) {
	ctx := context.Background()
	d := &extractor.Document{Blocks: []extractor.Block{{Text: "hello"}}}
	_, err := Chunk(ctx, d, ParentChild{Child: emptySplitter{}})
	require.ErrorIs(t, err, ErrEmptyDocument)
	var child *FixedSizeChunking
	_, err = Chunk(ctx, d, ParentChild{Child: child})
	require.ErrorContains(t, err, "missing child splitter")
}

func TestSplitterEmbeddingText(t *testing.T) {
	d := &document.Document{Content: "正文", EmbeddingText: "上下文"}
	for _, splitter := range []Splitter{NewMarkdownChunking(), NewFixedSizeChunking(), NewRecursiveChunking()} {
		parts, err := splitter.Split(d)
		require.NoError(t, err)
		require.Equal(t, d.EmbeddingText, parts[0].EmbeddingText)
	}
	got, err := NewFixedSizeChunking(WithChunkSize(1)).Split(d)
	require.NoError(t, err)
	require.Len(t, got, 2)
	for _, part := range got {
		require.Empty(t, part.EmbeddingText)
	}
}
