package knowledge_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader/markdown"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	faqparser "github.com/aqcool/cool-agent-go/knowledge/extractor/faq"
	"github.com/aqcool/cool-agent-go/knowledge/faq"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/auto"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/stretchr/testify/require"
)

type generationStore struct {
	wikiStore
	next                  int64
	itemLists, chunkLists int
}

func (db *generationStore) ListItems(_ context.Context, scope store.Scope, _ store.ItemQuery) (store.Result[store.ItemSummary], error) {
	db.itemLists++
	var result store.Result[store.ItemSummary]
	for _, it := range db.items {
		if it.Scope == scope {
			result.Rows = append(result.Rows, store.ItemSummary{ID: it.ID, Title: it.Title, Metadata: it.Metadata, ProcessStatus: it.ProcessStatus, Status: it.Status})
		}
	}
	return result, nil
}

func (db *generationStore) ListChunks(ctx context.Context, scope store.Scope, id int64, page store.Page) (store.Result[store.Chunk], error) {
	db.chunkLists++
	return db.ingestStore.ListChunks(ctx, scope, id, page)
}

func (db *generationStore) UpdateItem(_ context.Context, _ store.Scope, id int64, s store.ItemSpec) (*store.Item, error) {
	db.items[id-1].ItemSpec = s
	return db.items[id-1], nil
}
func (db *generationStore) SetItemStatus(_ context.Context, _ store.Scope, id int64, s string) (*store.Item, error) {
	db.items[id-1].Status = s
	return db.items[id-1], nil
}
func (db *generationStore) GetChunks(_ context.Context, scope store.Scope, ids []int64) ([]store.Chunk, error) {
	var result []store.Chunk
	for _, id := range ids {
		for item, rows := range db.chunks {
			if db.items[item-1].Status == store.StatusDisabled {
				continue
			}
			for _, c := range rows {
				if c.Scope == scope && c.ID == id && c.Status != store.StatusDisabled {
					result = append(result, c)
				}
			}
		}
	}
	return result, nil
}
func (db *generationStore) ReplaceChunks(ctx context.Context, scope store.Scope, id int64, specs []store.ChunkSpec, artifacts map[string]string) ([]store.Chunk, error) {
	delete(db.chunks, id)
	rows, err := db.ingestStore.ReplaceChunks(ctx, scope, id, specs, artifacts)
	for i := range rows {
		db.next++
		rows[i].ID = db.next
	}
	return rows, err
}

