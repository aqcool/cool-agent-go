package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

func (k *BuiltinKnowledge) upsert(ctx context.Context, c *catalog, g *output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	old, exists := c.existing[g.Key]
	slug := g.slug()
	if c.hasManual(g) {
		return nil
	}
	if exists && protected(old) {
		return nil
	}
	fingerprint := digest(g)
	if !exists || c.needsRepair(old) || old.Metadata["generation_input"] != fingerprint || old.Metadata["generation_dirty"] == true ||
		old.ProcessStatus != store.ProcessStatusReady || old.Metadata["generation_retired"] == true {
		if err := k.writeOutput(ctx, c, g, old, slug, fingerprint); err != nil {
			return err
		}
	}
	if g.Kind != "faq" && g.Kind != "index" {
		c.pages = append(c.pages, wiki.Entry{Slug: slug, Title: g.Title})
		c.pageRefs = append(c.pageRefs, g.Refs...)
	}
	return nil
}

func (k *BuiltinKnowledge) writeOutput(ctx context.Context, c *catalog, g *output, old store.ItemSummary, slug, fingerprint string) error {
	scope := c.base.Scope
	if old.Metadata["generation_input"] == fingerprint && old.Metadata["generation_dirty"] == true {
		item, err := k.generatedItem(ctx, scope, old.ID)
		if err != nil {
			return err
		}
		return k.finishOutput(ctx, c.base, item)
	}
	body, conflict, err := k.render(ctx, c, g)
	if err != nil {
		return err
	}
	if err := k.checkEvidence(ctx, scope, g.Refs); err != nil {
		return err
	}
	fields := store.Metadata{"generation_key": g.Key, "generation_input": fingerprint, "generation_dirty": true, "generation_conflict": conflict, "generation_refs": g.Refs}
	save, parser := k.gen.wiki.Save, k.gen.wiki.Parser
	info := source.FileInfo{Filename: "page.md", ContentType: "text/markdown", Size: int64(len(body))}
	if g.Kind == "faq" {
		save, parser = k.gen.faq.Save, k.gen.faq.Parser
		info.Filename, info.ContentType = "faq.json", "application/json"
		fields["faq_generated"], fields["faq_sources"] = true, g.Sources
	} else {
		fields["wiki_generated"], fields["wiki_sources"] = true, g.Sources
		fields["wiki_slug"], fields["wiki_type"] = slug, g.Kind
	}
	if g.Kind == "faq" {
		fields["faq_aliases"] = append([]string{}, g.Aliases...)
	} else {
		fields["wiki_aliases"] = append([]string{}, g.Aliases...)
	}
	item, spec, err := k.saveOutput(ctx, scope, g, old, body, parser, save, info)
	if err != nil {
		return err
	}
	if item == nil {
		item, err = k.knowStore.CreateItem(ctx, scope, store.NewItem{ItemSpec: spec, Metadata: fields})
		if err != nil {
			return err
		}
		if item == nil || item.ID <= 0 || item.Scope != scope {
			return store.ErrNotFound
		}
		return k.finishOutput(ctx, c.base, item)
	}
	return k.replaceOutput(ctx, c.base, item, spec, fields, c.opts.history)
}

