package docbolt

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

var _ extractor.Parser = (*Client)(nil)

// Parse 对 PDF 默认逐页自动选择文字层或 OCR，图片直接识别。
func (c *Client) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	opts := c.parseOptions
	ocr := opts.Options
	ocr.Layout = true
	ocr.Blocks = opts.Text == nil || *opts.Text
	media, _, _ := strings.Cut(in.ContentType, ";")
	if strings.EqualFold(media, "application/pdf") || strings.EqualFold(filepath.Ext(in.Filename), ".pdf") {
		ocr.RouteTable, ocr.RouteFormula = "", ""
		if opts.Mode == "" {
			opts.Mode = "auto"
		}
		result, err := c.RecognizePDF(ctx, in.Reader, PDFOptions{
			Options:    ocr,
			Mode:       opts.Mode,
			DPI:        opts.DPI,
			Autorotate: opts.Autorotate,
		})
		if err != nil {
			return nil, err
		}
		return Convert(result.Pages)
	}
	page, err := c.Recognize(ctx, in.Reader, ocr)
	if err != nil {
		return nil, err
	}
	return Convert([]Page{*page})
}

// Convert 将同一文档的原生页面转成布局，保留空白页，允许流式结果乱序到达。
func Convert(pages []Page) (*extractor.Document, error) {
	if len(pages) == 0 {
		return nil, fmt.Errorf("docbolt: no pages")
	}
	ordered := make([]*Page, len(pages))
	for i := range pages {
		p := &pages[i]
		idx := p.PageIndex
		if p.Number > 0 {
			idx = p.Number - 1
		}
		if idx < 0 || idx >= len(pages) || ordered[idx] != nil {
			return nil, fmt.Errorf("docbolt: invalid or duplicate page %d", idx+1)
		}
		if p.Results == nil && p.Layout == nil && p.Blocks == nil && p.Tables == nil && p.Formulas == nil {
			return nil, fmt.Errorf("docbolt: missing layout results for page %d", idx+1)
		}
		ordered[idx] = p
	}
	doc := &extractor.Document{Blocks: []extractor.Block{}}
	for i, p := range ordered {
		doc.Pages = append(doc.Pages, extractor.Page{Width: float64(p.Width), Height: float64(p.Height), Rotation: p.Orientation})
		for _, b := range p.blocks(i + 1) {
			b.ID = strconv.Itoa(len(doc.Blocks) + 1)
			doc.Blocks = append(doc.Blocks, b)
		}
	}
	return doc, nil
}

type pageRegion struct {
	layout Layout
	detail Region
}

func (r pageRegion) structured() bool {
	return r.detail.HTML != "" || r.detail.LaTeX != ""
}

func (p *Page) blocks(page int) []extractor.Block {
	regions, order := p.indexRegions()
	out := make([]extractor.Block, 0, len(order))
	paragraphs := make(map[int]bool)
	for _, b := range p.Blocks {
		r := regions[b.LayoutID]
		// Several paragraphs can refer to the same complete table or formula.
		if paragraphs[b.LayoutID] && r.structured() {
			continue
		}
		out = append(out, p.makeBlock(page, b.Class, b.Content, b.Box, nil, r))
		paragraphs[b.LayoutID] = true
	}

	lines := make(map[int]bool)
	next := 0
	for _, i := range p.lineOrder() {
		line := p.Results[i]
		var r pageRegion
		if line.LayoutID != nil {
			id := *line.LayoutID
			r = regions[id]
			if paragraphs[id] || (lines[id] && r.structured()) {
				continue
			}
			lines[id] = true
		}
		out = append(out, p.makeBlock(page, r.layout.Class, line.Text, line.Box, line.Confidence, r))
		// Never move a line ahead of an earlier line in the OCR reading order.
		next = insertByPosition(out, next) + 1
	}

	for _, id := range order {
		if paragraphs[id] || lines[id] {
			continue
		}
		r := regions[id]
		out = append(out, p.makeBlock(page, r.layout.Class, "", nil, nil, r))
		insertByPosition(out, 0)
	}
	return out
}

