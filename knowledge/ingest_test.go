package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/auto"
	"github.com/aqcool/cool-agent-go/knowledge/source/dir"
	"github.com/aqcool/cool-agent-go/knowledge/source/feishu"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type taskQueue struct {
	tasks []worker.Task
	err   error
}

func (q *taskQueue) Enqueue(_ context.Context, t worker.Task) (string, error) {
	q.tasks = append(q.tasks, t)
	if q.err != nil {
		return "", q.err
	}
	return "task-id", nil
}

type ingestStore struct {
	dispatchStore
	items  []*store.Item
	chunks map[int64][]store.Chunk
}

func (s *ingestStore) CreateItem(_ context.Context, scope store.Scope, in store.NewItem) (*store.Item, error) {
	item := &store.Item{Scope: scope, ID: int64(len(s.items) + 1), ItemSpec: in.ItemSpec, Metadata: in.Metadata, ProcessStatus: store.ProcessStatusPending}
	s.items = append(s.items, item)
	return item, nil
}

func (s *ingestStore) GetItem(_ context.Context, _ store.Scope, id int64) (*store.Item, error) {
	return s.items[id-1], nil
}

func (s *ingestStore) UpdateItem(_ context.Context, _ store.Scope, id int64, spec store.ItemSpec) (*store.Item, error) {
	item := s.items[id-1]
	if spec.ParserKey == "" {
		spec.ParserKey = item.ParserKey
	}
	item.ItemSpec = spec
	return item, nil
}

func (s *ingestStore) SetItemProcessStatus(_ context.Context, _ store.Scope, id int64, status string) (*store.Item, error) {
	item := s.items[id-1]
	item.ProcessStatus = status
	return item, nil
}

func (s *ingestStore) ReplaceChunks(_ context.Context, scope store.Scope, id int64, parts []store.ChunkSpec, artifacts map[string]string) ([]store.Chunk, error) {
	if s.chunks == nil {
		s.chunks = map[int64][]store.Chunk{}
	}
	for i, p := range parts {
		s.chunks[id] = append(s.chunks[id], store.Chunk{Scope: scope, ItemID: id, ID: 100*id + int64(i), ChunkSpec: p})
	}
	s.items[id-1].ProcessStatus = store.ProcessStatusReady
	s.items[id-1].Artifacts = artifacts
	return s.chunks[id], nil
}

func (s *ingestStore) ListChunks(_ context.Context, _ store.Scope, id int64, _ store.Page) (store.Result[store.Chunk], error) {
	return store.Result[store.Chunk]{Rows: s.chunks[id]}, nil
}

type parseFunc func(context.Context, extractor.Input) (*extractor.Document, error)

func (f parseFunc) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	return f(ctx, in)
}
func (parseFunc) SupportedFormats() []string { return nil }

func parseTestText(_ context.Context, in extractor.Input) (*extractor.Document, error) {
	data, err := io.ReadAll(in.Reader)
	if err != nil {
		return nil, err
	}
	return &extractor.Document{Blocks: []extractor.Block{{ID: "1", Type: extractor.BlockText, Text: string(data)}}}, nil
}

type originalReader struct {
	io.Reader
	closed int
}

func (r *originalReader) Close() error { r.closed++; return nil }

