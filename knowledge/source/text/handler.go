// Package text prepares pasted UTF-8 text and Markdown for knowledge ingestion.
package text

import (
	"context"
	"errors"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/original"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input describes one pasted original.
type Input struct {
	// Title is a required display name, independent of the storage key.
	Title string
	// Content must be nonblank UTF-8 and is saved byte for byte.
	Content string
	// ContentType accepts text/plain (default) or text/markdown with optional UTF-8 charset.
	ContentType string
	// Metadata is passed through to the consumer without copying.
	Metadata store.Metadata
}

// Handler prepares a single pasted original. Both callbacks are required.
type Handler struct {
	// Save stores the original after parser selection.
	Save source.OriginalSaver
	// Select receives content.txt or content.md and the exact byte count.
	Select source.ParserSelector
}

// Read validates the text, selects its parser and saves it before calling yield once.
// It returns the first error without deleting saved data.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h.Save == nil || h.Select == nil || yield == nil {
		return errors.New("text source requires a saver, a selector and a callback")
	}
	if strings.TrimSpace(in.Title) == "" || !utf8.ValidString(in.Title) {
		return errors.New("invalid text title")
	}
	if strings.TrimSpace(in.Content) == "" || !utf8.ValidString(in.Content) {
		return errors.New("expected nonblank UTF-8 text")
	}
	if in.ContentType == "" {
		in.ContentType = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(in.ContentType)
	if err != nil {
		return errors.New("invalid text media type")
	}
	if charset, ok := params["charset"]; ok && !strings.EqualFold(charset, "utf-8") {
		return errors.New("expected UTF-8 charset")
	}
	var name string
	switch mediaType {
	case "text/plain":
		name = "content.txt"
	case "text/markdown":
		name = "content.md"
	default:
		return errors.New("unsupported text media type")
	}
	info := source.FileInfo{Filename: name, ContentType: mediaType, Size: int64(len(in.Content))}
	item := store.NewItem{ItemSpec: store.ItemSpec{Title: in.Title}, Metadata: in.Metadata}
	return original.Deliver(ctx, scope, item, info, strings.NewReader(in.Content), h.Save, h.Select, yield)
}