func TestGeneratedKnowledgeLifecycle(t *testing.T) {
	ctx := context.Background()
	s := store.Scope{TenantID: 11, KnowledgeID: 21}
	db := &generationStore{}
	db.scope = s
	db.base = store.Knowledge{Scope: s, KnowledgeSpec: store.KnowledgeSpec{Type: store.KnowledgeTypeGeneral, MetadataSchema: knowledge.GenerationSchema(), Processing: map[string]any{
		"wiki": true, "faq": true, "history": true, "batch": true, "questions": true, "audit": true,
	}}}
	require.NoError(t, db.base.MetadataSchema.Validate())
	originals := map[string]string{}
	save := func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
		b, err := io.ReadAll(r)
		uri := fmt.Sprintf("db://%d", len(originals))
		originals[uri] = string(b)
		return uri, "", err
	}
	queue := new(taskQueue)
	var lock sync.Mutex
	calls, merges := 0, 0
	var issues []knowledge.Issue
	fail := errors.New("model unavailable")
	opts := []knowledge.Option{
		knowledge.WithWorker(queue), knowledge.WithKnowStore(db),
		knowledge.WithMaintenanceLock(func(ctx context.Context, _ store.Scope, fn func(context.Context) error) error {
			lock.Lock()
			defer lock.Unlock()
			return fn(ctx)
		}),
		knowledge.WithAuditReporter(func(_ context.Context, _ store.Scope, v []knowledge.Issue) error { issues = v; return nil }),
		knowledge.WithSourceHandler("text", text.Handler{Save: save, Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "md", nil }}),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: "md", Parser: reader.Parser{Reader: markdown.New(reader.WithChunk(false))}}, {Key: "faq", Parser: faqparser.Parser{}}}),
		knowledge.WithOriginalOpener(func(_ context.Context, _ store.Scope, uri string) (extractor.Input, error) {
			return extractor.Input{Reader: strings.NewReader(originals[uri])}, nil
		}),
		knowledge.WithQuestions(func(context.Context, store.Scope, string) ([]string, error) { return []string{"when?"}, nil }),
		knowledge.WithFAQGeneration(faq.Config{IndexAnswers: true, Parser: "faq", Save: save, Hooks: faq.Hooks{
			Generate: func(_ context.Context, _ store.Scope, b string) ([]extractor.FAQ, error) {
				calls++
				return []extractor.FAQ{{StandardQuestion: "When?", SimilarQuestions: []string{"What time?"}, NegativeQuestions: []string{"Closed?"}, Answers: []string{b}}}, nil
			},
		}}),
		knowledge.WithWikiGeneration(wiki.Config{Parser: "md", Save: save, Hooks: wiki.Hooks{
			Extract: func(_ context.Context, _ store.Scope, b string) (wiki.Extraction, error) {
				title := "Opening"
				if b == "Tue" {
					title = "Hours"
				}
				return wiki.Extraction{Summary: b, Topics: []wiki.Topic{{Type: "concept", Title: title, Facts: []string{b}}}}, nil
			},
			Resolve: func(_ context.Context, _ store.Scope, _ wiki.Topic, names []string) (string, error) {
				return names[0], nil
			},
			Merge: func(_ context.Context, _ store.Scope, topic wiki.Topic) (string, bool, error) {
				merges++
				if merges == 1 {
					return "", false, fail
				}
				return strings.Join(topic.Facts, " and ") + " [[missing|hours]]", false, nil
			},
		}}),
	}
	kb := knowledge.New(opts...)
	add := func(body string) {
		_, err := kb.Add(ctx, s, "text", text.Input{Title: body, Content: body})
		require.NoError(t, err)
		require.NoError(t, kb.HandleTask(ctx, queue.tasks[len(queue.tasks)-1]))
	}
	add("Mon")
	add("Tue")
	require.Zero(t, db.itemLists)
	require.Len(t, db.items, 2)
	require.Equal(t, 2, calls)
	require.Equal(t, "Mon", db.items[0].Metadata["wiki_summary"])
	require.Contains(t, db.chunks[1][0].Metadata[source.MetaEmbeddingText], "when?")
	maintain := worker.Task{Type: worker.Maintain, Scope: s}
	require.ErrorIs(t, kb.HandleTask(ctx, maintain), fail)
	db.itemLists = 0
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { errs <- knowledge.New(opts...).HandleTask(ctx, maintain) }()
	}
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	// Even an unchanged run must audit a fresh snapshot after publication.
	require.Equal(t, 4, db.itemLists)
	require.Equal(t, 2, calls)
	require.Equal(t, 2, merges)
	require.Len(t, db.items, 5)
	page, answer, home := db.items[2], db.items[3], db.items[4]
	require.Equal(t, "Mon and Tue hours", originals[page.URI])
	require.Contains(t, originals[home.URI], "[[concept/opening")
	require.Equal(t, "Mon\n\nTue", db.chunks[answer.ID][0].Content)
	require.Len(t, answer.Metadata["faq_sources"], 2)
	require.True(t, answer.Metadata["generation_conflict"].(bool))
	require.Contains(t, issues, knowledge.Issue{Type: "conflict", ItemID: answer.ID, Target: "When?"})
	require.NoError(t, kb.HandleTask(ctx, worker.Task{Type: worker.Audit, Scope: s}))
	require.Contains(t, issues, knowledge.Issue{Type: "conflict", ItemID: answer.ID, Target: "When?"})
	require.Equal(t, "When?\n\nMon\n\nTue", db.chunks[answer.ID][1].Content)
	db.rows = []store.ChunkHit{{Chunk: db.chunks[answer.ID][1]}}
	search := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithSearchScope(s),
		knowledge.WithRetriever(&rankedHits{}), knowledge.WithHybridSearch(nil),
		knowledge.WithFAQGeneration(faq.Config{AnswerStrategy: "first", Hooks: faq.Hooks{
			Reject: func(_ context.Context, scope store.Scope, q string, terms []string) (bool, error) {
				require.Equal(t, s, scope)
				require.Equal(t, []string{"Closed?"}, terms)
				return q == "Holiday?", nil
			},
		}}))
	got, err := search.Search(ctx, &knowledge.SearchRequest{Query: "When?"})
	require.NoError(t, err)
	require.Equal(t, "Mon", got.Text)
	require.Equal(t, "When?", got.Document.Metadata["matched_question"])
	_, err = search.Search(ctx, &knowledge.SearchRequest{Query: "Holiday?"})
	require.ErrorIs(t, err, knowledge.ErrNoResults)
	_, err = db.SetItemStatus(ctx, s, 2, store.StatusDisabled)
	require.NoError(t, err)
	_, err = search.Search(ctx, &knowledge.SearchRequest{Query: "When?"})
	require.ErrorIs(t, err, knowledge.ErrNoResults)
	require.ErrorIs(t, kb.HandleTask(ctx, worker.Task{Type: worker.ItemIngest, Scope: s, ItemID: answer.ID}), store.ErrConflict)
	require.NoError(t, kb.HandleTask(ctx, maintain))
	require.Equal(t, "Mon", db.chunks[answer.ID][0].Content)
	require.Equal(t, "Mon hours", originals[page.URI])
	require.Len(t, page.Artifacts, 1)
	var history string
	for key := range page.Artifacts {
		history = key
	}
	restore := worker.Task{Type: worker.Restore, Scope: s, ItemID: page.ID, Input: history}
	require.ErrorIs(t, kb.HandleTask(ctx, restore), store.ErrConflict)
	_, err = db.SetItemStatus(ctx, s, 2, store.StatusEnabled)
	require.NoError(t, err)
	require.NoError(t, kb.HandleTask(ctx, restore))
	require.NoError(t, kb.HandleTask(ctx, restore))
	require.Equal(t, true, page.Metadata["generation_locked"])
	require.Equal(t, "Mon and Tue hours", originals[page.URI])
	db.base.Processing["audit"] = false
	db.itemLists = 0
	require.NoError(t, kb.HandleTask(ctx, maintain))
	require.Equal(t, 1, db.itemLists)
	db.base.Processing["audit"] = true
	require.Equal(t, 3, merges)
	require.Contains(t, originals[home.URI], "[[concept/opening")
	require.NoError(t, knowledge.New(knowledge.WithKnowStore(db), knowledge.WithAuditReporter(func(_ context.Context, _ store.Scope, v []knowledge.Issue) error { issues = v; return nil })).HandleTask(ctx, worker.Task{Type: worker.Audit, Scope: s}))
	require.NotContains(t, issues, knowledge.Issue{Type: "orphan", ItemID: page.ID, Target: "concept/opening"})
	for _, item := range db.items[:2] {
		item.Status = store.StatusDisabled
	}
	db.itemLists = 0
	require.NoError(t, kb.HandleTask(ctx, maintain))
	require.Equal(t, 2, db.itemLists)
	require.NotContains(t, issues, knowledge.Issue{Type: "stale_evidence", ItemID: answer.ID, Target: "When?"})
	require.Equal(t, store.StatusDisabled, answer.Status)
	require.Equal(t, store.StatusDisabled, home.Status)
	require.NotEqual(t, store.StatusDisabled, page.Status)
	require.Len(t, queue.tasks, 2)
}

