package knowledge

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/faq"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

// Issue identifies a maintenance finding. ItemID is zero for scope-wide findings.
type Issue struct {
	Type   string
	ItemID int64
	Target string
}

// WithAuditReporter receives the complete findings of an audit, including an
// empty slice for a clean scope. Errors fail the task. Nil disables reporting.
func WithAuditReporter(f func(context.Context, store.Scope, []Issue) error) Option {
	return func(k *BuiltinKnowledge) { k.gen.report = f }
}

type output struct {
	Key, Title, Kind       string
	Aliases, Refs, Sources []string
	Questions              []extractor.FAQ
	Facts                  []string
	Pages                  []wiki.Entry
}

type catalog struct {
	base                    *store.Knowledge
	opts                    processing
	existing                map[string]store.ItemSummary
	groups                  map[string]*output
	manual, questions       map[string]bool
	names                   map[string]string
	issues                  []Issue
	pages                   []wiki.Entry
	pageRefs                []string
	targets                 map[string]bool
	resolveFAQ, resolveWiki bool
}

func (k *BuiltinKnowledge) reconcile(ctx context.Context, base *store.Knowledge, task worker.Task) error {
	if task.Type == worker.Audit {
		return k.sweep(ctx, base, processing{audit: true})
	}
	p, err := k.processing(base)
	if err != nil {
		return err
	}
	explicit := task.Type == worker.Maintain || task.Type == worker.Restore
	if !explicit && (!p.wiki && !p.faq && !p.audit || p.batch && task.Type != worker.Cleanup) {
		return nil
	}
	fn := func(ctx context.Context) error {
		if task.Type == worker.Restore {
			return k.restore(ctx, base, task)
		}
		return k.sweep(ctx, base, p)
	}
	if k.gen.lock != nil {
		return k.gen.lock(ctx, base.Scope, fn)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case k.gen.gate <- struct{}{}:
	}
	defer func() { <-k.gen.gate }()
	return fn(ctx)
}

func (k *BuiltinKnowledge) sweep(ctx context.Context, base *store.Knowledge, p processing) error {
	c := &catalog{base: base, opts: p, groups: map[string]*output{}, manual: map[string]bool{}, questions: map[string]bool{}, names: map[string]string{}}
	if p.faq || p.wiki {
		rows, err := k.listKnowledgeItems(ctx, base.Scope)
		if err != nil {
			return err
		}
		c.resolveFAQ = k.gen.faq.Hooks.Resolve != nil
		c.resolveWiki = k.gen.wiki.Hooks.Resolve != nil
		c.inspect(rows, false)
		for _, row := range rows {
			if managed(row.Metadata) || !active(row) {
				continue
			}
			if err := k.collect(ctx, c, row); err != nil {
				return err
			}
		}
		if err := k.publish(ctx, c); err != nil {
			return err
		}
	}
	if p.audit {
		rows, err := k.listKnowledgeItems(ctx, base.Scope)
		if err != nil {
			return err
		}
		c.inspect(rows, true)
		if k.gen.report == nil {
			return errors.New("missing audit reporter")
		}
		if err := k.auditEvidence(ctx, c, rows); err != nil {
			return err
		}
		return k.gen.report(ctx, base.Scope, c.issues)
	}
	return nil
}

func active(row store.ItemSummary) bool {
	return row.Status != store.StatusDisabled && row.ProcessStatus == store.ProcessStatusReady
}

const maintenancePageSize = 500

func (k *BuiltinKnowledge) listKnowledgeItems(ctx context.Context, scope store.Scope) ([]store.ItemSummary, error) {
	var rows []store.ItemSummary
	q := store.ItemQuery{Page: store.Page{Limit: maintenancePageSize}}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := k.knowStore.ListItems(ctx, scope, q)
		if err != nil {
			return nil, err
		}
		for _, row := range result.Rows {
			if row.ID <= 0 {
				return nil, store.ErrInvalid
			}
			rows = append(rows, row)
		}
		if result.NextCursor == "" {
			slices.SortFunc(rows, func(a, b store.ItemSummary) int { return cmp.Compare(a.ID, b.ID) })
			return rows, nil
		}
		if q.Page.Cursor == result.NextCursor {
			return nil, store.ErrConflict
		}
		q.Page.Cursor = result.NextCursor
	}
}

