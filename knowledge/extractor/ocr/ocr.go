// Package ocr provides image and document parsers for OCR services.
package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func images() []string {
	return []string{".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".tif", ".tiff"}
}

func readInput(ctx context.Context, in extractor.Input, image bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit := int64(250 << 20)
	if image {
		limit = 64 << 20
	}
	if in.Reader == nil || in.Size > limit {
		return nil, fmt.Errorf("ocr: missing or oversized input")
	}
	b, err := io.ReadAll(io.LimitReader(in.Reader, limit+1))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || int64(len(b)) > limit {
		return nil, fmt.Errorf("ocr: empty input or exceeds %d bytes", limit)
	}
	return b, nil
}

func document(pages []extractor.Page, blocks []extractor.Block) (*extractor.Document, error) {
	if len(blocks) == 0 {
		return nil, fmt.Errorf("ocr: no readable content")
	}
	for i := range blocks {
		blocks[i].ID = strconv.Itoa(i + 1)
	}
	return &extractor.Document{Pages: pages, Blocks: blocks}, nil
}

func decodeImageDimensions(payload []byte) (int32, int32, error) {
	config, _, err := decodeProcessorImageConfig(payload)
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return 0, 0, fmt.Errorf("decode OCR source image dimensions: %w", err)
	}
	if int64(config.Width) > int64(math.MaxInt32) || int64(config.Height) > int64(math.MaxInt32) {
		return 0, 0, fmt.Errorf("OCR source image dimensions exceed int32")
	}
	return int32(config.Width), int32(config.Height), nil
}

func decodeProcessorImageConfig(payload []byte) (image.Config, string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(payload))
	if err != nil {
		return image.Config{}, "", err
	}
	return config, strings.ToLower(strings.TrimSpace(format)), nil
}

func post(ctx context.Context, client *http.Client, url, token string, in, out any) error {
	if client == nil {
		return fmt.Errorf("ocr: missing HTTP client")
	}
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	const limit = 32 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(body) > limit {
		return fmt.Errorf("ocr: response too large")
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("ocr: %s: %.500s", resp.Status, body)
	}
	return json.Unmarshal(body, out)
}
