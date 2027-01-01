package chunking

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Auto groups layout paragraphs by section and detects JSON, Markdown and
// numbered sections in plain text. It splits tables by row, groups timed blocks
// by scene or time window and links whole FAQ questions to their answer.
type Auto struct {
	// Size is the target in runes (bytes for JSON). Zero uses 1024.
	Size int
	// Overlap applies when splitting long text within a section.
	Overlap int
}

var (
	markdownMarker = regexp.MustCompile("(?m)^ {0,3}(?:#{1,6}[ \\t]+|\x60\x60\x60|~~~)")
	sectionMarker  = regexp.MustCompile(`(?mi)^(?:第[一二三四五六七八九十百千零〇0-9]+[章节篇部]|chapter[ \t]+[0-9]+\b|[一二三四五六七八九十]+、|[0-9]+(?:\.[0-9]+)+[ \t]+)[^\n]{0,72}$`)
)

// Chunk uses the parsed layout when available and recursive splitting for
// unstructured text or unreliable section boundaries.
func (a Auto) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	if a.Size == 0 {
		a.Size = defaultChunkSize
	}
	if err := validateChunkConfig(a.Size, a.Overlap); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNilDocument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	recursive := NewRecursiveChunking(WithRecursiveChunkSize(a.Size), WithRecursiveOverlap(a.Overlap))
	if len(doc.Blocks) == 1 && doc.Blocks[0].Type != extractor.BlockFAQ && doc.Blocks[0].Table == nil && !timed(doc.Blocks[0]) {
		s, err := blockSpec(doc.Blocks[0])
		if err != nil {
			return nil, err
		}
		if s.Content == "" {
			return nil, ErrEmptyDocument
		}
		if plainText(s) {
			return a.text(ctx, s, recursive)
		}
	}
	return a.layout(ctx, doc, recursive)
}

func (a Auto) text(ctx context.Context, s store.ChunkSpec, recursive Splitter) ([]store.ChunkSpec, error) {
	text := strings.TrimSpace(s.Content)
	sections := []store.ChunkSpec{s}
	switch {
	case (text[0] == '{' || text[0] == '[') && json.Valid([]byte(text)):
		// A JSON path plus an indivisible value may exceed the entire budget.
		if parts, err := splitSpec(s, NewJSONChunking(WithJSONChunkSize(a.Size))); err == nil {
			return parts, nil
		}
	case markdownMarker.MatchString(text):
		return splitSpec(s, NewMarkdownChunking(WithMarkdownChunkSize(a.Size), WithMarkdownOverlap(a.Overlap)))
	default:
		sections = numberedSections(s)
	}
	var out []store.ChunkSpec
	for _, section := range sections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		parts, err := splitSpec(section, recursive)
		if err != nil {
			return nil, err
		}
		for _, p := range parts {
			out = appendSpec(out, p)
		}
	}
	return out, nil
}

func canMerge(s store.ChunkSpec) bool {
	return plainText(s) && len(s.Metadata) == 0
}

func plainText(s store.ChunkSpec) bool {
	return s.Locator.StartMS == nil && (s.Type == "" || s.Type == string(extractor.BlockText)) && s.Metadata[source.MetaEmbeddingText] == nil
}

// A list or a table of contents has no body between consecutive markers.
func numberedSections(s store.ChunkSpec) []store.ChunkSpec {
	matches := sectionMarker.FindAllStringIndex(s.Content, -1)
	if len(matches) < 2 {
		return []store.ChunkSpec{s}
	}
	var out []store.ChunkSpec
	if pre := s.Content[:matches[0][0]]; !isBlankText(pre) {
		p := s
		p.Content = pre
		out = append(out, p)
	}
	for i, m := range matches {
		end := len(s.Content)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		body := strings.TrimSpace(s.Content[m[1]:end])
		if body == "" {
			return []store.ChunkSpec{s}
		}
		p := s
		p.Content = body
		p.Metadata = maps.Clone(s.Metadata)
		p.Metadata[source.MetaMarkdownHeaderPath] = strings.TrimSpace(s.Content[m[0]:m[1]])
		out = append(out, p)
	}
	return out
}

