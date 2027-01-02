package chunking

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Table splits structured rows, repeating declared headers on each part.
// HTML tables and non-table blocks stay whole. A row or merged group can
// exceed Size. Row numbers are one-based and local to the source block.
type Table struct {
	// Size is the target rune count including headers. Zero uses 1024.
	Size int
}

// Chunk preserves block order and inherits headers from earlier ContinuedFrom
// references. It rejects negative sizes and invalid header or merge bounds.
func (t Table) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNilDocument
	}
	if t.Size < 0 {
		return nil, ErrInvalidChunkSize
	}
	if t.Size == 0 {
		t.Size = defaultChunkSize
	}
	return (Auto{Size: t.Size}).layout(ctx, doc, nil)
}

func tableParts(ctx context.Context, b extractor.Block, pages []extractor.Page, headers map[string]string, size int) ([]store.ChunkSpec, error) {
	t := b.Table
	b.Type = extractor.BlockTable
	if t == nil || len(t.Rows) == 0 {
		if t != nil && !isBlankText(t.HTML) {
			b.Text = t.HTML
		}
		s, err := blockSpec(b)
		if err != nil || s.Content == "" {
			return nil, err
		}
		tableLocation(s.Metadata, b, pages)
		return []store.ChunkSpec{s}, nil
	}
	if t.HeaderRows < 0 || t.HeaderRows > len(t.Rows) {
		return nil, fmt.Errorf("invalid header rows for table %q", b.ID)
	}
	ends, err := mergeEnds(b.ID, t)
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(t.Rows))
	for i, row := range t.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lines[i] = strings.Join(row, "\t")
	}
	header := headers[b.ContinuedFrom]
	if t.HeaderRows > 0 {
		header = strings.Join(lines[:t.HeaderRows], "\n")
	}
	if b.ID != "" && header != "" {
		headers[b.ID] = header
	}
	// Keep the original layout and its cells intact for citation.
	b.Text = strings.Join(lines, "\n")
	s, err := blockSpec(b)
	if err != nil || s.Content == "" {
		return nil, err
	}
	tableLocation(s.Metadata, b, pages)
	if t.HeaderRows == len(lines) {
		return []store.ChunkSpec{s}, nil
	}
	return packRows(ctx, s, lines, ends, header, t.HeaderRows, size)
}

func mergeEnds(id string, t *extractor.Table) ([]int, error) {
	// A cut inside a vertical merge would separate cells from their value.
	ends := make([]int, len(t.Rows))
	for _, m := range t.Merges {
		r, c, h, w := m[0], m[1], m[2], m[3]
		if r < 0 || r >= len(t.Rows) || c < 0 || h <= 0 || w <= 0 || h > len(t.Rows)-r || w > len(t.Rows[r])-c {
			return nil, fmt.Errorf("invalid merge for table %q", id)
		}
		ends[r] = max(ends[r], r+h)
	}
	return ends, nil
}

func tableLocation(m store.Metadata, b extractor.Block, pages []extractor.Page) {
	if b.ID != "" {
		m["source_block_id"] = b.ID
	}
	if b.ContinuedFrom != "" {
		m["continued_from"] = b.ContinuedFrom
	}
	for _, span := range b.Locations {
		if span.Range == "" {
			continue
		}
		m["source_range"] = span.Range
		if span.Page > 0 && span.Page <= len(pages) && pages[span.Page-1].Name != "" {
			m["sheet_name"] = pages[span.Page-1].Name
		}
		break
	}
}

func packRows(ctx context.Context, s store.ChunkSpec, lines []string, ends []int, header string, first, size int) ([]store.ChunkSpec, error) {
	if header != "" {
		header += "\n"
	}
	budget := size - utf8.RuneCountInString(header)
	var out []store.ChunkSpec
	start, used, until := first, 0, first
	for i := 0; i < first; i++ {
		until = max(until, ends[i])
	}
	flush := func(end int) {
		p := s
		p.Content = header + strings.Join(lines[start:end], "\n")
		if isBlankText(p.Content) {
			return
		}
		p.Metadata = maps.Clone(s.Metadata)
		p.Metadata["row_start"], p.Metadata["row_end"] = start+1, end
		if start != first || end != len(lines) || p.Content != s.Content {
			delete(p.Metadata, source.MetaEmbeddingText)
		}
		out = append(out, p)
	}
	for i := first; i < len(lines); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Treat intersecting vertical spans as one indivisible row group.
		until = max(until, i+1)
		group := 0
		for j := i; j < until; j++ {
			until = max(until, ends[j])
			group += utf8.RuneCountInString(lines[j]) + 1
		}
		if i > start && used+group-1 > budget {
			flush(i)
			start, used = i, 0
		}
		used += group
		i = until
	}
	flush(len(lines))
	return out, nil
}
