package ocr

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/internal/layout"
	turboocr "github.com/aqcool/cool-agent-go/knowledge/extractor/ocr/internal/pb"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

// Turbo recognizes images and optionally PDFs using the advertised gRPC features.
type Turbo struct {
	Endpoint string
	Features []string
}

// SupportedFormats includes PDF when the service advertises it.
func (p Turbo) SupportedFormats() []string {
	formats := images()
	if featureSet(p.Features)["pdf"] {
		formats = append(formats, ".pdf")
	}
	return formats
}

// Parse uses a per-call gRPC connection and preserves page order and coordinates.
func (p Turbo) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	pdf := strings.EqualFold(filepath.Ext(in.Filename), ".pdf") || strings.EqualFold(in.ContentType, "application/pdf")
	features := featureSet(p.Features)
	if !features["grpc"] || pdf && !features["pdf"] {
		return nil, fmt.Errorf("turboocr: required gRPC or PDF capability missing")
	}
	payload, err := readInput(ctx, in, !pdf)
	if err != nil {
		return nil, err
	}
	client, err := dialTurbo(p.Endpoint)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	jsonResponse := features["json_bytes"]
	wantLayout := jsonResponse && features["layout"]
	if pdf {
		response, err := client.RecognizePDF(ctx, &turboocr.OCRPDFRequest{
			PdfData:      payload,
			Mode:         "auto",
			Layout:       wantLayout,
			AsBlocks:     wantLayout && features["blocks"],
			ReadingOrder: wantLayout && features["reading_order"],
			Tables:       jsonResponse && features["table"],
			Formulas:     jsonResponse && features["formula"],
		})

		if err != nil {
			return nil, err
		}
		return convertTurboPDF(response.GetPages())
	}
	response, err := client.Recognize(ctx, &turboocr.OCRRequest{
		Image:        payload,
		Layout:       wantLayout,
		AsBlocks:     wantLayout && features["blocks"],
		ReadingOrder: wantLayout && features["reading_order"],
		Tables:       jsonResponse && features["table"],
		Formulas:     jsonResponse && features["formula"],
	})
	if err != nil {
		return nil, err
	}
	width, height, err := decodeImageDimensions(payload)
	if err != nil {
		return nil, err
	}

	return convertTurboOCRImage(response, width, height)
}

func featureSet(features []string) map[string]bool {
	result := make(map[string]bool, len(features))
	for _, feature := range features {
		if normalized := strings.ToLower(strings.TrimSpace(feature)); normalized != "" {
			result[normalized] = true
		}
	}
	return result
}

type turboOCRJSONPage struct {
	Results      []turboOCRJSONResult  `json:"results"`
	Layout       []turboOCRJSONLayout  `json:"layout"`
	ReadingOrder []int                 `json:"reading_order"`
	Blocks       []turboOCRJSONBlock   `json:"blocks"`
	Tables       []turboOCRJSONTable   `json:"tables"`
	Formulas     []turboOCRJSONFormula `json:"formulas"`
}

type turboOCRJSONResult struct {
	ID          int         `json:"id"`
	Text        string      `json:"text"`
	Confidence  float64     `json:"confidence"`
	BoundingBox [][]float64 `json:"bounding_box"`
	Source      string      `json:"source"`
	LayoutID    *int        `json:"layout_id"`
}

type turboOCRJSONLayout struct {
	ID          int         `json:"id"`
	Class       string      `json:"class"`
	ClassID     int         `json:"class_id"`
	Confidence  float64     `json:"confidence"`
	BoundingBox [][]float64 `json:"bounding_box"`
}

type turboOCRJSONBlock struct {
	ID          int         `json:"id"`
	LayoutID    int         `json:"layout_id"`
	Class       string      `json:"class"`
	BoundingBox [][]float64 `json:"bounding_box"`
	Content     string      `json:"content"`
	OrderIndex  int         `json:"order_index"`
}

type turboOCRJSONTable struct {
	LayoutID    int         `json:"layout_id"`
	HTML        string      `json:"html"`
	Confidence  float64     `json:"confidence"`
	BoundingBox [][]float64 `json:"bounding_box"`
}

type turboOCRJSONFormula struct {
	LayoutID    int         `json:"layout_id"`
	Latex       string      `json:"latex"`
	Confidence  float64     `json:"confidence"`
	BoundingBox [][]float64 `json:"bounding_box"`
}

