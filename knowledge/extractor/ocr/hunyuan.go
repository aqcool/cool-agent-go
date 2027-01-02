package ocr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/internal/layout"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

// Hunyuan uses a chat completions endpoint. By default it requests line boxes.
// Document mode returns a Markdown page. Client must enforce the host's network policy.
type Hunyuan struct {
	Endpoint, Model, APIKey string
	Client                  *http.Client
	Document                bool
}

// SupportedFormats returns the image extensions accepted for OCR.
func (p Hunyuan) SupportedFormats() []string { return images() }

// Parse recognizes one image up to 64 MiB without closing the input.
func (p Hunyuan) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	raw, err := readInput(ctx, in, true)
	if err != nil {
		return nil, err
	}
	cfg, format, err := decodeProcessorImageConfig(raw)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Model) == "" {
		return nil, fmt.Errorf("hunyuan: missing model")
	}
	prompt := "检测并识别图中所有的文字行，请按从上到下、从左到右的阅读顺序进行识别。 输出格式为 JSON 数组，每个元素必须包含：\"box\": [xmin, ymin, xmax, ymax]（坐标需归一化到 [0, 1000] 范围内）；\"text\": \"识别出的文字内容\"。 注意：请直接输出 JSON 数组，不要包含任何多余的描述性文字。"
	if p.Document {
		prompt = "提取文档正文并按阅读顺序输出 Markdown；表格使用 HTML，公式使用 LaTeX，忽略页眉页脚。"
	}
	content := []any{map[string]string{"type": "text", "text": prompt}, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(raw)}}}
	request := map[string]any{"model": p.Model, "messages": []any{map[string]any{"role": "user", "content": content}}, "temperature": 0, "max_tokens": 16384}
	var response struct {
		Choices []struct {
			Message struct{ Content json.RawMessage }
		}
		Error *struct{ Message string }
	}
	if err := post(ctx, p.Client, strings.TrimRight(p.Endpoint, "/")+"/chat/completions", p.APIKey, request, &response); err != nil {
		return nil, err
	}
	if response.Error != nil && response.Error.Message != "" {
		return nil, fmt.Errorf("hunyuan: %s", response.Error.Message)
	}
	if len(response.Choices) == 0 {
		return nil, fmt.Errorf("hunyuan: no choices")
	}
	msg := response.Choices[0].Message.Content
	var text string
	if json.Unmarshal(msg, &text) != nil {
		var parts []struct{ Text string }
		if err := json.Unmarshal(msg, &parts); err != nil {
			return nil, err
		}
		for _, part := range parts {
			if t := strings.TrimSpace(part.Text); t != "" {
				text += t + "\n"
			}
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("hunyuan: empty result")
	}
	if p.Document {
		span := location.Span{Page: 1}
		block := layout.Block("page", text, &span, map[string]any{"order": 0, "source": "document_parsing", "structured": true})
		return document([]extractor.Page{{Width: float64(cfg.Width), Height: float64(cfg.Height)}}, []extractor.Block{block})
	}
	items, err := spotting(text)
	if err != nil {
		return nil, err
	}
	var blocks []extractor.Block
	for i, item := range items {
		b := item.Box
		span, err := layout.Span(1, float64(cfg.Width), float64(cfg.Height), layout.Rectangle(b[0], b[1], b[2], b[3]), true)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, layout.Block("text", item.Text, &span, map[string]any{"order": i, "source": "spotting_json"}))
	}
	return document([]extractor.Page{{Width: float64(cfg.Width), Height: float64(cfg.Height)}}, blocks)
}

type spottingItem struct {
	Box  []float64 `json:"box"`
	Text string    `json:"text"`
}

func spotting(value string) ([]spottingItem, error) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "```") {
		lines := strings.Split(value, "\n")
		if len(lines) < 3 || !strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			return nil, fmt.Errorf("HunyuanOCR spotting response has an unterminated code fence")
		}
		value = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
	}
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.DisallowUnknownFields()
	var items []spottingItem
	if err := decoder.Decode(&items); err != nil {
		return nil, fmt.Errorf("decode HunyuanOCR spotting_json: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("HunyuanOCR spotting_json contains no text items")
	}
	for index := range items {
		item := &items[index]
		if len(item.Box) != 4 {
			return nil, fmt.Errorf("HunyuanOCR spotting_json item %d box must contain four coordinates", index)
		}
		for _, coordinate := range item.Box {
			if math.IsNaN(coordinate) || math.IsInf(coordinate, 0) || coordinate < 0 || coordinate > 1000 {
				return nil, fmt.Errorf("HunyuanOCR spotting_json item %d coordinate is outside 0..1000", index)
			}
		}
		if item.Box[2] < item.Box[0] || item.Box[3] < item.Box[1] {
			return nil, fmt.Errorf("HunyuanOCR spotting_json item %d box has negative size", index)
		}
		item.Text = strings.TrimSpace(item.Text)
		if item.Text == "" {
			return nil, fmt.Errorf("HunyuanOCR spotting_json item %d text is empty", index)
		}
	}
	return items, nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return fmt.Errorf("decode HunyuanOCR spotting_json trailing data: %w", err)
	}
	return fmt.Errorf("HunyuanOCR spotting_json contains trailing data")
}