func (k *BuiltinKnowledge) generatedItem(ctx context.Context, scope store.Scope, id int64) (*store.Item, error) {
	item, err := k.knowStore.GetItem(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	if item == nil || item.Scope != scope || item.ID != id || !managed(item.Metadata) {
		return nil, store.ErrNotFound
	}
	return item, nil
}

func (k *BuiltinKnowledge) checkEvidence(ctx context.Context, scope store.Scope, raw any) error {
	ids, err := chunk.RefIDs(raw)
	if err != nil {
		return err
	}
	live, err := chunk.VisibleIDs(ctx, k.knowStore, scope, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !live[id] {
			return fmt.Errorf("inactive generation source %d: %w", id, store.ErrConflict)
		}
	}
	return nil
}

// Keep original URIs in the host's retention domain. The durable metadata
// survives a failed replacement even before new artifact references commit.
type revision struct {
	Key    string         `json:"key"`
	Spec   store.ItemSpec `json:"spec"`
	Fields store.Metadata `json:"fields"`
}

func revisions(item *store.Item) ([]revision, error) {
	raw, ok := item.Metadata["generation_history"].(string)
	if !ok || raw == "" {
		return nil, nil
	}
	var out []revision
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

func (k *BuiltinKnowledge) replaceOutput(ctx context.Context, base *store.Knowledge, item *store.Item, spec store.ItemSpec, fields store.Metadata, history bool) error {
	if history && item.ContentHash != spec.ContentHash && item.ProcessStatus == store.ProcessStatusReady {
		prev, err := revisions(item)
		if err != nil {
			return err
		}
		old := maps.Clone(item.Metadata)
		delete(old, "generation_history")
		prev = append(prev, revision{Key: "history:" + time.Now().UTC().Format(time.RFC3339Nano), Spec: item.ItemSpec, Fields: old})
		raw, err := json.Marshal(prev)
		if err != nil {
			return err
		}
		if err = k.patchItem(ctx, item, store.MetadataPatch{Set: store.Metadata{"generation_history": string(raw)}}); err != nil {
			return err
		}
	}
	_, err := k.knowStore.SetItemProcessStatus(ctx, item.Scope, item.ID, store.ProcessStatusPending)
	if err != nil {
		return err
	}
	if _, err = k.knowStore.UpdateItem(ctx, item.Scope, item.ID, spec); err != nil {
		return err
	}
	item.ProcessStatus = store.ProcessStatusPending
	item.ItemSpec = spec
	if err = k.patchItem(ctx, item, store.MetadataPatch{Set: fields}); err != nil {
		return err
	}
	return k.finishOutput(ctx, base, item)
}

func (k *BuiltinKnowledge) finishOutput(ctx context.Context, base *store.Knowledge, item *store.Item) error {
	e := HookEvent{Scope: item.Scope, TaskType: worker.ItemIngest, ItemID: item.ID}
	if err := k.ingest(ctx, &e, base, item, k.registry.parsers[item.ParserKey].Parser); err != nil {
		return err
	}
	if item.Metadata["generation_retired"] == true {
		if _, err := k.knowStore.SetItemStatus(ctx, item.Scope, item.ID, store.StatusEnabled); err != nil {
			return err
		}
	}
	return k.patchItem(ctx, item, store.MetadataPatch{Set: store.Metadata{"generation_dirty": false, "generation_retired": false}})
}

func (k *BuiltinKnowledge) restore(ctx context.Context, base *store.Knowledge, t worker.Task) error {
	item, err := k.generatedItem(ctx, base.Scope, t.ItemID)
	if err != nil {
		return err
	}
	if base.Processing["history"] != true {
		return store.ErrConflict
	}
	history, err := revisions(item)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(history, func(r revision) bool { return r.Key == t.Input })
	if i < 0 {
		return store.ErrNotFound
	}
	rev := history[i]
	if rev.Fields["generation_key"] != item.Metadata["generation_key"] || rev.Spec.URI != item.Artifacts[t.Input] {
		return store.ErrConflict
	}
	if err = k.checkEvidence(ctx, item.Scope, rev.Fields["generation_refs"]); err != nil {
		return err
	}
	if item.Metadata["generation_locked"] == true {
		if item.URI != rev.Spec.URI || item.Metadata["generation_input"] != rev.Fields["generation_input"] {
			return store.ErrConflict
		}
		if item.Metadata["generation_dirty"] == true {
			return k.finishOutput(ctx, base, item)
		}
		return nil
	}
	rev.Fields["generation_locked"] = true
	rev.Fields["generation_dirty"] = true
	return k.replaceOutput(ctx, base, item, rev.Spec, rev.Fields, true)
}

func (k *BuiltinKnowledge) saveOutput(ctx context.Context, scope store.Scope, g *output, old store.ItemSummary, body, parser string, save source.OriginalSaver, info source.FileInfo) (*store.Item, store.ItemSpec, error) {
	hash := digest(body)
	var err error
	var item *store.Item
	if old.ID != 0 {
		item, err = k.generatedItem(ctx, scope, old.ID)
		if err != nil {
			return nil, store.ItemSpec{}, err
		}
		if item.Metadata["generation_locked"] == true || item.Metadata["generation_key"] != g.Key {
			return nil, store.ItemSpec{}, store.ErrConflict
		}
	}
	spec := store.ItemSpec{Title: g.Title, ParserKey: parser, ContentType: info.ContentType, ContentHash: hash}
	if item != nil && item.ContentHash == hash {
		spec.URI = item.URI
	} else {
		uri, _, err := save(ctx, scope, info, strings.NewReader(body))
		if err != nil {
			return nil, store.ItemSpec{}, err
		}
		if strings.TrimSpace(uri) == "" || item != nil && uri == item.URI {
			return nil, store.ItemSpec{}, errors.New("generated originals require immutable URIs")
		}
		spec.URI = uri
	}
	return item, spec, nil
}

func (g *output) slug() string {
	if !fs.ValidPath(g.Key) || strings.ContainsAny(g.Key, "\\|#[]:\r\n\x00") {
		return g.Kind + "/" + digest(g.Key)[:20]
	}
	return g.Key
}

func protected(row store.ItemSummary) bool {
	return row.Metadata["generation_locked"] == true || row.Status == store.StatusDisabled && row.Metadata["generation_retired"] != true
}
