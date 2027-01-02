package contextual

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

type fakeChunker struct {
	docs []store.ChunkSpec
	err  error
}

func (f *fakeChunker) Chunk(context.Context, *extractor.Document) ([]store.ChunkSpec, error) {
	return f.docs, f.err
}

type fakeGenerator struct {
	generate func(context.Context, string, string) (string, error)

	mu    sync.Mutex
	calls int
}

func (g *fakeGenerator) Generate(
	ctx context.Context,
	parentText string,
	chunkText string,
) (string, error) {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
	return g.generate(ctx, parentText, chunkText)
}

func (g *fakeGenerator) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func TestChunkerChangesOnlyEmbeddingText(t *testing.T) {
	original := testDocuments()

	generator := &fakeGenerator{generate: func(
		_ context.Context,
		parentText string,
		chunkText string,
	) (string, error) {
		if parentText != "parent document" {
			t.Fatalf("parent = %q, want parent document", parentText)
		}
		return "Context for " + chunkText, nil
	}}
	src := newTestChunker(t, &fakeChunker{docs: original}, generator, "parent document")

	got, err := src.Chunk(context.Background(), &extractor.Document{})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if len(got) != len(original) {
		t.Fatalf("document count = %d, want %d", len(got), len(original))
	}
	for i := range original {
		want := original[i]
		actual := got[i]
		if actual.Index != want.Index || actual.Content != want.Content || !reflect.DeepEqual(actual.Locations, want.Locations) {
			t.Errorf("chunk %d changed", i)
		}
		metadata := maps.Clone(actual.Metadata)
		delete(metadata, source.MetaEmbeddingText)
		originalMetadata := maps.Clone(want.Metadata)
		delete(originalMetadata, source.MetaEmbeddingText)
		if !reflect.DeepEqual(metadata, originalMetadata) {
			t.Errorf("chunk %d metadata changed", i)
		}
		wantEmbedding := contextualEmbeddingText("Context for "+want.Content, embeddingText(want))
		if actual.Metadata[source.MetaEmbeddingText] != wantEmbedding {
			t.Errorf("document %d EmbeddingText = %q, want %q", i, actual.Metadata[source.MetaEmbeddingText], wantEmbedding)
		}
	}
	if original[0].Metadata[source.MetaEmbeddingText] != nil || original[1].Metadata[source.MetaEmbeddingText] != "specialized embedding text" {
		t.Fatal("source mutated documents owned by its delegate")
	}
	if generator.callCount() != len(original) {
		t.Fatalf("generator calls = %d, want %d", generator.callCount(), len(original))
	}
}

func TestChunkerCacheHitSkipsGenerator(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "contexts.json")
	docs := testDocuments()[:1]
	firstGenerator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "cached context", nil
	}}
	first := newTestChunkerAtPath(t, &fakeChunker{docs: docs}, firstGenerator, "parent", cachePath)
	if _, err := first.Chunk(context.Background(), &extractor.Document{}); err != nil {
		t.Fatalf("populate cache: %v", err)
	}

	secondGenerator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "", errors.New("generator must not run on a cache hit")
	}}
	second := newTestChunkerAtPath(t, &fakeChunker{docs: docs}, secondGenerator, "parent", cachePath)
	second.maxPromptBytes = 1
	got, err := second.Chunk(context.Background(), &extractor.Document{})
	if err != nil {
		t.Fatalf("read cached documents: %v", err)
	}
	if secondGenerator.callCount() != 0 {
		t.Fatalf("generator calls = %d, want 0", secondGenerator.callCount())
	}
	if !strings.Contains(embeddingText(got[0]), "cached context") {
		t.Fatalf("EmbeddingText = %q, want cached context", embeddingText(got[0]))
	}
}

func TestChunkerRejectsCumulativePromptCostBeforeGeneration(t *testing.T) {
	generator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "must not be generated", nil
	}}
	docs := append(testDocuments(), testDocument("third chunk", 2))
	limit := contextRequestBytes("parent", docs[0].Content)
	requiredPromptBytes := int64(0)
	for _, doc := range docs {
		requiredPromptBytes += contextRequestBytes("parent", doc.Content)
	}
	src := newTestChunkerWithMaxPromptBytes(
		t,
		&fakeChunker{docs: docs},
		generator,
		"parent",
		limit,
	)

	_, err := src.Chunk(context.Background(), &extractor.Document{})
	if err == nil {
		t.Fatal("parse unexpectedly succeeded")
	}
	for _, want := range []string{
		fmt.Sprintf("requires %d prompt bytes", requiredPromptBytes),
		"6-byte parent",
		"3 unique cache misses",
		fmt.Sprintf("%d-byte limit", limit),
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("parse error = %v, want containing %q", err, want)
		}
	}
	if generator.callCount() != 0 {
		t.Fatalf("generator calls = %d, want 0", generator.callCount())
	}
	if len(src.cache.contexts) != 0 {
		t.Fatalf("cache entries = %d, want 0", len(src.cache.contexts))
	}
}

