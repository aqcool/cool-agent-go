package contextual

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader/markdown"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

type fakeReader struct {
	reader.Reader
	docs []*document.Document
	err  error
}

func (f *fakeReader) ReadFromReader(string, io.Reader) ([]*document.Document, error) {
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

func TestParserChangesOnlyEmbeddingText(t *testing.T) {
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
	src := newTestParser(t, &fakeReader{docs: original}, generator, "parent document")

	got, err := src.prepare(context.Background(), extractor.Input{})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if len(got) != len(original) {
		t.Fatalf("document count = %d, want %d", len(got), len(original))
	}
	for i := range original {
		want := original[i]
		actual := got[i]
		if actual == want {
			t.Errorf("document %d was not cloned", i)
		}
		if actual.ID != want.ID || actual.Name != want.Name || actual.Content != want.Content {
			t.Errorf("document %d identity or content changed", i)
		}
		if !reflect.DeepEqual(actual.Metadata, want.Metadata) {
			t.Errorf("document %d metadata changed: got %v want %v", i, actual.Metadata, want.Metadata)
		}
		wantEmbedding := contextualEmbeddingText("Context for "+want.Content, embeddingText(want))
		if actual.EmbeddingText != wantEmbedding {
			t.Errorf("document %d EmbeddingText = %q, want %q", i, actual.EmbeddingText, wantEmbedding)
		}
	}
	if original[0].EmbeddingText != "" || original[1].EmbeddingText != "specialized embedding text" {
		t.Fatal("source mutated documents owned by its delegate")
	}
	if generator.callCount() != len(original) {
		t.Fatalf("generator calls = %d, want %d", generator.callCount(), len(original))
	}
}

func TestParserCacheHitSkipsGenerator(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "contexts.json")
	docs := testDocuments()[:1]
	firstGenerator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "cached context", nil
	}}
	first := newTestParserAtPath(t, &fakeReader{docs: docs}, firstGenerator, "parent", cachePath)
	if _, err := first.prepare(context.Background(), extractor.Input{}); err != nil {
		t.Fatalf("populate cache: %v", err)
	}

	secondGenerator := &fakeGenerator{generate: func(
		context.Context,
		string,
		string,
	) (string, error) {
		return "", errors.New("generator must not run on a cache hit")
	}}
	second := newTestParserAtPath(t, &fakeReader{docs: docs}, secondGenerator, "parent", cachePath)
	second.maxPromptBytes = 1
	got, err := second.prepare(context.Background(), extractor.Input{})
	if err != nil {
		t.Fatalf("read cached documents: %v", err)
	}
	if secondGenerator.callCount() != 0 {
		t.Fatalf("generator calls = %d, want 0", secondGenerator.callCount())
	}
	if !strings.Contains(got[0].EmbeddingText, "cached context") {
		t.Fatalf("EmbeddingText = %q, want cached context", got[0].EmbeddingText)
	}
}