func (k *BuiltinKnowledge) collect(ctx context.Context, c *catalog, row store.ItemSummary) error {
	page := store.Page{Limit: maintenancePageSize}
	scope := c.base.Scope
	var linked bool
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := k.knowStore.ListChunks(ctx, scope, row.ID, page)
		if err != nil {
			return err
		}
		for _, r := range result.Rows {
			if r.Scope != scope || r.ItemID != row.ID || r.ID <= 0 {
				return store.ErrNotFound
			}
			if r.Status == store.StatusDisabled || r.Type == store.ChunkTypeParent {
				continue
			}
			if r.Type == chunk.FAQQuestion {
				c.recordQuestion(r)
				continue
			}
			raw, ok := r.Metadata[chunk.Contribution]
			if !ok {
				continue
			}
			if slug, _ := row.Metadata["wiki_slug"].(string); !linked && slug != "" && slug != "index" {
				c.pages = append(c.pages, wiki.Entry{Slug: slug, Title: row.Title})
				c.pageRefs = append(c.pageRefs, strconv.FormatInt(r.ID, 10))
				linked = true
			}
			var data contribution
			body, ok := raw.(string)
			if !ok || json.Unmarshal([]byte(body), &data) != nil {
				return fmt.Errorf("invalid contributions on chunk %d", r.ID)
			}
			if err := k.group(ctx, c, r, data); err != nil {
				return err
			}
		}
		if result.NextCursor == "" {
			return nil
		}
		if page.Cursor == result.NextCursor {
			return store.ErrConflict
		}
		page.Cursor = result.NextCursor
	}
}

func (k *BuiltinKnowledge) group(ctx context.Context, c *catalog, r store.Chunk, data contribution) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.opts.faq {
		for _, q := range data.FAQ {
			g, err := c.target(r, "faq", q.StandardQuestion, q.SimilarQuestions, func(names []string) (string, error) {
				if resolve := k.gen.faq.Hooks.Resolve; resolve != nil {
					return resolve(ctx, c.base.Scope, q, names)
				}
				return "", nil
			})
			if err != nil {
				return err
			}
			g.Questions = append(g.Questions, q)
		}
	}
	if c.opts.wiki {
		for _, t := range data.Wiki.Topics {
			g, err := c.target(r, t.Type, t.Title, t.Aliases, func(names []string) (string, error) {
				if resolve := k.gen.wiki.Hooks.Resolve; resolve != nil {
					return resolve(ctx, c.base.Scope, t, names)
				}
				return "", nil
			})
			if err != nil {
				return err
			}
			g.Facts = union(g.Facts, t.Facts...)
		}
	}
	return nil
}

