// Package feishu prepares Feishu documents, attachments and Drive files for ingestion.
package feishu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/original"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input selects exactly one nonblank document ID or Drive folder token.
type Input struct {
	// DocumentID selects one online document, including its file attachments.
	DocumentID string
	// FolderToken selects the direct children of one Drive folder.
	FolderToken string
	// Metadata is shallow-copied per material. Nested values remain shared.
	Metadata store.Metadata
}

// Entry identifies one direct child of a folder. Set exactly one field.
type Entry struct {
	// DocumentID identifies an online document for ReadDocument.
	DocumentID string
	// OpenFile downloads a regular Drive file, including uploaded Word files.
	OpenFile OpenFile
}

// Document contains a nonblank title and a single revision's UTF-8 Markdown
// and ordered file attachments. Blank Markdown requires at least one attachment.
type Document struct {
	// Title names the body and prefixes each attachment's display title.
	Title string
	// Markdown is saved byte for byte as content.md when nonblank.
	Markdown string
	// Attachments contains one non-nil opener per file in document order.
	Attachments []OpenFile
}

// OpenFile authorizes and opens one file in scope on demand. It must honor ctx,
// enforce download limits and return a safe filename. On success the handler owns
// the stream. On failure the opener must clean up and return a nil stream.
type OpenFile func(ctx context.Context, scope store.Scope) (info source.FileInfo, body io.ReadCloser, err error)

// Handler ingests Feishu originals. Host callbacks must authorize access in scope,
// enforce resource limits, honor ctx and support concurrent dispatches.
type Handler struct {
	// ListFolder is required only for folders. Return direct documents and files
	// in order, without opening them. An empty token starts or ends pagination.
	ListFolder func(ctx context.Context, scope store.Scope, folderToken, pageToken string) (
		entries []Entry, nextPageToken string, err error)
	// ReadDocument returns one consistent revision without downloading attachments.
	ReadDocument func(ctx context.Context, scope store.Scope, documentID string) (Document, error)
	// Save stores each original after parser selection.
	Save source.OriginalSaver
	// Select receives content.md for Markdown or the verified file information.
	Select source.ParserSelector
}

// Read yields each document's Markdown before its attachments, in folder order.
// It closes each opened file before advancing. Cancellation or the first error
// stops delivery without rollback. Feishu errors hide details but support errors.Is.
// ReadDocument, Save, Select and yield must be non-nil.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h.ReadDocument == nil || h.Save == nil || h.Select == nil || yield == nil {
		return errors.New("feishu source requires a document reader, a saver, a selector and a callback")
	}
	if in.DocumentID != "" {
		if in.FolderToken != "" || strings.TrimSpace(in.DocumentID) == "" {
			return errors.New("expected one feishu document ID or folder token")
		}
		return h.readDocument(ctx, scope, in.DocumentID, in.Metadata, yield)
	}
	if strings.TrimSpace(in.FolderToken) == "" || h.ListFolder == nil {
		return errors.New("feishu folder requires a token and a listing callback")
	}
	return h.readFolder(ctx, scope, in, yield)
}

func (h Handler) readFolder(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) error {
	seen := make(map[string]bool)
	var page string
	var index int
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, next, err := h.ListFolder(ctx, scope, in.FolderToken, page)
		if err != nil {
			return original.RemoteError("list feishu folder", err)
		}
		if seen[next] {
			return errors.New("repeated feishu page token")
		}
		for _, entry := range entries {
			index++
			switch {
			case entry.DocumentID == "" && entry.OpenFile != nil:
				err = h.readFile(ctx, scope, entry.OpenFile, "", in.Metadata, yield)
			case strings.TrimSpace(entry.DocumentID) != "" && entry.OpenFile == nil:
				err = h.readDocument(ctx, scope, entry.DocumentID, in.Metadata, yield)
			default:
				return fmt.Errorf("invalid feishu folder entry %d", index)
			}
			if err != nil {
				return fmt.Errorf("feishu folder entry %d: %w", index, err)
			}
		}
		if next == "" {
			return ctx.Err()
		}
		seen[next] = true
		page = next
	}
}

func (h Handler) readDocument(ctx context.Context, scope store.Scope, id string, metadata store.Metadata,
	yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	doc, err := h.ReadDocument(ctx, scope, id)
	if err != nil {
		return original.RemoteError("read feishu document", err)
	}
	if strings.TrimSpace(doc.Title) == "" || !utf8.ValidString(doc.Title) || !utf8.ValidString(doc.Markdown) {
		return errors.New("invalid feishu document title or markdown")
	}
	for _, open := range doc.Attachments {
		if open == nil {
			return errors.New("missing feishu attachment opener")
		}
	}
	if strings.TrimSpace(doc.Markdown) != "" {
		body := text.Handler{Save: h.Save, Select: h.Select}
		if err := body.Read(ctx, scope, text.Input{
			Title: doc.Title, Content: doc.Markdown, ContentType: "text/markdown", Metadata: maps.Clone(metadata),
		}, yield); err != nil {
			return err
		}
	} else if len(doc.Attachments) == 0 {
		return errors.New("empty feishu document")
	}
	for i, open := range doc.Attachments {
		if err := h.readFile(ctx, scope, open, doc.Title, metadata, yield); err != nil {
			return fmt.Errorf("feishu attachment %d: %w", i+1, err)
		}
	}
	return ctx.Err()
}

func (h Handler) readFile(ctx context.Context, scope store.Scope, open OpenFile, parent string,
	metadata store.Metadata, yield func(source.Material) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, body, err := open(ctx, scope)
	if err != nil {
		return original.RemoteError("open feishu file", err)
	}
	if original.IsNilReader(body) {
		return errors.New("missing feishu file body")
	}
	defer func() {
		if closeErr := body.Close(); closeErr != nil {
			err = errors.Join(err, original.RemoteError("close feishu file", closeErr))
		}
	}()
	title := info.Filename
	if parent != "" {
		title = parent + " / " + title
	}
	upload := file.Handler{Save: h.Save, Select: h.Select}
	return upload.Read(ctx, scope, file.Input{
		Title: title, Metadata: maps.Clone(metadata), Info: info,
		Reader: original.RemoteReader{Operation: "read feishu file", Body: body},
	}, yield)
}
