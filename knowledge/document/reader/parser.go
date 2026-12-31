package reader

import (
	"context"
	"errors"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

// Parser adapts a document reader to the ingestion pipeline. Each document
// becomes one layout block. Disable reader chunking when using WithChunker.
type Parser struct {
	// Reader must support concurrent calls from independent tasks.
	Reader Reader
}

// SupportedFormats returns the reader's supported extensions.
func (p Parser) SupportedFormats() []string {
	if p.Reader == nil {
		return nil
	}
	return p.Reader.SupportedExtensions()
}

// Parse consumes the supplied stream without reopening the original by path or URL.
func (p Parser) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.Reader == nil || in.Reader == nil {
		return nil, errors.New("missing document reader or input")
	}
	docs, err := p.Reader.ReadFromReader(in.Filename, in.Reader)
	if err != nil {
		return nil, err
	}
	out := &extractor.Document{}
	for i, doc := range docs {
		if doc == nil {
			return nil, errors.New("reader returned a nil document")
		}
		out.Blocks = append(out.Blocks, extractor.Block{
			ID: strconv.Itoa(i + 1), Type: extractor.BlockText, Text: doc.Content,
			Metadata: doc.Metadata, EmbeddingText: doc.EmbeddingText,
		})
	}
	return out, ctx.Err()
}
