package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strconv"
	"strings"
	"sync"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/internal/delivery"
	"github.com/aqcool/cool-agent-go/knowledge/internal/evidence"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

// WithOriginalOpener supplies a concurrent, scope-authorizing URI opener for HandleTask.
// On success Knowledge closes the reader if it implements io.Closer. An optional
// SaveAsset also receives layout.json. The store records the layout under "layout"
// and each named parser asset under "asset:<name>". A nil opener disables parsing.
func WithOriginalOpener(open func(context.Context, store.Scope, string) (extractor.Input, error)) Option {
	return func(k *BuiltinKnowledge) { k.openOriginal = open }
}

// WithChunker sets the default whole-document strategy for ingestion. The strategy must support
// concurrent tasks. By default or with nil, each nonempty block becomes one chunk,
// except FAQ entries which expand into answer parents and question children.
func WithChunker(strategy chunking.Strategy) Option {
	return func(k *BuiltinKnowledge) { k.chunker = strategy }
}

// Add submits one source task and returns the backend ID without reading the source.
// The caller must authorize scope and supply the registered input type with JSON-safe
// arguments suitable for the queue. A worker and knowledge store are required.
// Resubmission can create duplicate items, even after partial failure.
func (k *BuiltinKnowledge) Add(ctx context.Context, scope store.Scope, key string, input any) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if k.worker == nil {
		return "", errors.New("knowledge worker not configured")
	}
	if k.registry.err != nil {
		return "", k.registry.err
	}
	b := k.registry.handlers[key]
	if b.encode == nil {
		return "", fmt.Errorf("unknown source handler %q", key)
	}
	data, err := b.encode(input)
	if err != nil {
		return "", err
	}
	if _, err := k.sourceKnowledge(ctx, scope); err != nil {
		return "", err
	}
	return k.worker.Enqueue(ctx, worker.Task{Scope: scope, Type: worker.SourceIngest, SourceKey: key, Input: data})
}

// ItemError identifies the stored item at which ingestion stopped.
type ItemError struct {
	// ItemID identifies the affected item in the task scope.
	ItemID int64
	// Err is the original processing or indexing error.
	Err error
}

// Error includes the ID needed for a single-item retry.
func (e *ItemError) Error() string { return fmt.Sprintf("ingest item %d: %v", e.ItemID, e.Err) }

// Unwrap returns the processing or indexing error.
func (e *ItemError) Unwrap() error { return e.Err }