func TestAddFeishu(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "all"
		if fail {
			name = "retry second"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			scope := store.Scope{TenantID: 7, KnowledgeID: 11}
			db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
			queue := &taskQueue{}
			producer := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue), knowledge.WithSourceHandler("feishu", feishu.Handler{}))
			const large = json.Number("9223372036854775807")
			id, err := producer.Add(ctx, scope, "feishu", feishu.Input{DocumentID: "doc", Metadata: store.Metadata{"n": large}})
			require.NoError(t, err)
			require.Equal(t, "task-id", id)
			require.Empty(t, db.items)
			require.Len(t, queue.tasks, 1)
			task := queue.tasks[0]
			require.Equal(t, worker.SourceIngest, task.Type)
			require.Zero(t, task.ItemID)
			reads, downloads := 0, 0
			open := func(context.Context, store.Scope) (source.FileInfo, io.ReadCloser, error) {
				downloads++
				require.Len(t, db.chunks, downloads)
				return source.FileInfo{Filename: "file.pdf", Size: 4}, io.NopCloser(strings.NewReader("scan")), nil
			}
			h := feishu.Handler{
				ReadDocument: func(_ context.Context, s store.Scope, id string) (feishu.Document, error) {
					reads++
					require.Equal(t, scope, s)
					require.Equal(t, "doc", id)
					return feishu.Document{Title: "Title", Markdown: "body", Attachments: []feishu.OpenFile{open, open}}, nil
				},
				Select: func(_ context.Context, _ store.Scope, f source.FileInfo) (string, error) {
					if f.Filename == "content.md" {
						return "md", nil
					}
					return "ocr", nil
				},
				Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
					data, err := io.ReadAll(r)
					return "db://" + string(data), "", err
				},
			}
			var readers []*originalReader
			opener := func(_ context.Context, s store.Scope, uri string) (extractor.Input, error) {
				require.Equal(t, scope, s)
				r := &originalReader{Reader: strings.NewReader(strings.TrimPrefix(uri, "db://"))}
				readers = append(readers, r)
				return extractor.Input{Reader: r, SaveAsset: func(_ context.Context, name string, data io.Reader) (string, error) {
					require.Equal(t, "layout.json", name)
					var layout extractor.Document
					require.NoError(t, json.NewDecoder(data).Decode(&layout))
					require.Len(t, layout.Blocks, 1)
					return "db://layout", nil
				}}, nil
			}
			parseErr := errors.New("parse failed")
			parser := func(want string) parseFunc {
				return func(_ context.Context, in extractor.Input) (*extractor.Document, error) {
					data, err := io.ReadAll(in.Reader)
					require.NoError(t, err)
					require.Equal(t, want, string(data))
					require.NotEmpty(t, in.ContentType)
					if fail && want == "scan" {
						return nil, parseErr
					}
					return &extractor.Document{Blocks: []extractor.Block{{ID: "b", Type: extractor.BlockText, Text: want, Locations: []location.Span{{Page: 2}, {Page: 2}, {Page: 3}}}}}, nil
				}
			}
			consumer := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSourceHandler("feishu", h),
				knowledge.WithParsers([]knowledge.ParserBinding{{Key: "md", Parser: parser("body")}, {Key: "ocr", Parser: parser("scan")}}),
				knowledge.WithOriginalOpener(opener), knowledge.WithChunker(chunking.NewFixedSizeChunking(chunking.WithChunkSize(2))))
			err = consumer.HandleTask(ctx, task)
			if fail {
				require.ErrorIs(t, err, parseErr)
				var stopped *knowledge.ItemError
				require.ErrorAs(t, err, &stopped)
				require.EqualValues(t, 2, stopped.ItemID)
				require.Len(t, db.items, 2)
				require.Equal(t, store.ProcessStatusReady, db.items[0].ProcessStatus)
				require.Equal(t, store.ProcessStatusFailed, db.items[1].ProcessStatus)
				fail = false
				err = consumer.HandleTask(ctx, worker.Task{Scope: scope, Type: worker.ItemIngest, ItemID: stopped.ItemID})
				require.Len(t, db.items, 2)
				require.Equal(t, 1, downloads)
			} else {
				require.Len(t, db.items, 3)
				require.Equal(t, 2, downloads)
			}
			require.NoError(t, err)
			require.Equal(t, 1, reads)
			require.Len(t, readers, 3)
			for _, r := range readers {
				require.Equal(t, 1, r.closed)
			}
			require.Equal(t, "md", db.items[0].ParserKey)
			require.Equal(t, "ocr", db.items[1].ParserKey)
			for _, item := range db.items {
				require.Equal(t, large, item.Metadata["n"])
				require.Equal(t, store.ProcessStatusReady, item.ProcessStatus)
				require.Equal(t, "db://layout", item.Artifacts["layout"])
				chunks := db.chunks[item.ID]
				require.Len(t, chunks, 2)
				require.Equal(t, 1, chunks[1].Index)
				require.Equal(t, []location.Span{{BlockID: "b", Page: 2}, {BlockID: "b", Page: 2}, {BlockID: "b", Page: 3}}, chunks[1].Locations)
			}
		})
	}
}