func TestParserRejectsCumulativePromptCostBeforeGeneration(t *testing.T) {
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
	src := newTestParserWithMaxPromptBytes(
		t,
		&fakeReader{docs: docs},
		generator,
		"parent",
		limit,
	)

	_, err := src.prepare(context.Background(), extractor.Input{})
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

func TestParserUsesConfiguredPromptBudget(t *testing.T) {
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
	src := newTestParserWithMaxPromptBytes(
		t,
		&fakeReader{docs: docs},
		generator,
		"parent",
		limit,
	)

	if _, err := src.prepare(context.Background(), extractor.Input{}); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if generator.callCount() != len(docs) {
		t.Fatalf("generator calls = %d, want %d", generator.callCount(), len(docs))
	}
}

func TestParserUsesDefaultPromptBudget(t *testing.T) {
	src := newTestParser(
		t,
		&fakeReader{},
		&fakeGenerator{generate: func(context.Context, string, string) (string, error) {
			return "context", nil
		}},
		"parent",
	)
	if src.maxPromptBytes != DefaultMaxPromptBytes {
		t.Fatalf("maxPromptBytes = %d, want %d", src.maxPromptBytes, DefaultMaxPromptBytes)
	}
}

func TestParserFailsClosed(t *testing.T) {
	tests := []struct {
		name     string
		delegate *fakeReader
		generate func(context.Context, string, string) (string, error)
		wantErr  string
	}{
		{
			name:     "delegate error",
			delegate: &fakeReader{err: errors.New("read failed")},
			generate: func(context.Context, string, string) (string, error) { return "unused", nil },
			wantErr:  "read failed",
		},
		{
			name:     "nil document",
			delegate: &fakeReader{docs: []*document.Document{nil}},
			generate: func(context.Context, string, string) (string, error) { return "unused", nil },
			wantErr:  "nil document",
		},
		{
			name:     "generator error",
			delegate: &fakeReader{docs: testDocuments()[:1]},
			generate: func(context.Context, string, string) (string, error) {
				return "", errors.New("provider unavailable")
			},
			wantErr: "provider unavailable",
		},
		{
			name:     "empty context",
			delegate: &fakeReader{docs: testDocuments()[:1]},
			generate: func(context.Context, string, string) (string, error) { return "  ", nil },
			wantErr:  "empty context",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := newTestParser(t, tt.delegate, &fakeGenerator{generate: tt.generate}, "parent")
			if _, err := src.prepare(context.Background(), extractor.Input{}); err == nil ||
				!strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("parse error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestParserHonorsCancellation(t *testing.T) {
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
	src := newTestParser(t, &fakeReader{docs: testDocuments()[:1]}, generator, "parent")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := src.prepare(ctx, extractor.Input{})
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

func TestParserReusesContextForDuplicateChunks(t *testing.T) {
	docs := []*document.Document{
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
	src := newTestParser(t, &fakeReader{docs: docs}, generator, "parent")
	got, err := src.prepare(context.Background(), extractor.Input{})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if generator.callCount() != 1 {
		t.Fatalf("generator calls = %d, want 1", generator.callCount())
	}
	for i, doc := range got {
		if !strings.Contains(doc.EmbeddingText, "shared context") {
			t.Errorf("document %d is missing shared context", i)
		}
	}
}

func TestParserWrapsPublicFileParser(t *testing.T) {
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
	src, err := newContextualParser(
		markdown.New(reader.WithChunkSize(60), reader.WithChunkOverlap(10)),
		content,
		generator,
		"test-model",
		cache,
		0,
	)
	if err != nil {
		t.Fatalf("new parser: %v", err)
	}
	layout, err := src.Parse(context.Background(), extractor.Input{Filename: path, Reader: strings.NewReader(content)})
	if err != nil {
		t.Fatal(err)
	}
	docs := layout.Blocks
	if len(docs) == 0 {
		t.Fatal("parser returned no chunks")
	}
	for i, doc := range docs {
		if strings.Contains(doc.Text, "Context:\n") {
			t.Errorf("document %d content was rewritten: %q", i, doc.Text)
		}
		if !strings.HasPrefix(doc.EmbeddingText, "Context:\n") {
			t.Errorf("document %d embedding text is not contextual: %q", i, doc.EmbeddingText)
		}
	}
}

func TestNewContextualParserValidatesRequiredInputs(t *testing.T) {
	cache, err := openContextCache(filepath.Join(t.TempDir(), "contexts.json"))
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	generator := &fakeGenerator{generate: func(context.Context, string, string) (string, error) {
		return "context", nil
	}}
	tests := []struct {
		name           string
		delegate       reader.Reader
		parent         string
		generator      contextGenerator
		identity       string
		cache          *contextCache
		maxPromptBytes int64
	}{
		{"delegate", nil, "parent", generator, "model", cache, 0},
		{"parent", &fakeReader{}, " ", generator, "model", cache, 0},
		{"generator", &fakeReader{}, "parent", nil, "model", cache, 0},
		{"generation identity", &fakeReader{}, "parent", generator, " ", cache, 0},
		{"cache", &fakeReader{}, "parent", generator, "model", nil, 0},
		{"maximum prompt bytes", &fakeReader{}, "parent", generator, "model", cache, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := newContextualParser(
				tt.delegate,
				tt.parent,
				tt.generator,
				tt.identity,
				tt.cache,
				tt.maxPromptBytes,
			); err == nil {
				t.Fatal("newContextualParser unexpectedly succeeded")
			}
		})
	}
}

func newTestParser(
	t *testing.T,
	delegate reader.Reader,
	generator contextGenerator,
	parent string,
) *contextualParser {
	t.Helper()
	return newTestParserAtPath(
		t,
		delegate,
		generator,
		parent,
		filepath.Join(t.TempDir(), "contexts.json"),
	)
}

func newTestParserWithMaxPromptBytes(
	t *testing.T,
	delegate reader.Reader,
	generator contextGenerator,
	parent string,
	maxPromptBytes int64,
) *contextualParser {
	t.Helper()
	return newTestParserAtPathWithMaxPromptBytes(
		t,
		delegate,
		generator,
		parent,
		filepath.Join(t.TempDir(), "contexts.json"),
		maxPromptBytes,
	)
}

func newTestParserAtPath(
	t *testing.T,
	delegate reader.Reader,
	generator contextGenerator,
	parent string,
	cachePath string,
) *contextualParser {
	t.Helper()
	return newTestParserAtPathWithMaxPromptBytes(
		t,
		delegate,
		generator,
		parent,
		cachePath,
		0,
	)
}

func newTestParserAtPathWithMaxPromptBytes(
	t *testing.T,
	delegate reader.Reader,
	generator contextGenerator,
	parent string,
	cachePath string,
	maxPromptBytes int64,
) *contextualParser {
	t.Helper()
	cache, err := openContextCache(cachePath)
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	src, err := newContextualParser(
		delegate,
		parent,
		generator,
		"test-model",
		cache,
		maxPromptBytes,
	)
	if err != nil {
		t.Fatalf("new parser: %v", err)
	}
	return src
}

func testDocuments() []*document.Document {
	return []*document.Document{
		testDocument("first chunk", 0),
		{
			ID:            "doc-1",
			Name:          "second",
			Content:       "second chunk",
			EmbeddingText: "specialized embedding text",
			Metadata: map[string]any{
				source.MetaURI:        "file:///second.md",
				source.MetaChunkIndex: 1,
				"custom":              "value-1",
			},
		},
	}
}

func testDocument(content string, index int) *document.Document {
	return &document.Document{
		ID:      fmt.Sprintf("doc-%d", index),
		Name:    fmt.Sprintf("chunk-%d", index),
		Content: content,
		Metadata: map[string]any{
			source.MetaURI:        fmt.Sprintf("file:///document-%d.md", index),
			source.MetaChunkIndex: index,
			"custom":              fmt.Sprintf("value-%d", index),
		},
	}
}