func TestChunkerUsesConfiguredPromptBudget(t *testing.T) {
	docs := testDocuments()
	generator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "generated context", nil
	}}
	limit := contextRequestBytes("parent", docs[0].Content) +
		contextRequestBytes("parent", docs[1].Content)
	src := newTestChunkerWithMaxPromptBytes(
		t,
		&fakeChunker{docs: docs},
		generator,
		"parent",
		limit,
	)

	if _, err := src.Chunk(context.Background(), &extractor.Document{}); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if generator.callCount() != len(docs) {
		t.Fatalf("generator calls = %d, want %d", generator.callCount(), len(docs))
	}
}

func TestChunkerUsesDefaultPromptBudget(t *testing.T) {
	src := newTestChunker(
		t,
		&fakeChunker{},
		&fakeGenerator{generate: func(context.Context, string, string) (string, error) {
			return "context", nil
		}},
		"parent",
	)
	if src.maxPromptBytes != DefaultMaxPromptBytes {
		t.Fatalf("maxPromptBytes = %d, want %d", src.maxPromptBytes, DefaultMaxPromptBytes)
	}
}

func TestChunkerFailsClosed(t *testing.T) {
	tests := []struct {
		name     string
		delegate *fakeChunker
		generate func(context.Context, string, string) (string, error)
		wantErr  string
	}{
		{
			name:     "delegate error",
			delegate: &fakeChunker{err: errors.New("read failed")},
			generate: func(context.Context, string, string) (string, error) { return "unused", nil },
			wantErr:  "read failed",
		},
		{
			name:     "generator error",
			delegate: &fakeChunker{docs: testDocuments()[:1]},
			generate: func(context.Context, string, string) (string, error) {
				return "", errors.New("provider unavailable")
			},
			wantErr: "provider unavailable",
		},
		{
			name:     "empty context",
			delegate: &fakeChunker{docs: testDocuments()[:1]},
			generate: func(context.Context, string, string) (string, error) { return "  ", nil },
			wantErr:  "empty context",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := newTestChunker(t, tt.delegate, &fakeGenerator{generate: tt.generate}, "parent")
			if _, err := src.Chunk(context.Background(), &extractor.Document{}); err == nil ||
				!strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("parse error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestChunkerHonorsCancellation(t *testing.T) {
	started := make(chan struct{})
	generator := &fakeGenerator{generate: func(
		ctx context.Context,
		_ string,
		_ string,
	) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}}
	src := newTestChunker(t, &fakeChunker{docs: testDocuments()[:1]}, generator, "parent")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := src.Chunk(ctx, &extractor.Document{})
		done <- err
	}()
	<-started
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("parse error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("parse did not stop after cancellation")
	}
}

func TestChunkerReusesContextForDuplicateChunks(t *testing.T) {
	docs := []store.ChunkSpec{
		testDocument("duplicate chunk", 0),
		testDocument("duplicate chunk", 1),
	}
	docs[1].Metadata[source.MetaChunkIndex] = 0
	generator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "shared context", nil
	}}
	src := newTestChunker(t, &fakeChunker{docs: docs}, generator, "parent")
	got, err := src.Chunk(context.Background(), &extractor.Document{})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if generator.callCount() != 1 {
		t.Fatalf("generator calls = %d, want 1", generator.callCount())
	}
	for i, doc := range got {
		if !strings.Contains(embeddingText(doc), "shared context") {
			t.Errorf("document %d is missing shared context", i)
		}
	}
}