func TestFAQTables(t *testing.T) {
	csv := "standard_question,similar_questions,answers\nWhen?,What time?,Monday\n"
	sheet := parseFunc(func(context.Context, extractor.Input) (*extractor.Document, error) {
		return &extractor.Document{Blocks: []extractor.Block{{Table: &extractor.Table{Rows: [][]string{{"标准问", "相似问", "答案"}, {"When?", "What time?", "Monday"}}}}}}, nil
	})
	for _, name := range []string{"q.csv", "q.xlsx"} {
		doc, err := (faqparser.Parser{Spreadsheet: sheet}).Parse(context.Background(), extractor.Input{Filename: name, Reader: strings.NewReader(csv)})
		require.NoError(t, err)
		require.Equal(t, []string{"What time?"}, doc.Blocks[0].FAQ.SimilarQuestions)
		require.Equal(t, []string{"Monday"}, doc.Blocks[0].FAQ.Answers)
	}
}

func TestGeneratedContentBoundaries(t *testing.T) {
	ctx := context.Background()
	q, review, err := faq.Combine(ctx, store.Scope{}, faq.Hooks{}, []extractor.FAQ{
		{StandardQuestion: "Open?", NegativeQuestions: []string{"Hours?"}, Answers: []string{"Mon"}},
		{StandardQuestion: "Hours?", SimilarQuestions: []string{"Open?"}, Answers: []string{"Mon"}},
	})
	require.NoError(t, err)
	require.True(t, review)
	require.Equal(t, []string{"Hours?"}, q.SimilarQuestions)
	require.Empty(t, q.NegativeQuestions)
	require.Equal(t, []string{"Mon"}, q.Answers)
	require.Equal(t, "here [[kept]] `[[code]]`", wiki.CleanLinks("[[gone|here]] [[kept]] `[[code]]`", map[string]bool{"kept": true}))
	queue := new(taskQueue)
	scope := store.Scope{TenantID: 11, KnowledgeID: 21}
	db := &generationStore{}
	db.scope = scope
	db.base.Scope = scope
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue),
		knowledge.WithSourceHandler("text", text.Handler{
			Save: func(context.Context, store.Scope, source.FileInfo, io.Reader) (string, string, error) {
				return "db://1", "", nil
			},
			Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "md", nil },
		}), knowledge.WithParser("md", reader.Parser{Reader: markdown.New()}),
		knowledge.WithOriginalOpener(func(context.Context, store.Scope, string) (extractor.Input, error) {
			t.Fatal("opened forged item")
			return extractor.Input{}, nil
		}))
	_, err = kb.Add(ctx, scope, "text", text.Input{Title: "x", Content: "example", Metadata: store.Metadata{"generation_key": "index"}})
	require.NoError(t, err)
	require.ErrorContains(t, kb.HandleTask(ctx, queue.tasks[0]), "reserved knowledge field")
	require.Empty(t, db.items)
}

