package ocr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	paddleapi "github.com/PaddlePaddle/PaddleOCR/api_sdk/go"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/internal/layout"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

// Paddle calls the official PaddleOCR SDK or a self-hosted PaddleX service.
// Client is required for requests and provider-supplied image URLs.
type Paddle struct {
	Endpoint, Model, Token string
	Client                 *http.Client
	// SelfHosted selects PaddleX HTTP endpoints.
	SelfHosted bool
	// Document selects layout parsing instead of image OCR.
	Document bool
}

// SupportedFormats lists candidate images and document extensions.
func (p Paddle) SupportedFormats() []string {
	if p.Document {
		return append(images(), ".pdf", ".docx", ".pptx", ".xlsx")
	}
	return images()
}

type paddlePage struct {
	PrunedResult paddleResult `json:"prunedResult"`
	Markdown     struct {
		Text string `json:"text"`
	} `json:"markdown"`
	InputImage string `json:"inputImage"`
}

type paddleResult struct {
	PageIndex      *int `json:"page_index"`
	ParsingResList []struct {
		BlockBBox    boundingBox `json:"block_bbox"`
		BlockContent string      `json:"block_content"`
		BlockLabel   string      `json:"block_label"`
		SubLabel     string      `json:"sub_label"`
	} `json:"parsing_res_list"`
	OverallOCRRes *struct {
		RecTexts  []string      `json:"rec_texts"`
		RecPolys  [][][]float64 `json:"rec_polys"`
		RecScores []float64     `json:"rec_scores"`
		RecBoxes  []boundingBox `json:"rec_boxes"`
	} `json:"overall_ocr_res"`
}

// Parse sends a single image (64 MiB) or document (250 MiB) and preserves page order.
func (p Paddle) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	if p.Client == nil {
		return nil, fmt.Errorf("paddleocr: missing HTTP client")
	}
	raw, err := readInput(ctx, in, !p.Document)
	if err != nil {
		return nil, err
	}
	var cfg image.Config
	ext := filepath.Ext(in.Filename)
	if !p.Document {
		var format string
		cfg, format, err = decodeProcessorImageConfig(raw)
		if err != nil {
			return nil, err
		}
		ext = "." + format
		if format == "jpeg" {
			ext = ".jpg"
		}
	}
	pages, err := p.pages(ctx, in.Filename, ext, raw)
	if err != nil {
		return nil, err
	}
	var blocks []extractor.Block
	var docPages []extractor.Page
	for i, page := range pages {
		if page.PrunedResult.PageIndex != nil {
			i = *page.PrunedResult.PageIndex
		}
		w, h := float64(cfg.Width), float64(cfg.Height)
		if p.Document && paddlePageHasCoordinates(page.PrunedResult) {
			w, h, err = p.pageDimensions(ctx, page.InputImage)
			if err != nil {
				return nil, err
			}
		}
		for len(docPages) <= i {
			docPages = append(docPages, extractor.Page{})
		}
		docPages[i] = extractor.Page{Width: w, Height: h}
		b, err := convertPaddlePage(page.PrunedResult, i, w, h)
		if err != nil {
			return nil, err
		}
		if t := strings.TrimSpace(page.Markdown.Text); len(b) == 0 && t != "" {
			span := location.Span{Page: i + 1}
			b = append(b, layout.Block("text", t, &span, map[string]any{"order": 0}))
		}
		blocks = append(blocks, b...)
	}
	return document(docPages, blocks)
}