func TestAddValidation(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{KnowledgeID: 5}
	queue := &taskQueue{}
	bindings := knowledge.WithSourceHandlers([]knowledge.SourceBinding{
		knowledge.BindSource("file", file.Handler{}), knowledge.BindSource("dir", dir.Handler{}),
	})
	db := knowledge.WithKnowStore(dispatchStore{scope: scope})
	kb := knowledge.New(db, bindings, knowledge.WithWorker(queue))
	in := file.Input{URI: "db://1"}
	_, err := knowledge.New(db, bindings).Add(ctx, scope, "file", in)
	require.ErrorContains(t, err, "worker")
	for _, v := range []any{nil, "bad type", file.Input{Reader: strings.NewReader("data")}, file.Input{Metadata: store.Metadata{"callback": func() {}}}} {
		_, err := kb.Add(ctx, scope, "file", v)
		require.Error(t, err)
	}
	_, err = kb.Add(ctx, scope, "dir", dir.Input{Root: fstest.MapFS{}})
	require.Error(t, err)
	_, err = kb.Add(ctx, scope, "missing", in)
	require.Error(t, err)
	_, err = kb.Add(ctx, store.Scope{TenantID: 1, KnowledgeID: 5}, "file", in)
	require.ErrorIs(t, err, store.ErrNotFound)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = kb.Add(canceled, scope, "file", in)
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, queue.tasks)
	queue.err = errors.New("queue unavailable")
	_, err = kb.Add(ctx, scope, "file", in)
	require.ErrorIs(t, err, queue.err)
	require.Len(t, queue.tasks, 1)
	require.ErrorIs(t, kb.HandleTask(canceled, queue.tasks[0]), context.Canceled)
	require.ErrorContains(t, kb.HandleTask(ctx, queue.tasks[0]), "opener")
	bad := queue.tasks[0]
	bad.Input = `42`
	require.ErrorContains(t, kb.HandleTask(ctx, bad), "decode")
}

type ingestIndex struct {
	vectorstore.VectorStore
	docs []*document.Document
	err  error
}

func (v *ingestIndex) Add(_ context.Context, d *document.Document, _ []float64) error {
	v.docs = append(v.docs, d)
	return v.err
}

