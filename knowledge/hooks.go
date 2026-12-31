package knowledge

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/aqcool/cool-agent-go/log"
)

// HookEvent describes one stage. It never contains the source payload or credentials.
type HookEvent struct {
	// Scope is the authorized scope, or zero for unscoped searches.
	Scope store.Scope
	// TaskID identifies the backend delivery when available.
	TaskID string
	// TaskType is empty for searches.
	TaskType worker.TaskType
	// SourceKey identifies the registered source, if any.
	SourceKey string
	// ItemID identifies the current item, or zero before creation and on search.
	ItemID int64
	// Attempt starts at one for deliveries and is zero for searches.
	Attempt int
	// Stage identifies the current processing step or callback.
	Stage string
}

// Hooks supplies optional, synchronous lifecycle callbacks for one instance.
// Processing errors stop the operation. Callbacks must tolerate concurrent
// operations and repeated deliveries. Borrowed arguments must not be retained.
type Hooks struct {
	// BeforeIngest validates a stored item before processing or replay.
	BeforeIngest func(context.Context, HookEvent, store.ItemSpec) error
	// BeforeParse can adjust filename, media type and size. Knowledge owns the stream and saver.
	BeforeParse func(context.Context, HookEvent, *extractor.Input) error
	// AfterParse edits the layout before it is saved or chunked.
	AfterParse func(context.Context, HookEvent, *extractor.Document) error
	// BeforeChunk edits the layout immediately before the chunking strategy runs.
	BeforeChunk func(context.Context, HookEvent, *extractor.Document) error
	// AfterChunk edits the chunk specs before validation, graph extraction and persistence.
	AfterChunk func(context.Context, HookEvent, []store.ChunkSpec) error
	// BeforeIndex returns additional schema-defined metadata per non-parent chunk.
	// Fields are validated and saved with the chunk, then reused on index retries.
	BeforeIndex func(context.Context, HookEvent, store.ChunkSpec) (store.Metadata, error)
	// AfterIndex observes completion of all configured indexes for an item.
	AfterIndex func(context.Context, HookEvent) error
	// AfterIngest observes successful completion of one item, including replay.
	AfterIngest func(context.Context, HookEvent) error
	// BeforeSearch may add a condition to the query. Nil adds no constraint.
	BeforeSearch func(context.Context, HookEvent, string) (*searchfilter.UniversalFilterCondition, error)
	// AfterSearch formats each returned passage. Its input is read-only. The
	// returned text cannot change membership, rank, source IDs or metadata.
	AfterSearch func(context.Context, HookEvent, document.Document) (string, error)
	// OnProgress observes stage transitions without controlling task state.
	OnProgress func(context.Context, HookEvent)
	// OnError observes failures without replacing the operation's error.
	OnError func(context.Context, HookEvent, error)
}

// WithHooks appends hooks in registration order. Nil callbacks are skipped.
// Failed completion notifications are logged and retried once independently
// while the context is active. They never trigger reprocessing of the item.
func WithHooks(hooks ...Hooks) Option {
	hooks = slices.Clone(hooks)
	return func(k *BuiltinKnowledge) { k.hooks = append(k.hooks, hooks...) }
}

type hookList []Hooks

func (hs hookList) progress(ctx context.Context, e *HookEvent, stage string) {
	e.Stage = stage
	for _, h := range hs {
		if h.OnProgress != nil {
			h.OnProgress(ctx, *e)
		}
	}
}

func (hs hookList) report(ctx context.Context, e HookEvent, err error) {
	if err == nil {
		return
	}
	for _, h := range hs {
		if h.OnError != nil {
			h.OnError(ctx, e, err)
		}
	}
}

func (hs hookList) run(ctx context.Context, e *HookEvent, stage string, call func(Hooks) error) error {
	if len(hs) == 0 {
		return nil
	}
	hs.progress(ctx, e, stage)
	for _, h := range hs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := call(h); err != nil {
			return fmt.Errorf("%s: %w", stage, err)
		}
	}
	return ctx.Err()
}