func (p Paddle) pages(ctx context.Context, filename, ext string, raw []byte) ([]paddlePage, error) {
	if p.SelfHosted {
		path, kind := "/ocr", 1
		if p.Document {
			path, kind = "/layout-parsing", paddleFileType(filename)
		}
		var resp struct {
			ErrorCode int
			ErrorMsg  string
			Result    struct{ OCRResults, LayoutParsingResults []paddlePage }
		}
		err := post(ctx, p.Client, strings.TrimRight(p.Endpoint, "/")+path, p.Token, map[string]any{"file": raw, "fileType": kind}, &resp)
		if err != nil {
			return nil, err
		}
		if resp.ErrorCode != 0 {
			return nil, fmt.Errorf("paddleocr: %d: %s", resp.ErrorCode, resp.ErrorMsg)
		}
		if p.Document {
			return resp.Result.LayoutParsingResults, nil
		}
		return resp.Result.OCRResults, nil
	}
	if p.Token == "" {
		return nil, fmt.Errorf("paddleocr: missing access token")
	}
	client, err := paddleapi.NewClient(paddleapi.WithToken(p.Token), paddleapi.WithBaseURL(strings.TrimRight(p.Endpoint, "/")), paddleapi.WithHTTPClient(p.Client), paddleapi.WithRequestTimeout(2*time.Minute), paddleapi.WithPollTimeout(15*time.Minute))
	if err != nil {
		return nil, err
	}
	path, cleanup, err := writeProcessorTempFile("paddle-*", ext, raw)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	var pages []paddlePage
	if p.Document {
		resp, err := client.ParseDocument(ctx, &paddleapi.DocParsingRequest{Model: p.Model, FilePath: path})
		if err != nil {
			return nil, err
		}
		for _, item := range resp.Pages {
			parsed, err := decodePaddleStructure(item.PrunedResult)
			if err != nil {
				return nil, err
			}
			page := paddlePage{PrunedResult: parsed, InputImage: item.InputImageURL}
			page.Markdown.Text = item.MarkdownText
			pages = append(pages, page)
		}
	} else {
		resp, err := client.OCR(ctx, &paddleapi.OCRRequest{Model: p.Model, FilePath: path})
		if err != nil {
			return nil, err
		}
		for _, item := range resp.Pages {
			parsed, err := decodePaddleStructure(item.PrunedResult)
			if err != nil {
				return nil, err
			}
			pages = append(pages, paddlePage{PrunedResult: parsed})
		}
	}
	return pages, nil
}

func convertPaddlePage(result paddleResult, pageIndex int, width, height float64) ([]extractor.Block, error) {
	blocks := make([]extractor.Block, 0, len(result.ParsingResList))
	for index, item := range result.ParsingResList {
		content := strings.TrimSpace(item.BlockContent)
		if content == "" {
			continue
		}
		span := location.Span{Page: pageIndex + 1}
		if paddleBoundingBoxPresent(item.BlockBBox) {
			if width <= 0 || height <= 0 {
				return nil, fmt.Errorf("PaddleOCR page %d returned pixel coordinates without source dimensions", pageIndex+1)
			}
			b := item.BlockBBox
			var err error
			span, err = layout.Span(pageIndex+1, width, height, layout.Rectangle(b.X0, b.Y0, b.X1, b.Y1), false)
			if err != nil {
				return nil, fmt.Errorf("normalize PaddleOCR page %d block %d: %w", pageIndex+1, index, err)
			}
		}
		blocks = append(blocks, layout.Block(paddleBlockKind(item.BlockLabel), content, &span, map[string]any{"order": index, "label": item.BlockLabel, "sub_label": item.SubLabel}))
	}
	if len(blocks) == 0 && result.OverallOCRRes != nil {
		for index, text := range result.OverallOCRRes.RecTexts {
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			span := location.Span{Page: pageIndex + 1}
			if index < len(result.OverallOCRRes.RecPolys) {
				if width <= 0 || height <= 0 {
					return nil, fmt.Errorf("PaddleOCR page %d returned pixel coordinates without source dimensions", pageIndex+1)
				}
				var err error
				span, err = layout.Span(pageIndex+1, width, height, result.OverallOCRRes.RecPolys[index], false)
				if err != nil {
					return nil, fmt.Errorf("normalize PaddleOCR page %d line %d: %w", pageIndex+1, index, err)
				}
			}
			block := layout.Block("text", text, &span, map[string]any{"order": index})
			if index < len(result.OverallOCRRes.RecScores) {
				confidence := float32(result.OverallOCRRes.RecScores[index])
				block.Confidence = &confidence
			}
			blocks = append(blocks, block)
		}
	}
	return blocks, nil
}

func decodePaddleStructure(value any) (paddleResult, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return paddleResult{}, fmt.Errorf("encode PaddleOCR structured result: %w", err)
	}
	var result paddleResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return paddleResult{}, fmt.Errorf("decode PaddleOCR structured result: %w", err)
	}
	return result, nil
}

func paddlePageHasCoordinates(result paddleResult) bool {
	for _, item := range result.ParsingResList {
		if paddleBoundingBoxPresent(item.BlockBBox) {
			return true
		}
	}
	return result.OverallOCRRes != nil && (len(result.OverallOCRRes.RecPolys) > 0 || len(result.OverallOCRRes.RecBoxes) > 0)
}

