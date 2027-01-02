package mineru

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

type content struct {
	Pages      []contentPage `json:"pages"`
	Extensions struct {
		Layout pageLayout `json:"docvortex_layout"`
	} `json:"extensions"`
}

type contentPage struct {
	Index  int     `json:"page_idx"`
	Blocks []block `json:"blocks"`
}

type pageLayout struct {
	Pages []pageSize `json:"pages"`
}

type pageSize struct {
	Index  int     `json:"page_idx"`
	Width  float64 `json:"width_pt"`
	Height float64 `json:"height_pt"`
}

type note struct {
	Content string      `json:"content"`
	Box     *[4]float32 `json:"bbox"`
}

type block struct {
	note
	Type        string   `json:"type"`
	Level       int      `json:"level"`
	ImageSource string   `json:"image_source"`
	Captions    []note   `json:"captions"`
	Footnotes   []note   `json:"footnotes"`
	Continues   bool     `json:"continues_prev"`
	Score       *float32 `json:"score"`
}

// Convert reads structured_content.json from a MinerU ZIP. Pass Limits{} for
// defaults. A nil saver leaves local image URIs empty and preserves HTTP URLs.
func Convert(ctx context.Context, archive *zip.Reader, save extractor.AssetSaver, limits Limits) (*extractor.Document, error) {
	limits = limits.withDefaults()
	src, err := readContent(archive, limits.MaxContentBytes)
	if err != nil {
		return nil, err
	}
	doc := &extractor.Document{Blocks: []extractor.Block{}}
	var previous string
	for _, p := range src.Pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.Index < len(doc.Pages) || p.Index >= limits.MaxPages {
			return nil, fmt.Errorf("mineru: invalid page index %d (max pages %d)", p.Index, limits.MaxPages)
		}
		// page_range 可能只返回原文第十页，前九页保留占位。
		page := p.Index + 1
		for len(doc.Pages) < page {
			doc.Pages = append(doc.Pages, extractor.Page{})
		}
		for _, b := range p.Blocks {
			item := b.toBlock(page, len(doc.Blocks)+1)
			if b.Continues {
				item.ContinuedFrom = previous
			}
			if !isPageDecoration(item.Type) {
				previous = item.ID
			}
			doc.Blocks = append(doc.Blocks, item)
			addNotes(doc, b.Captions, extractor.BlockCaption, page, item.ID)
			addNotes(doc, b.Footnotes, extractor.BlockFootnote, page, item.ID)
		}
	}
	for _, p := range src.Extensions.Layout.Pages {
		if p.Index >= 0 && p.Index < len(doc.Pages) {
			doc.Pages[p.Index].Width, doc.Pages[p.Index].Height = p.Width, p.Height
		}
	}
	if err := saveImages(ctx, archive, doc.Blocks, save, limits.MaxImageBytes); err != nil {
		return nil, err
	}
	return doc, nil
}

func (b block) toBlock(page, id int) extractor.Block {
	kind := types[b.Type]
	if kind == "" {
		kind = extractor.BlockText
	}
	item := extractor.Block{
		ID:         strconv.Itoa(id),
		Type:       kind,
		Text:       b.Content,
		URI:        b.ImageSource,
		Level:      b.Level,
		Confidence: b.Score,
		Locations:  []location.Span{{Page: page, Box: b.Box}},
	}
	if kind == extractor.BlockTable && strings.HasPrefix(strings.TrimSpace(b.Content), "<table") {
		item.Table = &extractor.Table{HTML: b.Content}
		item.Text = ""
	}
	return item
}

// 页眉、页脚和注释不打断跨页续段。
func isPageDecoration(t extractor.BlockType) bool {
	switch t {
	case extractor.BlockHeader, extractor.BlockFooter, extractor.BlockPageNumber, extractor.BlockFootnote, extractor.BlockNote:
		return true
	}
	return false
}

// 多读一个字节，区分恰好达到上限与实际超限。
func readLimited(r io.Reader, limit int64, kind string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, min(limit, math.MaxInt64-1)+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("mineru: %s exceeds %d bytes", kind, limit)
	}
	return data, nil
}

func readContent(archive *zip.Reader, limit int64) (*content, error) {
	f, err := archive.Open("structured_content.json")
	if err != nil {
		return nil, fmt.Errorf("mineru: open structured content: %w", err)
	}
	defer f.Close()
	// 仅读取布局，不展开整份远程归档。读到结尾使 ZIP 校验错误能正常返回。
	data, err := readLimited(f, limit, "structured content")
	if err != nil {
		return nil, err
	}
	var src content
	if err := json.Unmarshal(data, &src); err != nil {
		return nil, fmt.Errorf("mineru: decode structured content: %w", err)
	}
	if len(src.Pages) == 0 {
		return nil, fmt.Errorf("mineru: missing pages")
	}
	return &src, nil
}

func addNotes(doc *extractor.Document, notes []note, t extractor.BlockType, page int, target string) {
	for _, n := range notes {
		doc.Blocks = append(doc.Blocks, extractor.Block{
			ID:        strconv.Itoa(len(doc.Blocks) + 1),
			Type:      t,
			Text:      n.Content,
			TargetID:  target,
			Locations: []location.Span{{Page: page, Box: n.Box}},
		})
	}
}

var types = map[string]extractor.BlockType{
	"doc_title":       extractor.BlockTitle,
	"paragraph_title": extractor.BlockHeading,
	"list":            extractor.BlockList,
	"index":           extractor.BlockList,
	"table":           extractor.BlockTable,
	"image":           extractor.BlockImage,
	"chart":           extractor.BlockChart,
	"equation":        extractor.BlockFormula,
	"code":            extractor.BlockCode,
	"algorithm":       extractor.BlockCode,
	"header":          extractor.BlockHeader,
	"footer":          extractor.BlockFooter,
	"page_footnote":   extractor.BlockFootnote,
	"page_number":     extractor.BlockPageNumber,
	"aside_text":      extractor.BlockNote,
	"seal":            extractor.BlockSeal,
}
