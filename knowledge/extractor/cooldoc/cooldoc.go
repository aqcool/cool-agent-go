// Package cooldoc parses local documents with CoolDoc Go.
package cooldoc

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	native "github.com/aqcool/cool-doc-go"
)

// Parser parses a single file in memory. Its zero value uses the defaults.
type Parser struct {
	options ParseOptions
}

// ParseOptions exposes CoolDoc's native parsing options.
type ParseOptions = native.ParseOptions

// Option configures a Parser.
type Option func(*Parser)

// WithParseOptions sets the options for each file parsed by the parser.
func WithParseOptions(options ParseOptions) Option {
	return func(p *Parser) { p.options = options }
}

// New creates a local parser with the given options.
func New(opts ...Option) *Parser {
	p := &Parser{}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

var supportedFormats = loadFormats()

func loadFormats() []string {
	formats := native.SupportedFormats()
	for i, ext := range formats {
		formats[i] = "." + ext
	}
	return formats
}

// SupportedFormats returns a copy of CoolDoc's extensions with a leading dot.
func (*Parser) SupportedFormats() []string {
	return slices.Clone(supportedFormats)
}

// Parse selects the format by filename. The input read is limited to 128 MiB
// unless MaxFileBytes is set. CoolDoc also applies its format-specific limits.
// Cancellation is checked between stages, not inside the native parser.
func (p *Parser) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readInput(in, p.options.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc, err := native.ParseByExtWithOptions(in.Filename, data, p.options)
	if err != nil {
		return nil, err
	}
	return Convert(ctx, doc, in.SaveAsset)
}

func readInput(in extractor.Input, limit int64) ([]byte, error) {
	if in.Reader == nil {
		return nil, fmt.Errorf("cooldoc: missing input reader")
	}

	// Match CoolDoc's batch input limit before allocating the full file.
	limit = cmp.Or(limit, 128<<20)
	if limit < 0 {
		return nil, fmt.Errorf("cooldoc: invalid MaxFileBytes %d", limit)
	}
	if in.Size > limit {
		return nil, fmt.Errorf("cooldoc: input exceeds %d bytes", limit)
	}
	reader := in.Reader
	if limit < math.MaxInt64 {
		reader = io.LimitReader(reader, limit+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("cooldoc: read input: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("cooldoc: input exceeds %d bytes", limit)
	}
	return data, nil
}