func TestParserSelector(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 2, KnowledgeID: 5}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "old"}})
	require.NoError(t, err)
	selected := func(context.Context, extractor.Input) (*extractor.Document, error) {
		return &extractor.Document{Blocks: []extractor.Block{{ID: "1", Type: extractor.BlockText, Text: "selected"}}}, nil
	}
	opener := func(context.Context, store.Scope, string) (extractor.Input, error) {
		return extractor.Input{Reader: strings.NewReader("original")}, nil
	}
	calls := 0
	var selectedIDs []int64
	selector := func(_ context.Context, s store.Scope, got store.Item) (string, error) {
		calls++
		selectedIDs = append(selectedIDs, got.ID)
		require.Equal(t, scope, s)
		switch calls {
		case 1:
			require.Equal(t, "original title", got.Title)
			return "new", nil
		case 2:
			return "new", nil
		default:
			return "", nil
		}
	}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithOriginalOpener(opener), knowledge.WithParsers([]knowledge.ParserBinding{
		{Key: "old", Parser: parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
			t.Fatal("selected parser was not used")
			return nil, nil
		})},
		{Key: "new", Parser: parseFunc(selected)},
	}), knowledge.WithParserSelector(selector))
	item.Title = "original title"
	task := worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: item.ID}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, calls)
	require.Equal(t, "new", item.ParserKey)
	require.Len(t, db.chunks[item.ID], 1)
	require.Equal(t, "selected", db.chunks[item.ID][0].Content)
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, calls)
	require.Equal(t, "selected", db.chunks[item.ID][0].Content)

	_, err = db.UpdateItem(ctx, scope, item.ID, store.ItemSpec{Title: item.Title, URI: item.URI, ParserKey: "old"})
	require.NoError(t, err)
	_, err = db.SetItemProcessStatus(ctx, scope, item.ID, store.ProcessStatusPending)
	require.NoError(t, err)
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, "new", item.ParserKey)
	require.Equal(t, 2, calls)

	second, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://2", ParserKey: "new"}})
	require.NoError(t, err)
	require.NoError(t, kb.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: second.ID}))
	require.Equal(t, "new", second.ParserKey)
	require.Equal(t, 3, calls)
	require.Equal(t, []int64{item.ID, item.ID, second.ID}, selectedIDs)

	selectorErr := errors.New("cannot select parser")
	var failure knowledge.HookEvent
	failing := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithOriginalOpener(opener),
		knowledge.WithParser("new", parseFunc(selected)),
		knowledge.WithParserSelector(func(context.Context, store.Scope, store.Item) (string, error) {
			return "", selectorErr
		}),
		knowledge.WithHooks(knowledge.Hooks{OnError: func(_ context.Context, event knowledge.HookEvent, _ error) {
			failure = event
		}}))
	failed, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://3", ParserKey: "new"}})
	require.NoError(t, err)
	err = failing.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: failed.ID})
	require.ErrorIs(t, err, selectorErr)
	var itemErr *knowledge.ItemError
	require.ErrorAs(t, err, &itemErr)
	require.Equal(t, failed.ID, itemErr.ItemID)
	require.Equal(t, store.ProcessStatusFailed, failed.ProcessStatus)
	require.Equal(t, failed.ID, failure.ItemID)
	require.Equal(t, "parse", failure.Stage)

	unknown := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithOriginalOpener(opener),
		knowledge.WithParser("new", parseFunc(selected)),
		knowledge.WithParserSelector(func(context.Context, store.Scope, store.Item) (string, error) {
			return "missing", nil
		}))
	missing, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://4", ParserKey: "new"}})
	require.NoError(t, err)
	err = unknown.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: missing.ID})
	require.ErrorContains(t, err, `unknown parser "missing"`)
	require.Equal(t, store.ProcessStatusFailed, missing.ProcessStatus)
	require.Empty(t, db.chunks[missing.ID])
}

func TestIngestIndexRetry(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 2, KnowledgeID: 5}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1"}})
	require.NoError(t, err)
	task := worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: item.ID}
	index := &ingestIndex{err: errors.New("offline")}
	calls := 0
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithVectorStore(index),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			calls++
			return extractor.Input{Reader: strings.NewReader("original")}, nil
		}),
		knowledge.WithParser("table", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
			return &extractor.Document{Blocks: []extractor.Block{
				{Type: extractor.BlockTable, Table: &extractor.Table{Rows: [][]string{{"001", "value"}}}},
				{Type: extractor.BlockImage, URI: "db://asset"},
			}}, nil
		})))
	item.TenantID++
	require.ErrorIs(t, kb.HandleTask(ctx, task), store.ErrNotFound)
	item.TenantID--
	require.ErrorContains(t, kb.HandleTask(ctx, task), "unknown parser")
	require.Zero(t, calls)
	item.ParserKey = "table"
	require.ErrorIs(t, kb.HandleTask(ctx, task), index.err)
	require.Equal(t, store.ProcessStatusReady, item.ProcessStatus)
	index.err = nil
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, calls)
	require.Len(t, index.docs, 3)
	require.Equal(t, index.docs[0].ID, index.docs[1].ID)
	require.Equal(t, "2", index.docs[0].Metadata["tenant_id"])
	require.Equal(t, "001\tvalue", index.docs[1].Content)
	require.Equal(t, "db://asset", index.docs[2].Content)
}

