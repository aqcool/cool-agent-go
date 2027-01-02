package cooldoc

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	native "github.com/aqcool/cool-doc-go"
)

// Convert maps a CoolDoc result to the shared layout. Tables, coordinates and
// confidence values share storage with the input. A nil saver omits inline
// data URIs while preserving the blocks and all external references.
func Convert(ctx context.Context, doc *native.Document, save extractor.AssetSaver) (*extractor.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, fmt.Errorf("cooldoc: missing document")
	}

	out := &extractor.Document{
		Pages:  make([]extractor.Page, len(doc.Pages)),
		Blocks: make([]extractor.Block, len(doc.Blocks)),
	}
	for i, page := range doc.Pages {
		out.Pages[i] = extractor.Page{Name: page.Name, Width: page.Width, Height: page.Height, Rotation: page.Rotation}
	}
	assets := make(map[string]string)
	for i, b := range doc.Blocks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		uri, err := assetURI(ctx, b.URI, i+1, save, assets)
		if err != nil {
			return nil, fmt.Errorf("cooldoc: block %s: %w", b.ID, err)
		}
		out.Blocks[i] = extractor.Block{
			ID:            b.ID,
			Type:          extractor.BlockType(b.Type),
			Text:          b.Text,
			Level:         b.Level,
			URI:           uri,
			Table:         (*extractor.Table)(b.Table),
			Locations:     make([]location.Span, len(b.Regions)),
			Confidence:    b.Confidence,
			TargetID:      b.TargetID,
			ContinuedFrom: b.ContinuedFrom,
		}
		block := &out.Blocks[i]
		for j, region := range b.Regions {
			block.Locations[j] = location.Span{Page: region.Page, Box: region.Box, Range: region.Range}
		}
	}
	return out, nil
}

func assetURI(ctx context.Context, uri string, index int, save extractor.AssetSaver, saved map[string]string) (string, error) {
	if !strings.HasPrefix(uri, "data:") {
		return uri, nil
	}
	if save == nil {
		return "", nil
	}
	if ref, ok := saved[uri]; ok {
		return ref, nil
	}

	media, data, ok := strings.Cut(uri, ";base64,")
	if !ok {
		return "", fmt.Errorf("invalid inline asset")
	}
	ext := ".bin"
	if exts, _ := mime.ExtensionsByType(strings.TrimPrefix(media, "data:")); len(exts) > 0 {
		ext = exts[0]
	}
	// Block IDs may come from user-supplied layout JSON.
	name := fmt.Sprintf("images/%d%s", index, ext)
	reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(data))
	ref, err := save(ctx, name, reader)
	if err != nil {
		return "", err
	}
	saved[uri] = ref
	return ref, nil
}