func normalized(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func union(out []string, values ...string) []string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func digest(v any) string {
	data, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (c *catalog) target(r store.Chunk, kind, title string, aliases []string, resolve func([]string) (string, error)) (*output, error) {
	key := kind + "/" + normalized(title)
	if match := c.names[key]; match != "" {
		key = match
	} else {
		targets := map[string]bool{}
		for _, a := range aliases {
			if k := c.names[kind+"/"+normalized(a)]; k != "" {
				targets[k] = true
			}
		}
		if len(targets) == 1 {
			for k := range targets {
				key = k
			}
		} else if candidates := c.candidates(kind, title); len(candidates) > 0 {
			name, err := resolve(candidates)
			if err != nil {
				return nil, err
			}
			if name != "" {
				if !slices.Contains(candidates, name) {
					return nil, errors.New("unknown generation merge target")
				}
				key = c.names[kind+"/"+normalized(name)]
				if key == "" {
					return nil, errors.New("ambiguous generation merge target")
				}
			}
		}
	}
	g := c.groups[key]
	if g == nil {
		g = &output{Key: key, Kind: kind, Title: title}
		if old, ok := c.existing[key]; ok && normalized(title) == normalized(old.Title) {
			g.Title = old.Title
		}
		c.groups[key] = g
	}
	g.Aliases = union(g.Aliases, aliases...)
	if title != g.Title {
		g.Aliases = union(g.Aliases, title)
	}
	g.Refs = union(g.Refs, strconv.FormatInt(r.ID, 10))
	g.Sources = union(g.Sources, "item:"+strconv.FormatInt(r.ItemID, 10))
	c.register(key, kind, g.Title, g.Aliases)
	return g, nil
}

func (c *catalog) register(key, kind, title string, aliases []string) {
	c.names[kind+"/"+normalized(title)] = key
	for _, a := range aliases {
		n := kind + "/" + normalized(a)
		if prev, known := c.names[n]; known && prev != key {
			c.names[n] = ""
		} else {
			c.names[n] = key
		}
	}
}

func (c *catalog) candidates(kind, title string) []string {
	if kind == "faq" && !c.resolveFAQ || kind != "faq" && !c.resolveWiki {
		return nil
	}
	var names []string
	for key, g := range c.groups {
		if g.Kind == kind && key != "" {
			names = append(names, g.Title)
		}
	}
	for key, old := range c.existing {
		if c.groups[key] == nil && strings.HasPrefix(key, kind+"/") {
			names = append(names, old.Title)
		}
	}
	scores := map[string]int{}
	chars := map[rune]bool{}
	for _, r := range normalized(title) {
		chars[r] = true
	}
	for _, v := range names {
		for _, r := range normalized(v) {
			if chars[r] {
				scores[v]++
			}
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := names[i], names[j]
		if scores[a] == scores[b] {
			return a < b
		}
		return scores[a] > scores[b]
	})
	return names[:min(12, len(names))]
}

func (k *BuiltinKnowledge) includeLockedPages(ctx context.Context, c *catalog) error {
	for _, row := range c.existing {
		slug, _ := row.Metadata["wiki_slug"].(string)
		if slug == "" || slug == "index" || !active(row) || !protected(row) || c.manual[slug] {
			continue
		}
		raw := row.Metadata["generation_refs"]
		if err := k.checkEvidence(ctx, c.base.Scope, raw); err != nil {
			if errors.Is(err, store.ErrConflict) {
				continue
			}
			return err
		}
		refs, _ := chunk.Strings(raw)
		c.targets[slug] = true
		c.pages = append(c.pages, wiki.Entry{Slug: slug, Title: row.Title})
		c.pageRefs = append(c.pageRefs, refs...)
	}
	return nil
}

func (k *BuiltinKnowledge) publish(ctx context.Context, c *catalog) error {
	c.targets = map[string]bool{"index": true}
	for slug := range c.manual {
		c.targets[slug] = true
	}
	if c.opts.wiki {
		if err := k.includeLockedPages(ctx, c); err != nil {
			return err
		}
	}
	for key, g := range c.groups {
		if g.Kind != "faq" && !protected(c.existing[key]) {
			c.targets[g.slug()] = true
		}
	}
	keys := make([]string, 0, len(c.groups))
	for key := range c.groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		g := c.groups[key]
		if err := k.upsert(ctx, c, g); err != nil {
			return fmt.Errorf("generate %s: %w", key, err)
		}
	}
	if c.opts.wiki && len(c.pages) > 0 {
		sort.Slice(c.pages, func(i, j int) bool { return c.pages[i].Slug < c.pages[j].Slug })
		sort.Strings(c.pageRefs)
		index := &output{Key: "index", Kind: "index", Title: "Index", Pages: c.pages, Refs: slices.Compact(c.pageRefs), Sources: []string{}}
		c.groups["index"] = index
		if err := k.upsert(ctx, c, index); err != nil {
			return err
		}
	}
	return k.retire(ctx, c)
}

func (k *BuiltinKnowledge) retire(ctx context.Context, c *catalog) error {
	for key, row := range c.existing {
		if c.groups[key] != nil && !c.hasManual(c.groups[key]) || row.Metadata["generation_locked"] == true || row.Status == store.StatusDisabled {
			continue
		}
		if (row.Metadata["faq_generated"] == true && !c.opts.faq) || (row.Metadata["wiki_generated"] == true && !c.opts.wiki) {
			continue
		}
		if _, err := k.knowStore.PatchMetadata(ctx, c.base.Scope, row.ID, store.MetadataPatch{Set: store.Metadata{"generation_retired": true}}); err != nil {
			return err
		}
		if _, err := k.knowStore.SetItemStatus(ctx, c.base.Scope, row.ID, store.StatusDisabled); err != nil {
			return err
		}
	}
	return nil
}

func (k *BuiltinKnowledge) render(ctx context.Context, c *catalog, g *output) (string, bool, error) {
	switch g.Kind {
	case "index":
		text, err := wiki.Index(ctx, c.base.Scope, k.gen.wiki.Hooks, g.Pages)
		return wiki.CleanLinks(text, c.targets), false, err
	case "faq":
		q, conflict, err := faq.Combine(ctx, c.base.Scope, k.gen.faq.Hooks, g.Questions)
		if err != nil {
			return "", false, err
		}
		data, err := json.Marshal(q)
		return string(data), conflict, err
	default:
		body, conflict, err := wiki.Render(ctx, c.base.Scope, k.gen.wiki.Hooks, wiki.Topic{Type: g.Kind, Title: g.Title, Aliases: g.Aliases, Facts: g.Facts})
		if err != nil {
			return "", false, err
		}
		return wiki.CleanLinks(body, c.targets), conflict, nil
	}
}

func (c *catalog) recordQuestion(r store.Chunk) {
	text, _ := r.Metadata[chunk.QuestionText].(string)
	if text == "" {
		text = r.Content
	}
	c.questions[normalized(text)] = true
}

func (c *catalog) hasManual(g *output) bool {
	if g.Kind != "faq" {
		return c.manual[g.slug()]
	}
	return c.questions[normalized(g.Title)] || slices.ContainsFunc(g.Aliases, func(q string) bool {
		return c.questions[normalized(q)]
	})
}