func paddleBoundingBoxPresent(box boundingBox) bool {
	return box.X1 > box.X0 && box.Y1 > box.Y0
}

func (p Paddle) pageDimensions(ctx context.Context, source string) (float64, float64, error) {
	data, err := p.readProcessorImage(ctx, source)
	if err != nil {
		return 0, 0, err
	}
	width, height, err := decodeImageDimensions(data)
	return float64(width), float64(height), err
}

func (p Paddle) readProcessorImage(ctx context.Context, source string) ([]byte, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, fmt.Errorf("provider did not return the processed page image")
	}
	if comma := strings.Index(source, ","); strings.HasPrefix(source, "data:") && comma >= 0 {
		source = source[comma+1:]
	}
	if decoded, err := base64.StdEncoding.DecodeString(source); err == nil && len(decoded) > 0 {
		return decoded, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid provider page image URL: %w", err)
	}
	response, err := p.Client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download provider page image: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("download provider page image returned status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (64<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > (64 << 20) {
		return nil, fmt.Errorf("provider page image exceeds %d bytes", (64 << 20))
	}
	return data, nil
}

func writeProcessorTempFile(pattern, extension string, payload []byte) (string, func(), error) {
	if extension == "" {
		extension = ".bin"
	}
	file, err := os.CreateTemp("", pattern+extension)
	if err != nil {
		return "", nil, err
	}
	path := file.Name()
	cleanup := func() { _ = os.Remove(path) }
	if _, err := file.Write(payload); err != nil {
		_ = file.Close()
		cleanup()
		return "", nil, err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

func paddleFileType(filename string) int {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".pdf":
		return 0
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".tif", ".tiff", ".bmp":
		return 1
	default:
		return 2
	}
}

func paddleBlockKind(label string) string {
	normalized := strings.ToLower(strings.TrimSpace(label))
	switch {
	case strings.Contains(normalized, "table"):
		return "table"
	case strings.Contains(normalized, "formula"), strings.Contains(normalized, "equation"):
		return "formula"
	case strings.Contains(normalized, "image"), strings.Contains(normalized, "figure"), strings.Contains(normalized, "chart"):
		return "image"
	case strings.Contains(normalized, "title"), strings.Contains(normalized, "heading"):
		return "heading"
	default:
		return "text"
	}
}

type boundingBox struct {
	X0 float64 `json:"x0"`
	Y0 float64 `json:"y0"`
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
}

func (b *boundingBox) UnmarshalJSON(data []byte) error {
	var values []float64
	if err := json.Unmarshal(data, &values); err == nil {
		return b.fromCoordinates(values)
	}
	var points [][]float64
	if err := json.Unmarshal(data, &points); err != nil {
		return fmt.Errorf("bounding box must be a flat coordinate array or polygon points: %w", err)
	}
	if len(points) < 2 {
		return fmt.Errorf("bounding box polygon must contain at least 2 points")
	}
	values = make([]float64, 0, len(points)*2)
	for _, point := range points {
		if len(point) != 2 {
			return fmt.Errorf("bounding box polygon points must contain x and y")
		}
		values = append(values, point[0], point[1])
	}
	return b.fromCoordinates(values)
}

func (b *boundingBox) fromCoordinates(values []float64) error {
	if len(values) == 4 {
		b.X0, b.Y0, b.X1, b.Y1 = values[0], values[1], values[2], values[3]
		return b.validate()
	}
	if len(values) < 8 || len(values)%2 != 0 {
		return fmt.Errorf("bounding box must contain 4 coordinates or polygon points")
	}
	b.X0, b.Y0 = values[0], values[1]
	b.X1, b.Y1 = b.X0, b.Y0
	for index := 2; index < len(values); index += 2 {
		b.X0 = math.Min(b.X0, values[index])
		b.Y0 = math.Min(b.Y0, values[index+1])
		b.X1 = math.Max(b.X1, values[index])
		b.Y1 = math.Max(b.Y1, values[index+1])
	}
	return b.validate()
}

func (b boundingBox) validate() error {
	if math.IsNaN(b.X0) || math.IsNaN(b.Y0) || math.IsNaN(b.X1) || math.IsNaN(b.Y1) {
		return fmt.Errorf("bounding box contains NaN")
	}
	if b.X1 < b.X0 || b.Y1 < b.Y0 {
		return fmt.Errorf("bounding box has negative size")
	}
	return nil
}
