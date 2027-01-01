package knowledge_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

type dispatchStore struct {
	store.Store
	scope store.Scope
}

func (s dispatchStore) GetKnowledge(_ context.Context, scope store.Scope) (*store.Knowledge, error) {
	if scope != s.scope {
		return nil, store.ErrNotFound
	}
	return &store.Knowledge{Scope: scope}, nil
}

type dispatchParser struct {
	extractor.Parser
	formats []string
}

func (p *dispatchParser) SupportedFormats() []string { return p.formats }

func TestListParsers(t *testing.T) {
	p := &dispatchParser{formats: []string{".pdf"}}
	kb := knowledge.New(knowledge.WithParser("pdf", p),
		knowledge.WithParsers([]knowledge.ParserBinding{{Key: "auto", Parser: &dispatchParser{}}}))
	got, err := kb.ListParsers()
	require.NoError(t, err)
	require.Equal(t, []knowledge.ParserInfo{{Key: "auto"}, {Key: "pdf", Formats: []string{".pdf"}}}, got)
	got[0].Key, got[1].Formats[0] = "changed", ".other"
	again, err := kb.ListParsers()
	require.NoError(t, err)
	require.Equal(t, "auto", again[0].Key)
	require.Equal(t, []string{".pdf"}, again[1].Formats)

	empty, err := knowledge.New().ListParsers()
	require.NoError(t, err)
	require.Empty(t, empty)
	invalid, err := knowledge.New(knowledge.WithParser("pdf", p), knowledge.WithParser("pdf", p)).ListParsers()
	require.ErrorContains(t, err, "duplicate parser")
	require.Nil(t, invalid)
}

type readFunc[T any] func(context.Context, store.Scope, T, func(source.Material) error) error

func (f readFunc[T]) Read(ctx context.Context, scope store.Scope, in T, yield func(source.Material) error) error {
	return f(ctx, scope, in, yield)
}

func TestDispatchSource(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{TenantID: 3, KnowledgeID: 5}
	body, attachment := &dispatchParser{}, &dispatchParser{}
	type folder struct{ ID int }
	read := readFunc[folder](func(got context.Context, s store.Scope, in folder, yield func(source.Material) error) error {
		require.Equal(t, ctx, got)
		require.Equal(t, scope, s)
		require.Equal(t, 42, in.ID)
		for _, key := range []string{"markdown", "ocr"} {
			item := store.NewItem{ItemSpec: store.ItemSpec{URI: "s3://bucket/" + key}}
			if err := yield(source.Material{Item: item, Parser: key}); err != nil {
				return err
			}
		}
		return nil
	})
	scan := readFunc[store.NewItem](func(_ context.Context, _ store.Scope, item store.NewItem, yield func(source.Material) error) error {
		return yield(source.Material{Item: item, Parser: "ocr"})
	})
	handlers := []knowledge.SourceBinding{
		knowledge.BindSource("feishu", read),
		knowledge.BindSource("upload", scan),
	}
	bindings := []knowledge.ParserBinding{
		{Key: "markdown", Parser: body},
		{Key: "ocr", Parser: attachment},
	}
	opts := []knowledge.Option{
		knowledge.WithSourceHandlers(handlers),
		knowledge.WithParsers(bindings),
		knowledge.WithKnowStore(dispatchStore{scope: scope}),
	}
	clear(handlers)
	clear(bindings)
	kb := knowledge.New(opts...)
	parsers := map[string]*dispatchParser{"markdown": body, "ocr": attachment}
	var uris []string
	consume := func(m source.Material, p extractor.Parser) error {
		uris = append(uris, m.Item.URI)
		require.Same(t, parsers[m.Parser], p)
		return nil
	}
	upload := store.NewItem{ItemSpec: store.ItemSpec{URI: "s3://bucket/scan.pdf"}}
	require.ErrorContains(t, kb.DispatchSource(ctx, scope, "upload", folder{42}, consume), "invalid input")
	require.NoError(t, kb.DispatchSource(ctx, scope, "feishu", folder{42}, consume))
	require.NoError(t, kb.DispatchSource(ctx, scope, "upload", upload, consume))
	require.Equal(t, []string{"s3://bucket/markdown", "s3://bucket/ocr", upload.URI}, uris)
}

func TestDispatchSourceIsolation(t *testing.T) {
	scope := store.Scope{KnowledgeID: 1}
	var instances []*knowledge.BuiltinKnowledge
	parsers := []*dispatchParser{{}, {}}
	for i, p := range parsers {
		prefix := fmt.Sprint(i)
		read := readFunc[string](func(_ context.Context, _ store.Scope, input string, yield func(source.Material) error) error {
			return yield(source.Material{Parser: "same", Item: store.NewItem{ItemSpec: store.ItemSpec{Title: prefix + input}}})
		})
		instances = append(instances, knowledge.New(knowledge.WithKnowStore(dispatchStore{scope: scope}),
			knowledge.WithSourceHandler("same", read), knowledge.WithParser("same", p)))
	}
	for i := 0; i < 8; i++ {
		index, input := i%2, fmt.Sprint(i)
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			var title string
			err := instances[index].DispatchSource(context.Background(), scope, "same", input,
				func(m source.Material, p extractor.Parser) error {
					require.Same(t, parsers[index], p)
					title = m.Item.Title
					return nil
				})
			require.NoError(t, err)
			require.Equal(t, fmt.Sprint(index)+input, title)
		})
	}
}

