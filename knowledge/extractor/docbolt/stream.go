package docbolt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// Stream 逐个交付 PDF 或图片事件。回调出错时中止，服务报错、缺页或中断均返回错误。
func (c *Client) Stream(ctx context.Context, r io.Reader, o PDFOptions, fn func(Event) error) error {
	resp, err := c.request(ctx, http.MethodPost, "/ocr/stream", o.query(), "application/octet-stream", r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	seen := make(map[int]bool)
	var failure error
	expected := -1
	for {
		var ev Event
		if err := dec.Decode(&ev); err != nil {
			if failure != nil {
				return failure
			}
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if err := fn(ev); err != nil {
			return err
		}
		switch ev.Event {
		case "meta":
			expected = ev.Pages
		case "page":
			if seen[ev.PageIndex] {
				return fmt.Errorf("docbolt: duplicate page %d", ev.PageIndex+1)
			}
			seen[ev.PageIndex] = true
		case "page_error":
			failure = fmt.Errorf("docbolt: page %d failed", ev.PageIndex+1)
		case "error":
			failure = fmt.Errorf("docbolt: %s %s", ev.Code, ev.Message)
		case "end":
			if failure != nil {
				return failure
			}
			if expected >= 0 && expected != ev.Pages {
				return fmt.Errorf("docbolt: expected %d pages, got %d", expected, ev.Pages)
			}
			if ev.Failed != 0 || len(seen) != ev.Pages {
				return fmt.Errorf("docbolt: received %d/%d pages, %d failed", len(seen), ev.Pages, ev.Failed)
			}
			for i := 0; i < ev.Pages; i++ {
				if !seen[i] {
					return fmt.Errorf("docbolt: missing page %d", i+1)
				}
			}
			return nil
		}
	}
}