func (hs hookList) notify(ctx context.Context, e *HookEvent, stage string) {
	hs.progress(ctx, e, stage)
	for _, h := range hs {
		fn := h.AfterIngest
		if stage == "after_index" {
			fn = h.AfterIndex
		}
		if fn == nil {
			continue
		}
		for i := 0; i < 2; i++ {
			err := fn(ctx, *e)
			if err == nil {
				break
			}
			log.WarnfContext(ctx, "knowledge %s notification failed for item %d: %v", stage, e.ItemID, err)
			hs.report(ctx, *e, err)
			if ctx.Err() != nil {
				break
			}
		}
	}
}

func (k *BuiltinKnowledge) indexFields(ctx context.Context, e *HookEvent, item *store.Item, specs []store.ChunkSpec) error {
	var base *store.Knowledge
	return k.hooks.run(ctx, e, "before_index", func(h Hooks) error {
		if h.BeforeIndex == nil {
			return nil
		}
		for i := range specs {
			s := &specs[i]
			if s.Type == store.ChunkTypeParent {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			input := *s
			input.Metadata = maps.Clone(s.Metadata)
			fields, err := h.BeforeIndex(ctx, *e, input)
			if err != nil {
				return err
			}
			if len(fields) == 0 {
				continue
			}
			if base == nil {
				base, err = k.knowStore.GetKnowledge(ctx, e.Scope)
				if err != nil {
					return err
				}
				if base == nil || base.Scope != e.Scope {
					return store.ErrNotFound
				}
			}
			if err := addIndexFields(s, item.Metadata, base.MetadataSchema, fields); err != nil {
				return err
			}
		}
		return nil
	})
}

func addIndexFields(s *store.ChunkSpec, item store.Metadata, schema store.MetadataSchema, fields store.Metadata) error {
	var selected store.MetadataSchema
	for _, f := range schema {
		if _, ok := fields[f.Key]; ok {
			selected = append(selected, f)
		}
	}
	extra, err := selected.Normalize(fields, false)
	if err != nil {
		return err
	}
	for key := range extra {
		_, inItem := item[key]
		_, inChunk := s.Metadata[key]
		if inItem || inChunk || strings.HasPrefix(key, source.MetaPrefix) || slices.Contains([]string{"tenant_id", "knowledge_id", "item_id", "chunk_id", "parent_chunk_id", "context_chunk_id"}, key) {
			return fmt.Errorf("reserved or existing index field %q", key)
		}
	}
	maps.Copy(extra, s.Metadata)
	s.Metadata = extra
	return nil
}

func (hs hookList) beforeSearch(ctx context.Context, e *HookEvent, req *SearchRequest) error {
	return hs.run(ctx, e, "before_search", func(h Hooks) error {
		if h.BeforeSearch == nil {
			return nil
		}
		extra, err := h.BeforeSearch(ctx, *e, req.Query)
		if err != nil || extra == nil {
			return err
		}
		var f SearchFilter
		if req.SearchFilter != nil {
			f = *req.SearchFilter
		}
		if f.FilterCondition != nil {
			extra = searchfilter.And(f.FilterCondition, extra)
		}
		f.FilterCondition = extra
		req.SearchFilter = &f
		return nil
	})
}

func (hs hookList) afterSearch(ctx context.Context, e *HookEvent, result *SearchResult) error {
	return hs.run(ctx, e, "after_search", func(h Hooks) error {
		if h.AfterSearch == nil {
			return nil
		}
		for _, hit := range result.Documents {
			if err := ctx.Err(); err != nil {
				return err
			}
			text, err := h.AfterSearch(ctx, *e, *hit.Document.Clone())
			if err != nil {
				return err
			}
			hit.Document = hit.Document.Clone()
			hit.Document.Content = text
		}
		result.Document = result.Documents[0].Document
		result.Text = result.Document.Content
		return nil
	})
}
