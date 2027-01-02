package chunking

import (
	"context"
	"errors"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// ParentChild keeps larger sections for context and indexes their smaller parts.
// Tables and timed chunks bypass the text splitter.
// Children inherit the section locations. A section that fits in one part is stored once.
type ParentChild struct {
	// Parent selects context sections. Nil uses the original layout blocks.
	Parent Strategy
	// Child splits each section independently and must be safe for concurrent use.
	Child Splitter
}

// Chunk returns each context parent followed by its searchable children.
// Child is required and nested parent strategies are rejected.
func (p ParentChild) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	if missing(p.Child) {
		return nil, errors.New("missing child splitter")
	}
	sections, err := Chunk(ctx, doc, p.Parent)
	if err != nil {
		return nil, err
	}
	var out []store.ChunkSpec
	for _, section := range sections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if section.Type == store.ChunkTypeParent || section.ParentIndex != nil {
			return nil, errors.New("nested parent chunks")
		}
		if section.Type == string(extractor.BlockTable) || locationsTimed(section.Locations) {
			out = appendSpec(out, section)
			continue
		}
		children, err := splitSpec(section, p.Child)
		if err != nil {
			return nil, err
		}
		if len(children) == 1 {
			out = appendSpec(out, children[0])
			continue
		}
		parent := len(out)
		section.Type = store.ChunkTypeParent
		out = appendSpec(out, section)
		for _, child := range children {
			child.ParentIndex = &parent
			out = appendSpec(out, child)
		}
	}
	return out, nil
}
