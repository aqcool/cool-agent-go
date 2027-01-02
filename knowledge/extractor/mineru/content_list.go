package mineru

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/internal/layout"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

// WithBatchUpload selects the hosted v4 signed-upload API for Parse. It requires
// an API key. Use WithHTTPClient to restrict outgoing requests to trusted destinations.
func WithBatchUpload(model string) Option {
	return func(c *Client) { c.protocol = "batch"; c.model = model }
}

// WithLegacyFileParse selects the unversioned /file_parse multipart API and
// content-list ZIP output for Parse. It is distinct from the v1 file service.
func WithLegacyFileParse(backend string) Option {
	return func(c *Client) { c.protocol = "legacy"; c.model = backend }
}

func (c *Client) requestContentList(ctx context.Context, in extractor.Input) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Reader == nil {
		return nil, fmt.Errorf("mineru: missing input")
	}
	const limit = 250 << 20
	size, err := readerSize(in.Reader)
	if err != nil {
		return nil, err
	}
	if size < 0 {
		data, err := readLimited(in.Reader, limit, "input")
		if err != nil {
			return nil, err
		}
		in.Reader, size = bytes.NewReader(data), int64(len(data))
	}
	if size == 0 || size > limit {
		return nil, fmt.Errorf("mineru: invalid input size %d", size)
	}
	if in.Filename == "." || in.Filename == "" {
		in.Filename = "document.bin"
	}
	if c.protocol == "batch" {
		return c.batch(ctx, in.Filename, in.Reader, size)
	}
	resp, err := c.postFile(ctx, "/file_parse", "files", in.Filename, http.MaxBytesReader(nil, io.NopCloser(in.Reader), limit), url.Values{
		"backend": {c.model}, "parse_method": {"auto"}, "return_md": {"true"},
		"return_content_list": {"true"}, "response_format_zip": {"true"},
	})
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) batch(ctx context.Context, name string, r io.Reader, size int64) (io.ReadCloser, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("mineru: missing API key")
	}
	payload, err := json.Marshal(map[string]any{"files": []map[string]string{{"name": name}}, "model_version": c.model})
	if err != nil {
		return nil, err
	}
	type batchReply struct {
		Code int
		Msg  string
		Data struct {
			ID      string   `json:"batch_id"`
			URLs    []string `json:"file_urls"`
			Results []struct {
				State string
				URL   string `json:"full_zip_url"`
				Error string `json:"err_msg"`
			} `json:"extract_result"`
		}
	}
	var reply batchReply
	call := func(method, path string, body io.Reader) error {
		resp, err := c.request(ctx, method, c.endpoint+"/api/v4/"+path, body, map[string]string{"Content-Type": "application/json"})
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		b, err := readLimited(resp.Body, 32<<20, "batch response")
		if err != nil {
			return err
		}
		reply = batchReply{}
		if err = json.Unmarshal(b, &reply); err != nil {
			return err
		}
		if reply.Code != 0 || reply.Data.ID == "" {
			return fmt.Errorf("mineru: invalid batch response: %s", reply.Msg)
		}
		return nil
	}
	if err = call(http.MethodPost, "file-urls/batch", bytes.NewReader(payload)); err != nil {
		return nil, err
	}
	if len(reply.Data.URLs) != 1 {
		return nil, fmt.Errorf("mineru: expected one upload URL")
	}
	link := UploadLink{URL: reply.Data.URLs[0], Headers: map[string]string{"Content-Type": "application/octet-stream"}}
	if err = c.upload(ctx, link, r, size); err != nil {
		return nil, err
	}
	id := reply.Data.ID
	for {
		if err = call(http.MethodGet, "extract-results/batch/"+url.PathEscape(id), nil); err != nil {
			return nil, err
		}
		if reply.Data.ID != id || len(reply.Data.Results) != 1 {
			return nil, fmt.Errorf("mineru: incomplete batch result")
		}
		result := reply.Data.Results[0]
		switch strings.ToLower(strings.TrimSpace(result.State)) {
		case "done", "completed", "success":
			return c.Download(ctx, result.URL)
		case "failed", "error":
			return nil, fmt.Errorf("mineru: extraction failed: %s", result.Error)
		}
		if err = c.wait(ctx); err != nil {
			return nil, err
		}
	}
}

type listItem struct {
	Type, Text, Anchor string
	SubType            string `json:"sub_type"`
	TextLevel          int    `json:"text_level"`
	Page               int    `json:"page_idx"`
	Content            json.RawMessage
	BBox               []int
	ImagePath          string   `json:"img_path"`
	Caption            []string `json:"image_caption"`
	Table              string   `json:"table_body"`
}