func convertTurboOCRImage(response *turboocr.OCRResponse, width, height int32) (*extractor.Document, error) {
	if response == nil {
		return nil, fmt.Errorf("TurboOCR returned an empty image response")
	}
	if message := strings.TrimSpace(response.GetError()); message != "" {
		return nil, fmt.Errorf("TurboOCR image recognition failed: %s", message)
	}
	page := &turboocr.OCRPageResult{PageNumber: 1, Width: width, Height: height, Results: response.GetResults(), JsonResponse: response.GetJsonResponse()}
	payload := turboOCRJSONPage{}
	if len(response.GetJsonResponse()) > 0 {
		if err := json.Unmarshal(response.GetJsonResponse(), &payload); err != nil {
			return nil, fmt.Errorf("decode TurboOCR image JSON: %w", err)
		}
	} else {
		payload.Results = structuredTurboOCRResults(response.GetResults())
		payload.ReadingOrder = make([]int, 0, len(response.GetReadingOrder()))
		for _, index := range response.GetReadingOrder() {
			payload.ReadingOrder = append(payload.ReadingOrder, int(index))
		}
	}

	blocks, err := convertTurboOCRPayload(page, payload)
	if err != nil {
		return nil, err
	}
	return document([]extractor.Page{{Width: float64(width), Height: float64(height)}}, blocks)
}

func convertTurboOCRPage(page *turboocr.OCRPageResult) ([]extractor.Block, error) {
	if page == nil {
		return nil, fmt.Errorf("TurboOCR returned an empty PDF page")
	}
	payload := turboOCRJSONPage{}
	if len(page.GetJsonResponse()) > 0 {
		if err := json.Unmarshal(page.GetJsonResponse(), &payload); err != nil {
			return nil, fmt.Errorf("decode TurboOCR page %d JSON: %w", page.GetPageNumber(), err)
		}
	} else {
		payload.Results = structuredTurboOCRResults(page.GetResults())
	}
	return convertTurboOCRPayload(page, payload)
}

func convertTurboOCRPayload(
	page *turboocr.OCRPageResult,
	payload turboOCRJSONPage,
) ([]extractor.Block, error) {
	layouts := make(map[int]turboOCRJSONLayout, len(payload.Layout))
	for _, item := range payload.Layout {
		layouts[item.ID] = item
	}
	tables := make(map[int]turboOCRJSONTable, len(payload.Tables))
	for _, item := range payload.Tables {
		if strings.TrimSpace(item.HTML) != "" {
			tables[item.LayoutID] = item
		}
	}
	formulas := make(map[int]turboOCRJSONFormula, len(payload.Formulas))
	for _, item := range payload.Formulas {
		if strings.TrimSpace(item.Latex) != "" {
			formulas[item.LayoutID] = item
		}
	}
	usedLayouts := make(map[int]bool)
	blocks, err := appendTurboOCRAggregateBlocks(nil, page, payload.Blocks, layouts, tables, formulas, usedLayouts)
	if err != nil {
		return nil, err
	}
	if len(payload.Blocks) == 0 {
		blocks, err = appendTurboOCRResultBlocks(blocks, page, payload, layouts, tables, formulas, usedLayouts)
		if err != nil {
			return nil, err
		}
	}
	blocks, err = appendTurboOCRUnmatchedStructure(blocks, page, tables, formulas, usedLayouts)
	if err != nil {
		return nil, err
	}
	return blocks, nil
}

func appendTurboOCRAggregateBlocks(
	destination []extractor.Block,
	page *turboocr.OCRPageResult,
	items []turboOCRJSONBlock,
	layouts map[int]turboOCRJSONLayout,
	tables map[int]turboOCRJSONTable,
	formulas map[int]turboOCRJSONFormula,
	usedLayouts map[int]bool,
) ([]extractor.Block, error) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].OrderIndex < items[j].OrderIndex })
	for _, item := range items {
		class, content := item.Class, strings.TrimSpace(item.Content)
		var kind string
		box := item.BoundingBox
		confidence := float64(0)
		if layout, ok := layouts[item.LayoutID]; ok {
			if class == "" {
				class = layout.Class
			}
			confidence = layout.Confidence
			if len(box) == 0 {
				box = layout.BoundingBox
			}
		}
		if table, ok := tables[item.LayoutID]; ok {
			content, kind, box, confidence = strings.TrimSpace(table.HTML), "table", table.BoundingBox, table.Confidence
		} else if formula, ok := formulas[item.LayoutID]; ok {
			content, kind, box, confidence = renderTurboOCRFormula(formula.Latex, class), "formula", formula.BoundingBox, formula.Confidence
		} else {
			content, kind = renderTurboOCRText(class, content)
		}
		if content == "" {
			continue
		}
		block, err := turboOCRDocumentBlock(
			page, item.OrderIndex, item.LayoutID, class, kind, content, confidence, box, "",
		)
		if err != nil {
			return nil, err
		}
		usedLayouts[item.LayoutID] = true
		destination = append(destination, block)
	}
	return destination, nil
}

