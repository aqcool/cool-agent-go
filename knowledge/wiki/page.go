// Package wiki derives directory and link metadata from a parsed knowledge page.
package wiki

import (
	"errors"
	"io/fs"
	"path"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Schema returns fresh item fields for a Wiki knowledge base. The caller may
// supply wiki_slug, wiki_type, wiki_aliases and wiki_sources. Ingestion derives
// wiki_parent, wiki_ancestors and wiki_links from the path and parsed layout.
func Schema() store.MetadataSchema {
	return store.MetadataSchema{
		{Key: "wiki_slug", Type: store.FieldTypeString, Filterable: true, Sortable: true},
		{Key: "wiki_parent", Type: store.FieldTypeString, Filterable: true},
		{Key: "wiki_type", Type: store.FieldTypeString, Filterable: true},
		{Key: "wiki_ancestors", Type: store.FieldTypeString, Multiple: true, Filterable: true},
		{Key: "wiki_links", Type: store.FieldTypeString, Multiple: true, Filterable: true},
		{Key: "wiki_aliases", Type: store.FieldTypeString, Multiple: true, Filterable: true},
		{Key: "wiki_sources", Type: store.FieldTypeString, Multiple: true, Filterable: true},
	}
}

// PageMetadata computes a replacement patch for a page's path and outgoing
// links. Slugs are case-sensitive relative paths, e.g. "billing/refunds".
// The root directory is "/". A page with no links clears previous references.
// The input layout is read-only and must be non-nil.
func PageMetadata(slug string, doc *extractor.Document) (store.MetadataPatch, error) {
	if !validSlug(slug) || doc == nil {
		return store.MetadataPatch{}, errors.New("wiki: invalid page path or layout")
	}
	var ancestors []string
	for dir := path.Dir(slug); dir != "."; dir = path.Dir(dir) {
		ancestors = append(ancestors, dir)
	}
	ancestors = append(ancestors, "/")
	patch := store.MetadataPatch{Set: store.Metadata{
		"wiki_slug": slug, "wiki_parent": ancestors[0], "wiki_ancestors": ancestors,
	}}
	var body strings.Builder
	for _, block := range doc.Blocks {
		if block.Type != extractor.BlockCode && block.Text != "" {
			body.WriteString(block.Text)
			body.WriteString("\n\n")
		}
	}
	if links := pageLinks(body.String()); len(links) > 0 {
		patch.Set["wiki_links"] = links
	} else {
		patch.Unset = []string{"wiki_links"}
	}
	return patch, nil
}

func validSlug(s string) bool {
	return s != "." && fs.ValidPath(s) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\\|#[]:\r\n\x00")
}
