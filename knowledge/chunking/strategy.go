package chunking

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Strategy processes one complete parsed document. Implementations must be
// concurrency-safe and leave the input untouched. Return nonblank chunks
// numbered from zero. Each parent must precede its children and have no parent.
type Strategy interface {
	Chunk(context.Context, *extractor.Document) ([]store.ChunkSpec, error)
}

// Chunk runs a strategy and checks its output before persistence. A nil strategy
// preserves each nonblank block, expanding FAQ entries into answer parents and question children.
func Chunk(ctx context.Context, doc *extractor.Document, strategy Strategy) ([]store.ChunkSpec, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNilDocument
	}
	var specs []store.ChunkSpec
	var err error
	if missing(strategy) {
		specs, err = splitBlocks(ctx, doc, nil)
	} else {
		specs, err = strategy.Chunk(ctx, doc)
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return nil, ErrEmptyDocument
	}
	if err := chunk.Validate(specs); err != nil {
		return nil, err
	}
	return specs, nil
}

func missing(v any) bool {
	return v == nil || reflect.ValueOf(v).Kind() == reflect.Pointer && reflect.ValueOf(v).IsNil()
}

func blockContent(block extractor.Block) string {
	content := block.Text
	if block.Table != nil && content == "" {
		content = block.Table.HTML
		if content == "" {
			rows := make([]string, len(block.Table.Rows))
			for i, row := range block.Table.Rows {
				rows[i] = strings.Join(row, "\t")
			}
			content = strings.Join(rows, "\n")
		}
	}
	if content == "" {
		content = block.URI
	}
	return content
}

// Chunk splits each nonblank block independently and retains its locator.
func (s *FixedSizeChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

// Chunk splits each nonblank block independently and retains its locator.
func (s *RecursiveChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

// Chunk splits each nonblank block independently and retains its locator.
func (s *MarkdownChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

// Chunk splits each nonblank block independently and retains its locator.
func (s *JSONChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

func splitBlocks(ctx context.Context, doc *extractor.Document, splitter Splitter) ([]store.ChunkSpec, error) {
	if doc == nil {
		return nil, ErrNilDocument
	}
	var out []store.ChunkSpec
	for _, b := range doc.Blocks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if b.Type == extractor.BlockFAQ {
			var err error
			out, err = appendFAQ(out, b)
			if err != nil {
				return nil, err
			}
			continue
		}
		spec, err := blockSpec(b)
		if err != nil {
			return nil, err
		}
		if spec.Content == "" {
			continue
		}
		parts, err := splitSpec(spec, splitter)
		if err != nil {
			return nil, fmt.Errorf("chunk block %q: %w", b.ID, err)
		}
		for _, part := range parts {
			out = appendSpec(out, part)
		}
	}
	if len(out) == 0 {
		return nil, ErrEmptyDocument
	}
	return out, nil
}

func blockSpec(b extractor.Block) (store.ChunkSpec, error) {
	if timed(b) && (b.StartMS == nil || !chunk.ValidRange(b.StartMS, b.EndMS)) {
		return store.ChunkSpec{}, fmt.Errorf("invalid time range for block %q", b.ID)
	}
	content := blockContent(b)
	if isBlankText(content) {
		return store.ChunkSpec{}, nil
	}
	s := store.ChunkSpec{Type: string(b.Type), Content: content, Metadata: store.Metadata{}}
	if b.StartMS != nil {
		start, end := *b.StartMS, *b.EndMS
		s.Locator.StartMS, s.Locator.EndMS = &start, &end
	}
	maps.Copy(s.Metadata, b.Metadata)
	delete(s.Metadata, source.MetaEmbeddingText)
	if b.EmbeddingText != "" {
		s.Metadata[source.MetaEmbeddingText] = b.EmbeddingText
	}
	for _, r := range b.Regions {
		if r.Page <= 0 {
			return store.ChunkSpec{}, fmt.Errorf("invalid page for block %q", b.ID)
		}
		pages := s.Locator.Pages
		if len(pages) > 0 && pages[len(pages)-1].Page == r.Page {
			continue
		}
		page := store.PageSpan{Page: r.Page}
		if b.ID != "" {
			page.BlockIDs = []string{b.ID}
		}
		s.Locator.Pages = append(pages, page)
	}
	return s, nil
}

func splitSpec(s store.ChunkSpec, splitter Splitter) ([]store.ChunkSpec, error) {
	if splitter == nil {
		return []store.ChunkSpec{s}, nil
	}
	parts, err := splitter.Split(&document.Document{Content: s.Content, Metadata: maps.Clone(s.Metadata)})
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, ErrEmptyDocument
	}
	out := make([]store.ChunkSpec, 0, len(parts))
	for _, part := range parts {
		if part == nil || isBlankText(part.Content) {
			return nil, ErrEmptyDocument
		}
		p := s
		p.Content = part.Content
		p.Metadata = store.Metadata{}
		maps.Copy(p.Metadata, s.Metadata)
		maps.Copy(p.Metadata, part.Metadata)
		if len(parts) > 1 || part.Content != s.Content {
			delete(p.Metadata, source.MetaEmbeddingText)
		}
		if part.EmbeddingText != "" {
			p.Metadata[source.MetaEmbeddingText] = part.EmbeddingText
		}
		out = appendSpec(out, p)
	}
	return out, nil
}

func appendSpec(out []store.ChunkSpec, s store.ChunkSpec) []store.ChunkSpec {
	setIndex(&s, len(out))
	return append(out, s)
}

func setIndex(s *store.ChunkSpec, index int) {
	s.Index = index
	if _, ok := s.Metadata[source.MetaChunkIndex]; ok {
		s.Metadata[source.MetaChunkIndex] = index
	}
}