func TestTaskResolvesDirectoryOnConsumer(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{KnowledgeID: 5}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	queue := &taskQueue{}
	roots := 0
	resolve := func(_ context.Context, s store.Scope) (fs.FS, error) {
		roots++
		if roots > 2 {
			return nil, nil
		}
		require.Equal(t, scope, s)
		return fstest.MapFS{"file.txt": {Data: []byte("data")}}, nil
	}
	save := func(_ context.Context, _ store.Scope, info source.FileInfo, _ io.Reader) (string, string, error) {
		require.Equal(t, "file.txt", info.Filename)
		return "db://file.txt", "", nil
	}
	choose := func(context.Context, store.Scope, source.FileInfo) (string, error) { return "text", nil }
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue),
		knowledge.WithSourceHandlers([]knowledge.SourceBinding{
			knowledge.BindSource("dir", dir.Handler{ResolveRoot: resolve, Save: save, Select: choose}),
			knowledge.BindSource("auto", auto.Handler{ResolveRoot: resolve, Save: save, Select: choose}),
		}),
		knowledge.WithParser("text", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
			return &extractor.Document{Blocks: []extractor.Block{{Type: extractor.BlockText, Text: "data"}}}, nil
		})),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("data")}, nil
		}))
	_, err := kb.Add(ctx, scope, "dir", dir.Input{FileExtensions: []string{".md"}})
	require.NoError(t, err)
	_, err = kb.Add(ctx, scope, "auto", auto.Input{Values: []string{"file.txt"}})
	require.NoError(t, err)
	require.Zero(t, roots)
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[0]))
	require.Empty(t, db.items)
	require.NoError(t, kb.HandleTask(ctx, queue.tasks[1]))
	require.Len(t, db.items, 1)
	require.Equal(t, 2, roots)
	require.ErrorContains(t, kb.HandleTask(ctx, queue.tasks[1]), "missing directory root")
	require.Len(t, db.items, 1)
	require.Len(t, queue.tasks, 2)
}

func TestIngestCanceledWhileOpening(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := store.Scope{KnowledgeID: 5}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "text"}})
	require.NoError(t, err)
	reader := &originalReader{Reader: strings.NewReader("data")}
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithParser("text", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		t.Fatal("parsed after cancellation")
		return nil, nil
	})), knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
		cancel()
		return extractor.Input{Reader: reader}, nil
	}))
	err = kb.HandleTask(ctx, worker.Task{Scope: scope, ItemID: item.ID, Type: worker.ItemIngest})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, reader.closed)
	require.Empty(t, db.chunks)
}

type batchRecorder struct {
	embedder.Embedder
	requests [][]string
}

func (e *batchRecorder) GetEmbeddings(_ context.Context, texts []string) ([][]float64, error) {
	e.requests = append(e.requests, texts)
	vectors := make([][]float64, len(texts))
	for i := range texts {
		vectors[i] = []float64{1}
	}
	return vectors, nil
}