func (c *Client) contentList(ctx context.Context, r *zip.Reader) (*extractor.Document, error) {
	if len(r.File) > 4096 {
		return nil, fmt.Errorf("mineru: too many archive entries")
	}
	limits := c.limits.withDefaults()
	var list, md *zip.File
	v2 := false
	for _, f := range r.File {
		name := strings.ToLower(filepath.Clean(f.Name))
		if !filepath.IsLocal(name) || f.UncompressedSize64 > 100<<20 {
			return nil, fmt.Errorf("mineru: invalid archive entry %q", name)
		}
		switch {
		case strings.HasSuffix(name, "_content_list_v2.json"):
			list = f
			v2 = true
		case list == nil && strings.HasSuffix(name, "_content_list.json"):
			list = f
		case md == nil && strings.HasSuffix(name, ".md"):
			md = f
		}
	}
	read := func(f *zip.File) ([]byte, error) {
		stream, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer stream.Close()
		return readLimited(stream, limits.MaxContentBytes, "content list")
	}
	doc := &extractor.Document{}
	if list != nil {
		raw, err := read(list)
		if err != nil {
			return nil, err
		}
		var pages int
		doc.Blocks, pages, err = contentBlocks(ctx, raw, v2, limits.MaxPages)
		if err != nil {
			return nil, err
		}
		doc.Pages = make([]extractor.Page, pages)
	}
	if len(doc.Blocks) == 0 && md != nil {
		b, err := read(md)
		if err != nil {
			return nil, err
		}
		if text := strings.TrimSpace(string(b)); text != "" {
			doc.Blocks = []extractor.Block{{ID: "markdown", Type: extractor.BlockText, Text: text}}
		}
	}
	if len(doc.Blocks) == 0 {
		return nil, fmt.Errorf("mineru: empty content list and markdown")
	}
	return doc, nil
}

func minerUV2Content(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	parts := []string{}
	collectMinerUText(value, &parts)
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func collectMinerUText(value any, parts *[]string) {
	switch typed := value.(type) {
	case string:
		if text := strings.TrimSpace(typed); text != "" {
			*parts = append(*parts, text)
		}
	case []any:
		for _, child := range typed {
			collectMinerUText(child, parts)
		}
	case map[string]any:
		priority := []string{"text", "content", "latex", "html", "code", "caption"}
		for _, key := range priority {
			if child, exists := typed[key]; exists {
				collectMinerUText(child, parts)
			}
		}
	}
}

func minerUBlockKind(blockType, subType string) string {
	value := strings.ToLower(strings.TrimSpace(blockType + " " + subType))
	switch {
	case strings.Contains(value, "table"):
		return "table"
	case strings.Contains(value, "equation"), strings.Contains(value, "formula"):
		return "formula"
	case strings.Contains(value, "image"), strings.Contains(value, "figure"):
		return "image"
	case strings.Contains(value, "title"), strings.Contains(value, "heading"):
		return "heading"
	case strings.Contains(value, "code"):
		return "code"
	default:
		return "text"
	}
}

func contentBlocks(ctx context.Context, raw []byte, v2 bool, maxPages int) ([]extractor.Block, int, error) {
	var pages [][]listItem
	var err error
	var blocks []extractor.Block
	pageCount := 0
	if v2 {
		err = json.Unmarshal(raw, &pages)
	} else {
		pages = make([][]listItem, 1)
		err = json.Unmarshal(raw, &pages[0])
	}
	if err != nil {
		return nil, 0, err
	}
	for i, items := range pages {
		for j, item := range items {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
			page, text, meta := item.content(i, v2)
			if text == "" {
				continue
			}
			if page < 1 || page > maxPages {
				return nil, 0, fmt.Errorf("mineru: invalid page %d", page)
			}
			meta["order"] = j
			span := location.Span{Page: page}
			if b := item.BBox; len(b) > 0 {
				if len(b) != 4 || b[2] < b[0] || b[3] < b[1] {
					return nil, 0, fmt.Errorf("mineru: invalid bounding box")
				}
				span, err = layout.Span(page, 0, 0, layout.Rectangle(float64(b[0]), float64(b[1]), float64(b[2]), float64(b[3])), true)
				if err != nil {
					return nil, 0, err
				}
			}
			block := layout.Block(minerUBlockKind(item.Type, item.SubType), text, &span, meta)
			block.ID = strconv.Itoa(len(blocks) + 1)
			blocks = append(blocks, block)
			pageCount = max(pageCount, page)
		}
	}
	return blocks, pageCount, nil
}

func (item listItem) content(index int, v2 bool) (int, string, map[string]any) {
	page := item.Page + 1
	text := strings.TrimSpace(item.Text)
	meta := map[string]any{"type": item.Type, "sub_type": item.SubType}
	if v2 {
		page = index + 1
		meta["anchor"] = item.Anchor
		text = minerUV2Content(item.Content)
	} else {
		meta["text_level"] = item.TextLevel
		if text == "" {
			text = strings.TrimSpace(item.Table)
		}
		if text == "" && item.ImagePath != "" {
			text = strings.TrimSpace(strings.Join(item.Caption, "\n"))
		}
	}

	return page, text, meta
}