func TestMaintenanceWithoutGeneration(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 11, KnowledgeID: 21}
	db := &generationStore{}
	db.base.Scope = scope
	db.items = []*store.Item{{ID: 1, Scope: scope, ProcessStatus: store.ProcessStatusReady, Metadata: store.Metadata{"wiki_slug": "guide", "wiki_links": []string{"missing"}}}}
	var issues []knowledge.Issue
	kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithAuditReporter(func(_ context.Context, _ store.Scope, got []knowledge.Issue) error {
		issues = got
		return nil
	}))
	task := worker.Task{Type: worker.Maintain, Scope: scope}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Zero(t, db.itemLists)
	db.base.Processing = map[string]any{"audit": true}
	require.NoError(t, kb.HandleTask(ctx, task))
	require.Equal(t, 1, db.itemLists)
	require.Contains(t, issues, knowledge.Issue{Type: "broken_link", ItemID: 1, Target: "missing"})
	require.Contains(t, issues, knowledge.Issue{Type: "orphan", ItemID: 1, Target: "guide"})
}

func TestGenerationBatch(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 11, KnowledgeID: 21}
	for _, batch := range []bool{false, true} {
		t.Run(fmt.Sprintf("batch=%t", batch), func(t *testing.T) {
			db, queue := &generationStore{}, &taskQueue{}
			db.scope, db.base.Scope = scope, scope
			db.base.MetadataSchema = knowledge.GenerationSchema()
			db.base.Processing = map[string]any{"faq": true, "wiki": true, "batch": batch}
			save := func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
				body, err := io.ReadAll(r)
				return string(body), "", err
			}
			kb := knowledge.New(knowledge.WithKnowStore(db), knowledge.WithWorker(queue),
				knowledge.WithSourceHandler("auto", auto.Handler{Save: save, Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "md", nil }}),
				knowledge.WithParser("md", reader.Parser{Reader: markdown.New(reader.WithChunk(false))}),
				knowledge.WithParser("faq", faqparser.Parser{}),
				knowledge.WithOriginalOpener(func(_ context.Context, _ store.Scope, uri string) (extractor.Input, error) {
					return extractor.Input{Reader: strings.NewReader(uri)}, nil
				}),
				knowledge.WithMaintenanceLock(func(ctx context.Context, _ store.Scope, fn func(context.Context) error) error { return fn(ctx) }),
				knowledge.WithFAQGeneration(faq.Config{Parser: "faq", Save: save, Hooks: faq.Hooks{Generate: func(_ context.Context, _ store.Scope, b string) ([]extractor.FAQ, error) {
					return []extractor.FAQ{{StandardQuestion: "When?", Answers: []string{b}}}, nil
				}}}),
				knowledge.WithWikiGeneration(wiki.Config{Parser: "md", Save: save, Hooks: wiki.Hooks{Extract: func(_ context.Context, _ store.Scope, b string) (wiki.Extraction, error) {
					return wiki.Extraction{Topics: []wiki.Topic{{Type: "concept", Title: "Hours", Facts: []string{b}}}}, nil
				}}}))
			add := func(values ...string) {
				_, err := kb.Add(ctx, scope, "auto", auto.Input{Values: values})
				require.NoError(t, err)
				require.NoError(t, kb.HandleTask(ctx, queue.tasks[len(queue.tasks)-1]))
			}
			if batch {
				add("Mon")
				add("Tue")
				require.Zero(t, db.itemLists)
				require.Zero(t, db.chunkLists)
				require.NoError(t, kb.HandleTask(ctx, worker.Task{Type: worker.Maintain, Scope: scope}))
			} else {
				add("Mon", "Tue")
			}
			require.Equal(t, 1, db.itemLists)
			require.Equal(t, 2, db.chunkLists)
			require.Len(t, db.items, 5)
			require.Len(t, db.items[2].Metadata["wiki_sources"], 2)
			require.Len(t, db.items[3].Metadata["faq_sources"], 2)
		})
	}
}
