// Package file prepares uploaded or stored files for parsing.
package file

import (
	"context"
	"errors"
	"io"
	"mime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/original"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input supplies either an upload (Reader and Info) or an existing original (URI).
type Input struct {
	// Title defaults to the original filename when blank.
	Title string
	// Metadata is passed through to the consumer without copying.
	Metadata store.Metadata
	// Info describes a verified upload and must be zero for an existing URI.
	Info source.FileInfo
	// Reader is a single-use upload stream owned and closed by the caller.
	Reader io.Reader
	// URI identifies a durable original and is never fetched by the handler.
	URI string
}

// Handler selects a parser for one file. Its callbacks must support concurrent use.
type Handler struct {
	// Save is required only for uploads.
	Save source.OriginalSaver
	// Resolve must authorize access to URI in scope and return trusted file
	// information and an optional hash. It is required only for existing originals.
	Resolve func(ctx context.Context, scope store.Scope, uri string) (info source.FileInfo, contentHash string, err error)
	// Select is required for both input modes.
	Select source.ParserSelector
}

// Read resolves an existing original or selects a parser before saving an upload.
// It calls yield once on success and returns the first error without deleting saved data.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if yield == nil || h.Select == nil {
		return errors.New("file source requires a selector and a callback")
	}
	info, hash, err := h.originalInfo(ctx, scope, in)
	if err != nil {
		return err
	}
	if err := normalizeInfo(&info); err != nil {
		return err
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = info.Filename
	}
	item := store.NewItem{
		ItemSpec: store.ItemSpec{Title: in.Title, URI: in.URI, ContentHash: hash},
		Metadata: in.Metadata,
	}
	return original.Deliver(ctx, scope, item, info, in.Reader, h.Save, h.Select, yield)
}

func (h Handler) originalInfo(ctx context.Context, scope store.Scope, in Input) (source.FileInfo, string, error) {
	if in.Reader != nil {
		if in.URI != "" || h.Save == nil {
			return source.FileInfo{}, "", errors.New("upload requires a saver and no URI")
		}
		if original.IsNilReader(in.Reader) {
			return source.FileInfo{}, "", errors.New("nil upload reader")
		}
		return in.Info, "", nil
	}
	if strings.TrimSpace(in.URI) == "" || in.Info != (source.FileInfo{}) || h.Resolve == nil {
		return source.FileInfo{}, "", errors.New("existing original requires a URI, a resolver and no upload info")
	}
	return h.Resolve(ctx, scope, in.URI)
}

func normalizeInfo(info *source.FileInfo) error {
	name := info.Filename
	if strings.TrimSpace(name) == "" || name == "." || name == ".." || !utf8.ValidString(name) ||
		strings.ContainsAny(name, "/\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("invalid original filename")
	}
	if info.Size < 0 {
		return errors.New("negative original size")
	}
	if info.ContentType == "" {
		info.ContentType = "application/octet-stream"
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(info.ContentType)
	if err != nil || !strings.Contains(mediaType, "/") {
		return errors.New("invalid original media type")
	}
	info.ContentType = mediaType
	return nil
}
