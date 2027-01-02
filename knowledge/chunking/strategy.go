package chunking

import (
	"context"
	"fmt"
	"maps"
	"reflect"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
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

// Chunk splits each nonblank block independently and retains its locations.
func (s *FixedSizeChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

// Chunk splits each nonblank block independently and retains its locations.
func (s *RecursiveChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

// Chunk splits each nonblank block independently and retains its locations.
func (s *MarkdownChunking) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	return splitBlocks(ctx, doc, s)
}

// Chunk splits each nonblank block independently and retains its locations.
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
	if timed(b) {
		if _, _, err := blockTime(b); err != nil {
			return store.ChunkSpec{}, err
		}
	}
	for _, span := range b.Locations {
		if span.Page < 0 || span.Page == 0 && (span.Box != nil || span.Range != "" || len(span.Polygon) > 0) {
			return store.ChunkSpec{}, fmt.Errorf("invalid page for block %q", b.ID)
		}
	}
	content := b.Content()
	if isBlankText(content) {
		return store.ChunkSpec{}, nil
	}
	s := store.ChunkSpec{Type: string(b.Type), Content: content, Metadata: store.Metadata{}}
	for _, span := range b.Locations {
		span.BlockID = b.ID
		s.Locations = append(s.Locations, span)
	}
	maps.Copy(s.Metadata, b.Metadata)
	delete(s.Metadata, source.MetaEmbeddingText)
	if b.EmbeddingText != "" {
		s.Metadata[source.MetaEmbeddingText] = b.EmbeddingText
	}
	return s, nil
}

func locationsTimed(locations []location.Span) bool {
	for _, span := range locations {
		if span.StartMS != nil || span.EndMS != nil {
			return true
		}
	}
	return false
}

func blockTime(b extractor.Block) (int64, int64, error) {
	start, end, err := locationsTime(b.Locations)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid time range for block %q", b.ID)
	}
	return start, end, nil
}

func locationsTime(locations []location.Span) (int64, int64, error) {
	var start, end int64
	found := false
	for _, span := range locations {
		if span.StartMS == nil && span.EndMS == nil {
			continue
		}
		if !chunk.ValidRange(span.StartMS, span.EndMS) {
			return 0, 0, fmt.Errorf("invalid time range")
		}
		if !found {
			start, end = *span.StartMS, *span.EndMS
			found = true
			continue
		}
		if *span.StartMS < start {
			start = *span.StartMS
		}
		if *span.EndMS > end {
			end = *span.EndMS
		}
	}
	if !found {
		return 0, 0, fmt.Errorf("missing time range")
	}
	return start, end, nil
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