func TestWorkerIndexesParserOutput(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{KnowledgeID: 1}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://1", ParserKey: "symbols"}, Metadata: store.Metadata{"topic": "code"}})
	require.NoError(t, err)
	task := worker.Task{Scope: scope, Type: worker.ItemIngest, ItemID: item.ID}
	index := &ingestIndex{}
	emb := &batchRecorder{}
	opts := []knowledge.Option{knowledge.WithKnowStore(db), knowledge.WithVectorStore(index), knowledge.WithEmbedder(emb), knowledge.WithEmbeddingBatchSize(2),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader("code")}, nil
		}),
		knowledge.WithParser("symbols", parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
			return &extractor.Document{Graph: &graph.Data{}, Blocks: []extractor.Block{
				{Text: "A", EmbeddingText: "context A", Metadata: map[string]any{"symbol": "a"}},
				{Text: "B", EmbeddingText: "context B"}, {Text: "C", EmbeddingText: "context C"},
			}}, nil
		}))}
	bad := knowledge.New(append(opts, knowledge.WithGraphIndex(knowledge.NewGraphKnowledge()))...)
	require.ErrorContains(t, bad.HandleTask(ctx, task), "graph store")
	require.Equal(t, store.ProcessStatusFailed, item.ProcessStatus)
	require.Empty(t, index.docs)
	kb := knowledge.New(opts...)
	require.NoError(t, kb.HandleTask(ctx, task))
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, [][]string{{"context A", "context B"}, {"context C"}, {"context A", "context B"}, {"context C"}}, emb.requests)
	require.Len(t, index.docs, 6)
	require.Equal(t, "A", index.docs[0].Content)
	require.Equal(t, index.docs[0], index.docs[3])
	require.Equal(t, "code", index.docs[0].Metadata["topic"])
	require.Equal(t, "a", index.docs[0].Metadata["symbol"])
	require.NotContains(t, index.docs[0].Metadata, source.MetaPrefix+"embedding_text")
}

func TestWorkerRetriesTimedChunksFromStore(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 3, KnowledgeID: 5}
	db := &ingestStore{dispatchStore: dispatchStore{scope: scope}}
	item, err := db.CreateItem(ctx, scope, store.NewItem{ItemSpec: store.ItemSpec{URI: "db://recording", ParserKey: "meeting"}})
	require.NoError(t, err)
	index := &ingestIndex{err: errors.New("offline")}
	var saved extractor.Document
	parses := 0
	parser := parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		parses++
		var layout extractor.Document
		err := json.Unmarshal([]byte(`{"blocks":[
   {"type":"video_scene","id":"scene","text":"会议","locations":[{"start_ms":0,"end_ms":6000}]},
   {"type":"transcript","id":"speech","text":"开场","locations":[{"start_ms":1,"end_ms":4000}]}
  ]}`), &layout)
		return &layout, err
	})
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithVectorStore(index),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: "meeting", Parser: parser, Chunker: chunking.Video{}}}),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader(""), SaveAsset: func(_ context.Context, name string, r io.Reader) (string, error) {
				return "db://" + name, json.NewDecoder(r).Decode(&saved)
			}}, nil
		}))
	task := worker.Task{Type: worker.ItemIngest, Scope: scope, ItemID: item.ID}
	require.ErrorIs(t, kb.HandleTask(ctx, task), index.err)
	require.Len(t, saved.Blocks, 2)
	require.EqualValues(t, 0, *saved.Blocks[0].Locations[0].StartMS)
	require.EqualValues(t, 4000, *saved.Blocks[1].Locations[0].EndMS)
	require.Len(t, db.chunks[item.ID], 1)
	locs := db.chunks[item.ID][0].Locations
	require.Len(t, locs, 2)
	require.Equal(t, "scene", locs[0].BlockID)
	require.EqualValues(t, 0, *locs[0].StartMS)
	require.EqualValues(t, 6000, *locs[0].EndMS)
	require.Equal(t, "speech", locs[1].BlockID)
	require.EqualValues(t, 1, *locs[1].StartMS)
	require.EqualValues(t, 4000, *locs[1].EndMS)
	index.err = nil
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, parses)
	require.Len(t, index.docs, 2)
	require.Equal(t, index.docs[0], index.docs[1])
	require.Equal(t, "会议\n开场", index.docs[1].Content)
	require.Equal(t, []string{"scene", "speech"}, index.docs[1].Metadata["source_segment_ids"])
}