// A nil recursive splitter requests table-only processing.
func (a Auto) layout(ctx context.Context, doc *extractor.Document, recursive Splitter) ([]store.ChunkSpec, error) {
	var out []store.ChunkSpec
	headers := make(map[string]string)
	var headings headingPath
	var previousText bool
	for blocks := doc.Blocks; len(blocks) > 0; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b := blocks[0]
		var parts []store.ChunkSpec
		var err error
		switch {
		case b.Type == extractor.BlockFAQ:
			out, err = appendFAQ(out, b)
			if err != nil {
				return nil, err
			}
			blocks = blocks[1:]
			previousText = false
			headings.pending = nil
			continue
		case timed(b) && recursive != nil:
			n, video := mediaRun(blocks)
			parts, err = mediaChunks(ctx, blocks[:n], Audio{Size: a.Size}, video)
			blocks = blocks[n:]
		case b.Type == extractor.BlockTable || b.Table != nil:
			parts, err = tableParts(ctx, b, doc.Pages, headers, a.Size)
			blocks = blocks[1:]
		default:
			blocks = blocks[1:]
			spec, e := blockSpec(b)
			if e != nil {
				return nil, e
			}
			if spec.Content == "" {
				continue
			}
			if recursive == nil {
				out = appendSpec(out, spec)
				continue
			}
			if b.Type == extractor.BlockHeading || b.Type == extractor.BlockTitle {
				out = headings.push(out, b, spec)
				previousText = false
				continue
			}
			parts, err = a.paragraph(spec, recursive)
		}
		if err != nil {
			return nil, err
		}
		for _, s := range parts {
			headings.pending = nil
			merge := canMerge(s)
			if headings.path != "" {
				s.Metadata[source.MetaMarkdownHeaderPath] = headings.path
			}
			if merge && previousText && a.mergeParagraph(&out[len(out)-1], s) {
				continue
			}
			previousText = merge
			out = appendSpec(out, s)
		}
	}
	if headings.pending != nil {
		out = appendSpec(out, *headings.pending)
	}
	if len(out) == 0 {
		return nil, ErrEmptyDocument
	}
	return out, nil
}

func (a Auto) paragraph(s store.ChunkSpec, recursive Splitter) ([]store.ChunkSpec, error) {
	if plainText(s) && utf8.RuneCountInString(s.Content) > a.Size {
		return splitSpec(s, recursive)
	}
	return []store.ChunkSpec{s}, nil
}

type headingPath struct {
	levels  []int
	titles  []string
	path    string
	pending *store.ChunkSpec
}

func (h *headingPath) push(out []store.ChunkSpec, b extractor.Block, s store.ChunkSpec) []store.ChunkSpec {
	level := max(1, b.Level)
	if b.Type == extractor.BlockTitle {
		level = 0
	}
	n := sort.SearchInts(h.levels, level)
	if h.pending != nil && n < len(h.levels) {
		out = appendSpec(out, *h.pending)
	}
	h.levels = append(h.levels[:n], level)
	h.titles = append(h.titles[:n], strings.TrimSpace(s.Content))
	h.path = strings.Join(h.titles, " > ")
	s.Metadata[source.MetaMarkdownHeaderPath] = h.path
	h.pending = &s
	return out
}

func (a Auto) mergeParagraph(last *store.ChunkSpec, s store.ChunkSpec) bool {
	if utf8.RuneCountInString(last.Content)+2+utf8.RuneCountInString(s.Content) > a.Size {
		return false
	}
	last.Content += "\n\n" + s.Content
	pages, next := last.Locator.Pages, s.Locator.Pages
	if n := len(pages); n > 0 && len(next) > 0 && pages[n-1].Page == next[0].Page {
		pages[n-1].BlockIDs = append(pages[n-1].BlockIDs, next[0].BlockIDs...)
		next = next[1:]
	}
	last.Locator.Pages = append(pages, next...)
	return true
}