func appendTurboOCRResultBlocks(
	destination []extractor.Block,
	page *turboocr.OCRPageResult,
	payload turboOCRJSONPage,
	layouts map[int]turboOCRJSONLayout,
	tables map[int]turboOCRJSONTable,
	formulas map[int]turboOCRJSONFormula,
	usedLayouts map[int]bool,
) ([]extractor.Block, error) {
	order := append([]int(nil), payload.ReadingOrder...)
	if len(order) == 0 {
		order = make([]int, len(payload.Results))
		for index := range payload.Results {
			order[index] = index
		}
	}
	for position, index := range order {
		if index < 0 || index >= len(payload.Results) {
			continue
		}
		item := payload.Results[index]
		layoutID, class := -1, "text"
		if item.LayoutID != nil {
			layoutID = *item.LayoutID
			if layout, ok := layouts[layoutID]; ok {
				class = layout.Class
			}
		}
		if !usedLayouts[layoutID] {
			if table, ok := tables[layoutID]; ok {
				block, err := turboOCRDocumentBlock(
					page, position, layoutID, "table", "table", strings.TrimSpace(table.HTML),
					table.Confidence, table.BoundingBox, item.Source,
				)
				if err != nil {
					return nil, err
				}
				destination = append(destination, block)
				usedLayouts[layoutID] = true
				continue
			}
			if formula, ok := formulas[layoutID]; ok {
				block, err := turboOCRDocumentBlock(
					page, position, layoutID, class, "formula", renderTurboOCRFormula(formula.Latex, class),
					formula.Confidence, formula.BoundingBox, item.Source,
				)
				if err != nil {
					return nil, err
				}
				destination = append(destination, block)
				usedLayouts[layoutID] = true
				continue
			}
		}
		content, kind := renderTurboOCRText(class, item.Text)
		if content == "" {
			continue
		}
		block, err := turboOCRDocumentBlock(
			page, position, layoutID, class, kind, content, item.Confidence, item.BoundingBox, item.Source,
		)
		if err != nil {
			return nil, err
		}
		destination = append(destination, block)
	}
	return destination, nil
}

func appendTurboOCRUnmatchedStructure(
	destination []extractor.Block,
	page *turboocr.OCRPageResult,
	tables map[int]turboOCRJSONTable,
	formulas map[int]turboOCRJSONFormula,
	usedLayouts map[int]bool,
) ([]extractor.Block, error) {
	layoutIDs := make([]int, 0, len(tables)+len(formulas))
	for layoutID := range tables {
		if !usedLayouts[layoutID] {
			layoutIDs = append(layoutIDs, layoutID)
		}
	}
	for layoutID := range formulas {
		if !usedLayouts[layoutID] {
			layoutIDs = append(layoutIDs, layoutID)
		}
	}
	sort.Ints(layoutIDs)
	for _, layoutID := range layoutIDs {
		if usedLayouts[layoutID] {
			continue
		}
		if table, ok := tables[layoutID]; ok {
			block, err := turboOCRDocumentBlock(
				page, len(destination), layoutID, "table", "table", strings.TrimSpace(table.HTML),
				table.Confidence, table.BoundingBox, "",
			)
			if err != nil {
				return nil, err
			}
			destination = append(destination, block)
			usedLayouts[layoutID] = true
			continue
		}
		if formula, ok := formulas[layoutID]; ok {
			block, err := turboOCRDocumentBlock(
				page, len(destination), layoutID, "display_formula", "formula", renderTurboOCRFormula(formula.Latex, "display_formula"),
				formula.Confidence, formula.BoundingBox, "",
			)
			if err != nil {
				return nil, err
			}
			destination = append(destination, block)
			usedLayouts[layoutID] = true
		}
	}
	return destination, nil
}

