// Package url fetches individual web resources through a host-provided fetcher.
package url

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/internal/original"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Input identifies a single page or download to snapshot.
type Input struct {
	// URL must be an absolute HTTP(S) address without user information.
	URL string
	// Title defaults to the filename returned by Fetch.
	Title string
	// Metadata is passed through without copying. The handler never adds the URL.
	Metadata store.Metadata
}

// Handler ingests one URL snapshot. All callbacks are required and must
// support concurrent calls.
type Handler struct {
	// Fetch must authorize the destination and every redirect in scope,
	// enforce time and decoded byte limits, and honor ctx while streaming.
	// It returns safe file information and an open body for a successful
	// response. On failure it must clean up and return a nil body.
	Fetch func(ctx context.Context, scope store.Scope, target string) (
		info source.FileInfo, body io.ReadCloser, err error)
	// Save stores the snapshot and returns its durable URI.
	Save source.OriginalSaver
	// Select chooses a parser from the fetched file information.
	Select source.ParserSelector
}

// Read fetches the URL without its fragment, preserving path and query encoding.
// It selects a parser, saves the snapshot and calls the non-nil yield once.
// It closes a successful fetch's body on every exit, including after delivery.
// Fetch, stream and close errors hide network details but support errors.Is.
func (h Handler) Read(ctx context.Context, scope store.Scope, in Input, yield func(source.Material) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h.Fetch == nil || h.Save == nil || h.Select == nil || yield == nil {
		return errors.New("url source requires a fetcher, a saver, a selector and a callback")
	}
	if !validTarget(in.URL) {
		return errors.New("invalid source URL")
	}
	target, _, _ := strings.Cut(in.URL, "#")
	info, body, err := h.Fetch(ctx, scope, target)
	if err != nil {
		return original.RemoteError("fetch URL snapshot", err)
	}
	if original.IsNilReader(body) {
		return errors.New("missing URL response body")
	}
	defer func() {
		if closeErr := body.Close(); closeErr != nil {
			err = errors.Join(err, original.RemoteError("close URL response", closeErr))
		}
	}()
	upload := file.Handler{Save: h.Save, Select: h.Select}
	return upload.Read(ctx, scope, file.Input{
		Title: in.Title, Metadata: in.Metadata, Info: info,
		Reader: original.RemoteReader{Operation: "read URL response", Body: body},
	}, yield)
}

func validTarget(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return false
	}
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	}
	_, err = url.QueryUnescape(u.RawQuery)
	return err == nil
}