// HandleTask consumes an authorized delivery without enqueueing further work.
// Source materials commit in order until cancellation or the first error.
// Item tasks reuse the stored parser, or refresh only the index for ready items.
// Cleanup reclaims soft-deleted targets and can refresh dependent results.
// Maintain reconciles persisted contributions, Audit only reports findings,
// and Restore locks a retained generated revision after verifying its sources.
// An ItemError identifies a failed item after creation. Prior commits are retained.
func (k *BuiltinKnowledge) HandleTask(ctx context.Context, task worker.Task) (err error) {
	e := HookEvent{Scope: task.Scope, TaskType: task.Type, SourceKey: task.SourceKey, ItemID: task.ItemID, Stage: "dispatch"}
	if len(k.hooks) > 0 {
		e.TaskID, e.Attempt = delivery.Attempt(ctx)
		defer func() { k.hooks.report(ctx, e, err) }()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := task.Validate(); err != nil {
		return err
	}
	if task.Type == worker.Cleanup {
		e.Stage = "cleanup"
		if task.ItemID > 0 && (k.gen.faq.Hooks.Generate != nil || k.gen.wiki.Hooks.Extract != nil) {
			base, err := k.sourceKnowledge(ctx, task.Scope)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			if err == nil {
				if err = k.reconcile(ctx, base, task); err != nil {
					return err
				}
			}
		}
		return k.cleanup(ctx, task)
	}
	if k.registry.err != nil {
		return k.registry.err
	}
	scope := task.Scope
	if task.Type == worker.Maintain || task.Type == worker.Audit || task.Type == worker.Restore {
		base, err := k.sourceKnowledge(ctx, scope)
		if err != nil {
			return err
		}
		e.Stage = string(task.Type)
		return k.reconcile(ctx, base, task)
	}
	if task.Type == worker.ItemIngest {
		base, err := k.sourceKnowledge(ctx, scope)
		if err != nil {
			return err
		}
		item, err := k.knowStore.GetItem(ctx, scope, task.ItemID)
		if err != nil {
			return err
		}
		if item == nil || item.Scope != scope || item.ID != task.ItemID {
			return store.ErrNotFound
		}
		if item.ProcessStatus != store.ProcessStatusReady {
			if err := k.applyParserSelector(ctx, item); err != nil {
				e.ItemID, e.Stage = item.ID, "parse"
				if ctx.Err() == nil {
					_, statusErr := k.knowStore.SetItemProcessStatus(ctx, item.Scope, item.ID, store.ProcessStatusFailed)
					err = errors.Join(err, statusErr)
				}
				return &ItemError{ItemID: item.ID, Err: err}
			}
		}
		if err := k.ingest(ctx, &e, base, item, k.registry.parsers[item.ParserKey].Parser); err != nil {
			return err
		}
		if managed(item.Metadata) {
			return nil
		}
		return k.reconcile(ctx, base, task)
	}

	b := k.registry.handlers[task.SourceKey]
	if b.decode == nil {
		return fmt.Errorf("unknown source handler %q", task.SourceKey)
	}
	input, err := b.decode(task.Input)
	if err != nil {
		return err
	}
	if k.openOriginal == nil {
		return errors.New("original opener not configured")
	}
	var target *store.Knowledge
	err = k.dispatchSource(ctx, scope, task.SourceKey, input, func(base *store.Knowledge, m source.Material, parser extractor.Parser) error {
		target = base
		if err := validateSourceMetadata(m.Item.Metadata); err != nil {
			return err
		}
		m.Item.ParserKey = m.Parser
		item, err := k.knowStore.CreateItem(ctx, scope, m.Item)
		if err != nil {
			return fmt.Errorf("create knowledge item: %w", err)
		}
		if item == nil || item.ID <= 0 || item.Scope != scope {
			return store.ErrNotFound
		}
		if err := k.ingest(ctx, &e, base, item, parser); err != nil {
			return err
		}
		e.ItemID, e.Stage = 0, "dispatch"
		return nil
	})
	if err != nil || target == nil {
		return err
	}
	return k.reconcile(ctx, target, task)
}

func (k *BuiltinKnowledge) applyParserSelector(ctx context.Context, item *store.Item) error {
	if k.selectParser == nil {
		return nil
	}
	key, err := k.selectParser(ctx, item.Scope, *item)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if key == "" || key == item.ParserKey {
		return nil
	}
	if isNil(k.registry.parsers[key].Parser) {
		return fmt.Errorf("unknown parser %q", key)
	}
	spec := item.ItemSpec
	spec.ParserKey = key
	if _, err := k.knowStore.UpdateItem(ctx, item.Scope, item.ID, spec); err != nil {
		return fmt.Errorf("save parser key: %w", err)
	}
	item.ItemSpec = spec
	return nil
}

func (k *BuiltinKnowledge) ingest(ctx context.Context, e *HookEvent, base *store.Knowledge, item *store.Item, parser extractor.Parser) (err error) {
	defer func() {
		if err != nil {
			err = &ItemError{ItemID: item.ID, Err: err}
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if managed(item.Metadata) {
		if err := k.checkEvidence(ctx, item.Scope, item.Metadata["generation_refs"]); err != nil {
			return err
		}
	}
	e.ItemID = item.ID
	err = k.hooks.run(ctx, e, "before_ingest", func(h Hooks) error {
		if h.BeforeIngest != nil {
			return h.BeforeIngest(ctx, *e, item.ItemSpec)
		}
		return nil
	})
	replay := item.ProcessStatus == store.ProcessStatusReady
	var chunks []store.Chunk
	if err == nil && !replay {
		chunks, err = k.processItem(ctx, e, base, item, parser)
	}
	if err != nil {
		if !replay && ctx.Err() == nil {
			_, statusErr := k.knowStore.SetItemProcessStatus(ctx, item.Scope, item.ID, store.ProcessStatusFailed)
			err = errors.Join(err, statusErr)
		}
		return err
	}
	if !isNil(k.vectorStore) || k.graphIndex != nil {
		k.hooks.progress(ctx, e, "index")
		if err := k.indexItem(ctx, item, chunks, replay); err != nil {
			return err
		}
		k.hooks.notify(ctx, e, "after_index")
	}
	k.hooks.notify(ctx, e, "after_ingest")
	return nil
}

func (k *BuiltinKnowledge) indexItem(ctx context.Context, item *store.Item, chunks []store.Chunk, replay bool) error {
	parents := make(map[int]int64)
	var parsed graph.Data
	var page store.Page
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if replay {
			// A ready item already committed its chunks. Reuse their IDs across pages.
			result, err := k.knowStore.ListChunks(ctx, item.Scope, item.ID, page)
			if err != nil {
				return err
			}
			chunks, page.Cursor = result.Rows, result.NextCursor
		}
		if err := k.indexChunks(ctx, item, chunks, parents, &parsed); err != nil {
			return err
		}
		if page.Cursor == "" {
			break
		}
	}
	if len(parsed.Nodes)+len(parsed.Edges) > 0 {
		if err := k.indexGraph(ctx, &parsed); err != nil {
			return fmt.Errorf("index parser graph: %w", err)
		}
	}
	return nil
}

func (k *BuiltinKnowledge) chunkerFor(parser string) chunking.Strategy {
	if strategy := k.registry.parsers[parser].Chunker; !isNil(strategy) {
		return strategy
	}
	return k.chunker
}

func (k *BuiltinKnowledge) processItem(ctx context.Context, e *HookEvent, base *store.Knowledge, item *store.Item, parser extractor.Parser) ([]store.Chunk, error) {
	if parser == nil {
		return nil, fmt.Errorf("unknown parser %q", item.ParserKey)
	}
	if k.openOriginal == nil {
		return nil, errors.New("original opener not configured")
	}
	if strings.TrimSpace(item.URI) == "" {
		return nil, errors.New("missing original URI")
	}
	k.hooks.progress(ctx, e, "open")
	in, err := k.openOriginal(ctx, item.Scope, item.URI)
	if err != nil {
		return nil, fmt.Errorf("open original: %w", err)
	}
	if isNil(in.Reader) {
		return nil, errors.New("missing original reader")
	}
	if in.Filename == "" {
		in.Filename = item.Title
	}
	if in.ContentType == "" {
		in.ContentType = item.ContentType
	}
	save := in.SaveAsset
	assets := trackAssets(&in)
	layout, err := k.parseOriginal(ctx, e, parser, in)
	if err != nil {
		return nil, fmt.Errorf("parse original: %w", err)
	}
	if layout == nil {
		return nil, errors.New("missing parsed layout")
	}
	if err := k.hooks.run(ctx, e, "after_parse", func(h Hooks) error {
		if h.AfterParse != nil {
			return h.AfterParse(ctx, *e, layout)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	specs, err := k.prepareChunks(ctx, e, layout, item)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return k.commitItem(ctx, e, base, item, layout, specs, save, assets)
}

func (k *BuiltinKnowledge) commitItem(ctx context.Context, e *HookEvent, base *store.Knowledge, item *store.Item, layout *extractor.Document, specs []store.ChunkSpec, save extractor.AssetSaver, assets map[string]string) ([]store.Chunk, error) {
	if err := k.enrich(ctx, base, item, specs); err != nil {
		return nil, err
	}
	k.hooks.progress(ctx, e, "commit")
	artifacts, err := saveLayout(ctx, layout, save)
	if err != nil {
		return nil, err
	}
	maps.Copy(artifacts, assets)
	if managed(item.Metadata) {
		history, err := revisions(item)
		if err != nil {
			return nil, err
		}
		if len(history) > 0 && artifacts == nil {
			artifacts = map[string]string{}
		}
		for _, r := range history {
			artifacts[r.Key] = r.Spec.URI
		}
	}
	if err := k.updateWikiPage(ctx, base, item, layout); err != nil {
		return nil, fmt.Errorf("update wiki page: %w", err)
	}
	if k.cleanReplaced && e.TaskType == worker.ItemIngest {
		if err := k.releaseReplaced(ctx, item, artifacts); err != nil {
			return nil, fmt.Errorf("clean previous item index: %w", err)
		}
	}
	return k.knowStore.ReplaceChunks(ctx, item.Scope, item.ID, specs, artifacts)
}

// Parsers may save several assets concurrently before returning the layout.
func trackAssets(in *extractor.Input) map[string]string {
	save := in.SaveAsset
	if save == nil {
		return nil
	}
	assets := make(map[string]string)
	var mu sync.Mutex
	in.SaveAsset = func(ctx context.Context, name string, r io.Reader) (string, error) {
		uri, err := save(ctx, name, r)
		if err == nil && uri != "" {
			mu.Lock()
			assets["asset:"+name] = uri
			mu.Unlock()
		}
		return uri, err
	}
	return assets
}

func (k *BuiltinKnowledge) prepareChunks(ctx context.Context, e *HookEvent, layout *extractor.Document, item *store.Item) ([]store.ChunkSpec, error) {
	if err := k.hooks.run(ctx, e, "before_chunk", func(h Hooks) error {
		if h.BeforeChunk != nil {
			return h.BeforeChunk(ctx, *e, layout)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	input := layout
	var parsed *graph.Data
	if layout.Graph != nil && k.graphIndex != nil {
		parsed = layout.Graph
		if err := k.graphIndex.validateIndex(); err != nil {
			return nil, fmt.Errorf("index graph: %w", err)
		}
		input = evidence.MarkBlocks(layout)
	}
	k.hooks.progress(ctx, e, "chunk")
	specs, err := chunking.Chunk(ctx, input, k.chunkerFor(item.ParserKey))
	if err != nil {
		return nil, err
	}
	if err := k.hooks.run(ctx, e, "after_chunk", func(h Hooks) error {
		if h.AfterChunk == nil {
			return nil
		}
		if err := h.AfterChunk(ctx, *e, specs); err != nil {
			return err
		}
		return chunk.Validate(specs)
	}); err != nil {
		return nil, err
	}
	if !isNil(k.vectorStore) || k.graphIndex != nil {
		if err := k.indexFields(ctx, e, item, specs); err != nil {
			return nil, err
		}
	}
	if err := evidence.Prepare(specs, parsed); err != nil {
		return nil, err
	}
	if parsed == nil && k.graphIndex != nil && !isNil(k.graphConfig.extraction) {
		k.hooks.progress(ctx, e, "extract_relations")
		if err := k.prepareRelations(ctx, specs); err != nil {
			return nil, err
		}
	}
	return specs, nil
}

func saveLayout(ctx context.Context, layout *extractor.Document, save extractor.AssetSaver) (map[string]string, error) {
	if save == nil {
		return nil, nil
	}
	data, err := json.Marshal(layout)
	if err != nil {
		return nil, err
	}
	uri, err := save(ctx, "layout.json", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("save layout: %w", err)
	}
	if strings.TrimSpace(uri) == "" {
		return nil, errors.New("missing layout URI")
	}
	return map[string]string{"layout": uri}, ctx.Err()
}

func (k *BuiltinKnowledge) parseOriginal(ctx context.Context, e *HookEvent, parser extractor.Parser, in extractor.Input) (_ *extractor.Document, err error) {
	if closer, ok := in.Reader.(io.Closer); ok {
		defer func() { err = errors.Join(err, closer.Close()) }()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := k.hooks.run(ctx, e, "before_parse", func(h Hooks) error {
		if h.BeforeParse == nil {
			return nil
		}
		params := extractor.Input{Filename: in.Filename, ContentType: in.ContentType, Size: in.Size}
		if err := h.BeforeParse(ctx, *e, &params); err != nil {
			return err
		}
		in.Filename, in.ContentType, in.Size = params.Filename, params.ContentType, params.Size
		return nil
	}); err != nil {
		return nil, err
	}
	k.hooks.progress(ctx, e, "parse")
	return parser.Parse(ctx, in)
}

func (k *BuiltinKnowledge) chunkDocument(item *store.Item, c store.Chunk, parents map[int]int64, parsed *graph.Data) (*document.Document, error) {
	if raw := c.Metadata[evidence.ParserKey]; k.graphIndex != nil && raw != nil {
		if err := evidence.Restore(parsed, chunk.Document(c, map[string]any{}), raw); err != nil {
			return nil, fmt.Errorf("restore graph for chunk %d: %w", c.ID, err)
		}
	}
	if c.Type == store.ChunkTypeParent {
		parents[c.Index] = c.ID
		return nil, nil
	}
	doc := chunk.Indexed(c, item)
	if c.ParentIndex != nil {
		id, ok := parents[*c.ParentIndex]
		if !ok {
			return nil, fmt.Errorf("missing parent for chunk %d", c.ID)
		}
		doc.Metadata["parent_chunk_id"] = strconv.FormatInt(id, 10)
	}
	return doc, nil
}

func (k *BuiltinKnowledge) indexChunks(ctx context.Context, item *store.Item, chunks []store.Chunk, parents map[int]int64, parsed *graph.Data) error {
	batch, ok := k.embedder.(embedder.BatchEmbedder)
	size := k.batchSize
	if !ok || size < 2 {
		size = 1
	}
	for len(chunks) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(size, len(chunks))
		docs := make([]*document.Document, 0, n)
		for _, c := range chunks[:n] {
			if c.Scope != item.Scope || c.ItemID != item.ID || c.ID <= 0 {
				return store.ErrNotFound
			}
			doc, err := k.chunkDocument(item, c, parents, parsed)
			if err != nil {
				return err
			}
			if doc == nil {
				continue
			}
			if err := k.indexRelations(ctx, doc, c.Metadata[evidence.Key]); err != nil {
				return fmt.Errorf("index relations for chunk %d: %w", c.ID, err)
			}
			if !isNil(k.vectorStore) {
				docs = append(docs, doc)
			}
		}
		chunks = chunks[n:]
		if len(docs) == 0 {
			continue
		}
		if size == 1 {
			if err := k.addDocument(ctx, docs[0]); err != nil {
				return err
			}
		} else if err := k.indexBatch(ctx, batch, docs); err != nil {
			return err
		}
	}
	return nil
}

func (k *BuiltinKnowledge) indexBatch(ctx context.Context, batch embedder.BatchEmbedder, docs []*document.Document) error {
	texts := make([]string, len(docs))
	for i, doc := range docs {
		texts[i] = buildEmbeddingText(doc)
	}
	vectors, err := batch.GetEmbeddings(ctx, texts)
	if err != nil {
		return fmt.Errorf("embed chunks: %w", err)
	}
	if err := validateEmbeddingBatch(vectors, len(docs)); err != nil {
		return err
	}
	for i, doc := range docs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := k.vectorStore.Add(ctx, doc, vectors[i]); err != nil {
			return fmt.Errorf("index chunk %s: %w", doc.ID, err)
		}
	}
	return nil
}