func (p *Page) indexRegions() (map[int]pageRegion, []int) {
	regions := make(map[int]pageRegion, len(p.Layout))
	order := make([]int, 0, len(p.Layout))
	for _, l := range p.Layout {
		regions[l.ID] = pageRegion{layout: l}
		order = append(order, l.ID)
	}
	for _, items := range [][]Region{p.Tables, p.Formulas} {
		for _, item := range items {
			r, ok := regions[item.LayoutID]
			if !ok {
				order = append(order, item.LayoutID)
			}
			r.detail = item
			regions[item.LayoutID] = r
		}
	}
	return regions, order
}

// Insert the last block by its top edge without reordering existing blocks.
func insertByPosition(blocks []extractor.Block, start int) int {
	i := len(blocks) - 1
	for i > start {
		a, b := blocks[i-1].Locations[0].Box, blocks[i].Locations[0].Box
		if a == nil || b == nil || a[1] <= b[1] {
			break
		}
		blocks[i-1], blocks[i] = blocks[i], blocks[i-1]
		i--
	}
	return i
}

func (p *Page) makeBlock(page int, class, text string, box Box, confidence *float32, r pageRegion) extractor.Block {
	if len(box) == 0 {
		box = r.layout.Box
	}
	if len(box) == 0 {
		box = r.detail.Box
	}
	if confidence == nil {
		confidence = r.layout.Confidence
	}
	if r.detail.Confidence != nil {
		confidence = r.detail.Confidence
	}
	b := extractor.Block{
		Type:       classType(class),
		Text:       text,
		Confidence: confidence,
		Locations:  []location.Span{{Page: page, Box: p.normalize(box)}},
	}
	if r.detail.HTML != "" {
		b.Type, b.Table, b.Text = extractor.BlockTable, &extractor.Table{HTML: r.detail.HTML}, ""
	} else if r.detail.LaTeX != "" {
		b.Type, b.Text = extractor.BlockFormula, r.detail.LaTeX
	}
	return b
}

func (p *Page) lineOrder() []int {
	order := make([]int, 0, len(p.Results))
	seen := make([]bool, len(p.Results))
	for _, i := range p.ReadingOrder {
		if i >= 0 && i < len(seen) && !seen[i] {
			order = append(order, i)
			seen[i] = true
		}
	}
	for i := range p.Results {
		if !seen[i] {
			order = append(order, i)
		}
	}
	return order
}

func (p *Page) normalize(points Box) *[4]float32 {
	if len(points) == 0 || p.Width <= 0 || p.Height <= 0 {
		return nil
	}
	b := [4]float32{1, 1, 0, 0}
	for _, pt := range points {
		x := max(0, min(1, pt[0]/float32(p.Width)))
		y := max(0, min(1, pt[1]/float32(p.Height)))
		b[0], b[1], b[2], b[3] = min(b[0], x), min(b[1], y), max(b[2], x), max(b[3], y)
	}
	return &b
}

var classes = map[string]extractor.BlockType{
	"doc_title":       extractor.BlockTitle,
	"paragraph_title": extractor.BlockHeading,
	"header":          extractor.BlockHeader,
	"footer":          extractor.BlockFooter,
	"number":          extractor.BlockPageNumber,
	"footnote":        extractor.BlockFootnote,
	"vision_footnote": extractor.BlockFootnote,
	"figure_title":    extractor.BlockCaption,
	"chart":           extractor.BlockChart,
	"image":           extractor.BlockImage,
	"header_image":    extractor.BlockImage,
	"footer_image":    extractor.BlockImage,
	"display_formula": extractor.BlockFormula,
	"inline_formula":  extractor.BlockFormula,
	"table":           extractor.BlockTable,
	"seal":            extractor.BlockSeal,
	"aside_text":      extractor.BlockNote,
	"algorithm":       extractor.BlockCode,
}

func classType(class string) extractor.BlockType {
	if t, ok := classes[class]; ok {
		return t
	}
	return extractor.BlockText
}
