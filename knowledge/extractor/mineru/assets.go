package mineru

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

// Resolve images only after the complete layout has passed page validation.
func saveImages(ctx context.Context, archive *zip.Reader, blocks []extractor.Block, save extractor.AssetSaver, limit int64) error {
	saved := make(map[string]string)
	for i := range blocks {
		b := &blocks[i]
		source := b.URI
		if source == "" || strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://") {
			continue
		}
		if save == nil {
			b.URI = ""
			continue
		}
		if uri, ok := saved[source]; ok {
			b.URI = uri
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		uri, err := saveImage(ctx, archive, save, source, b.ID, limit)
		if err != nil {
			return fmt.Errorf("mineru: page %d block %s: %w", b.Locations[0].Page, b.ID, err)
		}
		saved[source] = uri
		b.URI = uri
	}
	return nil
}

func saveImage(ctx context.Context, z *zip.Reader, save extractor.AssetSaver, source, id string, limit int64) (string, error) {
	if strings.HasPrefix(source, "data:image/") {
		media, data, ok := strings.Cut(source, ";base64,")
		if !ok {
			return "", fmt.Errorf("mineru: invalid inline image")
		}
		ext := strings.TrimPrefix(media, "data:image/")
		if !fs.ValidPath(ext) || strings.ContainsAny(ext, "/\\") {
			return "", fmt.Errorf("mineru: invalid image type")
		}
		decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(data))
		raw, err := readLimited(decoder, limit, "inline image")
		if err != nil {
			return "", err
		}
		return save(ctx, "images/"+id+"."+ext, bytes.NewReader(raw))
	}
	name, err := url.PathUnescape(source)
	if err != nil || !fs.ValidPath(name) || !strings.HasPrefix(name, "images/") || strings.Contains(name, "\\") {
		return "", fmt.Errorf("mineru: invalid image path")
	}
	f, err := z.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() > limit {
		return "", fmt.Errorf("mineru: image %q exceeds %d bytes", name, limit)
	}
	if !info.Mode().IsRegular() || info.Size() < 0 {
		return "", fmt.Errorf("mineru: invalid image entry %q", name)
	}
	return save(ctx, name, f)
}
