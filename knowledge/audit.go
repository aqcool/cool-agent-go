package knowledge

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func (c *catalog) inspect(rows []store.ItemSummary, audit bool) {
	c.existing = map[string]store.ItemSummary{}
	c.issues = nil
	pages := map[string]int64{}
	inbound := map[string]bool{}
	for _, r := range rows {
		m := r.Metadata
		if audit && m["generation_conflict"] == true {
			c.issues = append(c.issues, Issue{"conflict", r.ID, r.Title})
		}
		if managed(m) {
			c.remember(r)
		}
		if !active(r) {
			continue
		}
		slug, _ := m["wiki_slug"].(string)
		if slug == "" {
			continue
		}
		if !managed(m) {
			c.manual[slug] = true
		}
		if !audit {
			continue
		}
		if _, found := pages[slug]; found {
			c.issues = append(c.issues, Issue{"duplicate_slug", r.ID, slug})
		}
		pages[slug] = r.ID
	}
	if !audit {
		return
	}
	for _, r := range rows {
		if !active(r) {
			continue
		}
		links, _ := chunk.Strings(r.Metadata["wiki_links"])
		for _, slug := range links {
			if pages[slug] == 0 {
				c.issues = append(c.issues, Issue{"broken_link", r.ID, slug})
			}
			inbound[slug] = true
		}
	}
	for slug, id := range pages {
		if slug != "index" && !inbound[slug] {
			c.issues = append(c.issues, Issue{"orphan", id, slug})
		}
	}
}

func (c *catalog) remember(row store.ItemSummary) {
	m := row.Metadata
	key, _ := m["generation_key"].(string)
	if key == "" {
		c.issues = append(c.issues, Issue{"missing_key", row.ID, row.Title})
		return
	}
	if old, ok := c.existing[key]; ok && old.ID != row.ID {
		c.issues = append(c.issues, Issue{"duplicate", row.ID, key})
		return
	}
	c.existing[key] = row
	kind, _, _ := strings.Cut(key, "/")
	aliases, _ := chunk.Strings(m["wiki_aliases"])
	if kind == "faq" {
		aliases, _ = chunk.Strings(m["faq_aliases"])
	}
	c.register(key, kind, row.Title, aliases)
	if row.ProcessStatus != store.ProcessStatusReady || m["generation_dirty"] == true {
		c.issues = append(c.issues, Issue{"incomplete", row.ID, key})
	}
}

func (c *catalog) needsRepair(row store.ItemSummary) bool {
	if slug, ok := row.Metadata["wiki_slug"].(string); ok && row.Metadata["wiki_parent"] != pageParent(slug) {
		return true
	}
	links, _ := chunk.Strings(row.Metadata["wiki_links"])
	for _, link := range links {
		if !c.targets[link] {
			return true
		}
	}
	return false
}

func (k *BuiltinKnowledge) auditEvidence(ctx context.Context, c *catalog, rows []store.ItemSummary) error {
	for _, row := range rows {
		if !active(row) {
			continue
		}
		if slug, ok := row.Metadata["wiki_slug"].(string); ok {
			parent := pageParent(slug)
			if row.Metadata["wiki_parent"] != parent {
				c.issues = append(c.issues, Issue{"directory", row.ID, slug})
			}
		}
		if !managed(row.Metadata) {
			continue
		}
		err := k.checkEvidence(ctx, c.base.Scope, row.Metadata["generation_refs"])
		if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrInvalid) {
			c.issues = append(c.issues, Issue{"stale_evidence", row.ID, row.Title})
		} else if err != nil {
			return err
		}
	}
	return nil
}

func pageParent(slug string) string {
	parent := path.Dir(slug)
	if parent == "." {
		return "/"
	}
	return parent
}