func TestChunkerWithCoolDoc(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "parent.md")
	content := "# Retrieval\n\nA parent document gives meaning to each smaller chunk. " +
		"The original chunk should still be returned to the Agent."
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write parent: %v", err)
	}
	generator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "This chunk belongs to a contextual retrieval document.", nil
	}}
	cache, err := openContextCache(filepath.Join(directory, "contexts.json"))
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	src, err := newContextualChunker(
		chunking.Auto{Size: 60, Overlap: 10},
		content,
		generator,
		"test-model",
		cache,
		0,
	)
	if err != nil {
		t.Fatalf("new chunker: %v", err)
	}
	layout, err := cooldoc.New().Parse(context.Background(), extractor.Input{Filename: path, Reader: strings.NewReader(content)})
	if err != nil {
		t.Fatal(err)
	}
	docs, err := src.Chunk(context.Background(), layout)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) == 0 {
		t.Fatal("chunker returned no chunks")
	}
	for i, doc := range docs {
		if strings.Contains(doc.Content, "Context:\n") {
			t.Errorf("document %d content was rewritten: %q", i, doc.Content)
		}
		if !strings.HasPrefix(embeddingText(doc), "Context:\n") {
			t.Errorf("document %d embedding text is not contextual: %q", i, embeddingText(doc))
		}
	}
}

func TestNewContextualChunkerValidatesRequiredInputs(t *testing.T) {
	cache, err := openContextCache(filepath.Join(t.TempDir(), "contexts.json"))
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	generator := &fakeGenerator{generate: func(context.Context, string, string) (string, error) {
		return "context", nil
	}}
	tests := []struct {
		name           string
		delegate       chunking.Strategy
		parent         string
		generator      contextGenerator
		identity       string
		cache          *contextCache
		maxPromptBytes int64
	}{
		{"delegate", nil, "parent", generator, "model", cache, 0},
		{"parent", &fakeChunker{}, " ", generator, "model", cache, 0},
		{"generator", &fakeChunker{}, "parent", nil, "model", cache, 0},
		{"generation identity", &fakeChunker{}, "parent", generator, " ", cache, 0},
		{"cache", &fakeChunker{}, "parent", generator, "model", nil, 0},
		{"maximum prompt bytes", &fakeChunker{}, "parent", generator, "model", cache, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := newContextualChunker(
				tt.delegate,
				tt.parent,
				tt.generator,
				tt.identity,
				tt.cache,
				tt.maxPromptBytes,
			); err == nil {
				t.Fatal("newContextualChunker unexpectedly succeeded")
			}
		})
	}
}

func newTestChunker(
	t *testing.T,
	delegate chunking.Strategy,
	generator contextGenerator,
	parent string,
) *contextualChunker {
	t.Helper()
	return newTestChunkerAtPath(
		t,
		delegate,
		generator,
		parent,
		filepath.Join(t.TempDir(), "contexts.json"),
	)
}

func newTestChunkerWithMaxPromptBytes(
	t *testing.T,
	delegate chunking.Strategy,
	generator contextGenerator,
	parent string,
	maxPromptBytes int64,
) *contextualChunker {
	t.Helper()
	return newTestChunkerAtPathWithMaxPromptBytes(
		t,
		delegate,
		generator,
		parent,
		filepath.Join(t.TempDir(), "contexts.json"),
		maxPromptBytes,
	)
}

func newTestChunkerAtPath(
	t *testing.T,
	delegate chunking.Strategy,
	generator contextGenerator,
	parent string,
	cachePath string,
) *contextualChunker {
	t.Helper()
	return newTestChunkerAtPathWithMaxPromptBytes(
		t,
		delegate,
		generator,
		parent,
		cachePath,
		0,
	)
}

func newTestChunkerAtPathWithMaxPromptBytes(
	t *testing.T,
	delegate chunking.Strategy,
	generator contextGenerator,
	parent string,
	cachePath string,
	maxPromptBytes int64,
) *contextualChunker {
	t.Helper()
	cache, err := openContextCache(cachePath)
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	src, err := newContextualChunker(
		delegate,
		parent,
		generator,
		"test-model",
		cache,
		maxPromptBytes,
	)
	if err != nil {
		t.Fatalf("new chunker: %v", err)
	}
	return src
}

func testDocuments() []store.ChunkSpec {
	return []store.ChunkSpec{
		testDocument("first chunk", 0),
		{
			Index:   1,
			Content: "second chunk",

			Metadata: map[string]any{
				source.MetaEmbeddingText: "specialized embedding text",
				source.MetaURI:           "file:///second.md",
				source.MetaChunkIndex:    1,
				"custom":                 "value-1",
			},
		},
	}
}

func testDocument(content string, index int) store.ChunkSpec {
	return store.ChunkSpec{
		Index:   index,
		Content: content,
		Metadata: map[string]any{
			source.MetaURI:        fmt.Sprintf("file:///document-%d.md", index),
			source.MetaChunkIndex: index,
			"custom":              fmt.Sprintf("value-%d", index),
		},
	}
}