func structuredTurboOCRResults(items []*turboocr.OCRResult) []turboOCRJSONResult {
	result := make([]turboOCRJSONResult, 0, len(items))
	for index, item := range items {
		if item == nil {
			continue
		}
		result = append(result, turboOCRJSONResult{
			ID: index, Text: item.GetText(), Confidence: float64(item.GetConfidence()),
			BoundingBox: turboOCRProtoBoundingBox(item.GetBoundingBox()),
		})
	}
	return result
}

func turboOCRProtoBoundingBox(items []*turboocr.BoundingBox) [][]float64 {
	result := make([][]float64, 0, len(items))
	for _, item := range items {
		if item == nil || len(item.GetX()) == 0 || len(item.GetY()) == 0 {
			continue
		}
		limit := min(len(item.GetX()), len(item.GetY()))
		for index := 0; index < limit; index++ {
			result = append(result, []float64{float64(item.GetX()[index]), float64(item.GetY()[index])})
		}
	}
	return result
}

func turboOCRDocumentBlock(
	page *turboocr.OCRPageResult,
	order, layoutID int,
	class, kind, content string,
	confidence float64,
	box [][]float64,
	source string,
) (extractor.Block, error) {
	span := location.Span{Page: int(page.GetPageNumber())}
	if len(box) > 0 {
		var err error
		span, err = layout.Span(int(page.GetPageNumber()), float64(page.GetWidth()), float64(page.GetHeight()), box, false)
		if err != nil {
			return extractor.Block{}, fmt.Errorf("normalize TurboOCR page %d coordinates: %w", page.GetPageNumber(), err)
		}
	}
	metadata := map[string]any{
		"order": order, "layout_class": class, "dpi": page.GetDpi(), "mode": page.GetMode(),
		"text_layer_quality": page.GetTextLayerQuality(),
	}
	if layoutID >= 0 {
		metadata["layout_id"] = layoutID
	}
	if strings.TrimSpace(source) != "" {
		metadata["source"] = source
	}
	block := layout.Block(kind, strings.TrimSpace(content), &span, metadata)
	value := float32(confidence)
	block.Confidence = &value
	return block, nil
}

func renderTurboOCRText(class, value string) (string, string) {
	content := strings.TrimSpace(value)
	if content == "" {
		return "", "text"
	}
	switch class {
	case "header", "header_image", "footer", "footer_image", "image", "chart", "seal":
		return "", "text"
	case "doc_title":
		return "# " + content, "heading"
	case "paragraph_title":
		return "## " + content, "heading"
	case "figure_title":
		return "### " + content, "heading"
	case "abstract":
		return "**Abstract** " + content, "text"
	case "aside_text":
		return "> " + strings.ReplaceAll(content, "\n", "\n> "), "text"
	case "algorithm":
		return "```algorithm\n" + content + "\n```", "text"
	case "reference", "reference_content":
		return "- " + content, "text"
	case "content":
		lines := strings.Split(content, "\n")
		for index := range lines {
			lines[index] = "- " + strings.TrimSpace(lines[index])
		}
		return strings.Join(lines, "\n"), "text"
	case "display_formula", "inline_formula":
		return renderTurboOCRFormula(content, class), "formula"
	default:
		return content, "text"
	}
}

func renderTurboOCRFormula(value, class string) string {
	latex := strings.TrimSpace(value)
	if latex == "" {
		return ""
	}
	if class == "inline_formula" {
		return "$" + latex + "$"
	}
	return "$$\n" + latex + "\n$$"
}

func convertTurboPDF(pages []*turboocr.OCRPageResult) (*extractor.Document, error) {
	var blocks []extractor.Block
	var docPages []extractor.Page
	for _, page := range pages {
		if page == nil || page.GetPageNumber() < 1 {
			return nil, fmt.Errorf("TurboOCR returned an invalid PDF page")
		}
		index := int(page.GetPageNumber()) - 1
		for len(docPages) <= index {
			docPages = append(docPages, extractor.Page{})
		}
		docPages[index] = extractor.Page{Width: float64(page.GetWidth()), Height: float64(page.GetHeight())}
		b, err := convertTurboOCRPage(page)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b...)
	}
	return document(docPages, blocks)
}