func TestDispatchSourceRejectsBeforeReading(t *testing.T) {
	scope := store.Scope{KnowledgeID: 7}
	reader := readFunc[*int](func(context.Context, store.Scope, *int, func(source.Material) error) error {
		t.Fatal("unexpected source read")
		return nil
	})
	handler := knowledge.WithSourceHandler("custom", reader)
	parser := knowledge.WithParser("text", &dispatchParser{})
	binding := knowledge.BindSource("custom", reader)
	textParser := knowledge.ParserBinding{Key: "text", Parser: &dispatchParser{}}
	db := knowledge.WithKnowStore(dispatchStore{scope: scope})
	consume := func(source.Material, extractor.Parser) error { return nil }
	for _, tc := range []struct {
		want string
		opts []knowledge.Option
	}{
		{"duplicate source handler", []knowledge.Option{handler, handler, parser, db}},
		{"duplicate parser", []knowledge.Option{handler, parser, parser, db}},
		{"duplicate source handler", []knowledge.Option{
			knowledge.WithSourceHandlers([]knowledge.SourceBinding{binding, binding}), parser, db,
		}},
		{"duplicate parser", []knowledge.Option{
			handler, knowledge.WithParsers([]knowledge.ParserBinding{textParser, textParser}), db,
		}},
		{"empty source handler", []knowledge.Option{knowledge.WithSourceHandler(" ", reader), handler, parser, db}},
		{"empty parser", []knowledge.Option{knowledge.WithParser("", &dispatchParser{}), handler, parser, db}},
		{"nil source handler", []knowledge.Option{knowledge.WithSourceHandler("custom", readFunc[*int](nil)), parser, db}},
		{"nil parser", []knowledge.Option{handler, knowledge.WithParser("text", (*dispatchParser)(nil)), db}},
		{"no parsers", []knowledge.Option{handler, db}},
		{"knowledge store not configured", []knowledge.Option{handler, parser}},
	} {
		t.Run(tc.want, func(t *testing.T) {
			err := knowledge.New(tc.opts...).DispatchSource(context.Background(), scope, "custom", new(int), consume)
			require.ErrorContains(t, err, tc.want)
		})
	}

	kb := knowledge.New(handler, parser, db, knowledge.WithSourceHandlers(nil), knowledge.WithParsers(nil))
	ctx := context.Background()
	require.ErrorContains(t, kb.DispatchSource(ctx, scope, "unknown", new(int), consume), "unknown source")
	for _, input := range []any{"wrong", nil, (*int)(nil)} {
		require.ErrorContains(t, kb.DispatchSource(ctx, scope, "custom", input, consume), "invalid input")
	}
	require.ErrorContains(t, kb.DispatchSource(ctx, scope, "custom", new(int), nil), "nil source callback")
	require.ErrorIs(t, kb.DispatchSource(ctx, store.Scope{}, "custom", new(int), consume), store.ErrInvalid)
	other := store.Scope{TenantID: 1, KnowledgeID: 7}
	require.ErrorIs(t, kb.DispatchSource(ctx, other, "custom", new(int), consume), store.ErrNotFound)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, kb.DispatchSource(canceled, scope, "custom", new(int), consume), context.Canceled)
}

func TestDispatchSourceStopsOnError(t *testing.T) {
	scope := store.Scope{KnowledgeID: 7}
	readErr := errors.New("read failed")
	read := readFunc[string](func(_ context.Context, _ store.Scope, key string, yield func(source.Material) error) error {
		if err := yield(source.Material{Parser: key}); err != nil {
			return err
		}
		if err := yield(source.Material{Parser: "text"}); err != nil {
			return err
		}
		return readErr
	})
	kb := knowledge.New(knowledge.WithKnowStore(dispatchStore{scope: scope}),
		knowledge.WithSourceHandler("custom", read), knowledge.WithParser("text", &dispatchParser{}))
	ctx := context.Background()
	consume := func(source.Material, extractor.Parser) error { return nil }
	require.ErrorIs(t, kb.DispatchSource(ctx, scope, "custom", "text", consume), readErr)
	for _, key := range []string{"", "missing"} {
		err := kb.DispatchSource(ctx, scope, "custom", key, func(source.Material, extractor.Parser) error {
			t.Fatal("unexpected parser fallback")
			return nil
		})
		require.ErrorContains(t, err, "unknown parser")
	}
	stop := errors.New("stop")
	for _, want := range []error{stop, context.Canceled} {
		child, cancel := context.WithCancel(ctx)
		calls := 0
		err := kb.DispatchSource(child, scope, "custom", "text", func(source.Material, extractor.Parser) error {
			calls++
			if want == context.Canceled {
				cancel()
				return nil
			}
			return stop
		})
		cancel()
		require.ErrorIs(t, err, want)
		require.Equal(t, 1, calls)
	}
}
