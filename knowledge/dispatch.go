package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

type sourceRead func(context.Context, store.Scope, func(source.Material) error) error

type sourceRegistry struct {
	handlers map[string]SourceBinding
	parsers  map[string]ParserBinding
	err      error
}

// New cannot return an error, so retain the first configuration error for dispatch.
func (r *sourceRegistry) accept(kind, key string, impl any, duplicate bool) bool {
	switch {
	case r.err != nil:
		return false
	case strings.TrimSpace(key) == "":
		r.err = fmt.Errorf("empty %s key", kind)
	case isNil(impl):
		r.err = fmt.Errorf("nil %s for %q", kind, key)
	case duplicate:
		r.err = fmt.Errorf("duplicate %s key %q", kind, key)
	}
	return r.err == nil
}

// SourceBinding pairs a source key with a typed handler. Create it with BindSource.
// The zero value is invalid.
type SourceBinding struct {
	key    string
	bind   func(any) (sourceRead, error)
	encode func(any) (string, error)
	decode func(string) (any, error)
}

// BindSource binds a caller-owned handler to an exact key for WithSourceHandlers.
// Handlers with different input types can share a slice without losing type checks.
// For Add, T must round-trip through JSON. Interface-valued numbers decode as json.Number.
// DispatchSource passes the original value directly, including any local resources.
func BindSource[T any](key string, handler source.Handler[T]) SourceBinding {
	if isNil(handler) {
		return SourceBinding{key: key}
	}
	bind := func(input any) (sourceRead, error) {
		typed, ok := input.(T)
		if !ok || isNil(input) {
			return nil, fmt.Errorf("invalid input type %T for source %q", input, key)
		}
		return func(ctx context.Context, scope store.Scope, yield func(source.Material) error) error {
			return handler.Read(ctx, scope, typed, yield)
		}, nil
	}
	decode := func(data string) (any, error) {
		var value T
		d := json.NewDecoder(strings.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&value); err != nil {
			return nil, fmt.Errorf("decode source %q: %w", key, err)
		}
		if isNil(value) || strings.TrimSpace(data) == "null" {
			return nil, fmt.Errorf("nil input for source %q", key)
		}
		return value, nil
	}
	encode := func(input any) (string, error) {
		if _, ok := input.(T); !ok || isNil(input) {
			return "", fmt.Errorf("invalid input type %T for source %q", input, key)
		}
		switch input.(type) {
		case io.Reader, fs.FS:
			return "", fmt.Errorf("process-local input for source %q", key)
		}
		data, err := json.Marshal(input)
		if err != nil {
			return "", fmt.Errorf("encode source %q: %w", key, err)
		}
		// JSON can encode a stream or filesystem field as {} but cannot restore it.
		encoded := string(data)
		if _, err := decode(encoded); err != nil {
			return "", err
		}
		return encoded, nil
	}
	return SourceBinding{key: key, bind: bind, encode: encode, decode: decode}
}

// WithSourceHandlers snapshots the bindings and registers them in order during New.
// Empty slices do nothing. Blank keys, duplicate keys across registrations and nil
// handlers cause DispatchSource to fail before reading.
func WithSourceHandlers(bindings []SourceBinding) Option {
	bindings = slices.Clone(bindings)
	return func(k *BuiltinKnowledge) {
		r := &k.registry
		for _, b := range bindings {
			if !r.accept("source handler", b.key, b.bind, r.handlers[b.key].bind != nil) {
				return
			}
			if r.handlers == nil {
				r.handlers = make(map[string]SourceBinding, len(bindings))
			}
			r.handlers[b.key] = b
		}
	}
}

// WithSourceHandler registers one handler under the same rules as WithSourceHandlers.
func WithSourceHandler[T any](key string, handler source.Handler[T]) Option {
	return WithSourceHandlers([]SourceBinding{BindSource(key, handler)})
}

func (k *BuiltinKnowledge) sourceKnowledge(ctx context.Context, scope store.Scope) (*store.Knowledge, error) {
	if isNil(k.knowStore) {
		return nil, errors.New("knowledge store not configured")
	}
	if scope.KnowledgeID <= 0 {
		return nil, store.ErrInvalid
	}
	base, err := k.knowStore.GetKnowledge(ctx, scope)
	if err != nil {
		return nil, fmt.Errorf("get knowledge base: %w", err)
	}
	if base == nil || base.Scope != scope {
		return nil, store.ErrNotFound
	}
	return base, ctx.Err()
}

// ParserBinding pairs a parser key with a caller-owned parser.
type ParserBinding struct {
	// Key is the exact identifier selected by source.Material.Parser.
	Key string
	// Parser must support concurrent use by multiple dispatches.
	Parser extractor.Parser
	// Chunker overrides WithChunker for this parser. Nil uses the instance default.
	Chunker chunking.Strategy
}

// ParserInfo describes a registered parser without exposing the parser or its credentials.
type ParserInfo struct {
	// Key is the exact key supplied at registration.
	Key string
	// Formats lists extensions declared by the parser. An empty list means unspecified.
	Formats []string
}

// ListParsers returns an independent snapshot sorted by key. An invalid registry
// returns its registration error instead of a partial list.
func (k *BuiltinKnowledge) ListParsers() ([]ParserInfo, error) {
	if k.registry.err != nil {
		return nil, k.registry.err
	}
	parsers := make([]ParserInfo, 0, len(k.registry.parsers))
	for key, binding := range k.registry.parsers {
		parsers = append(parsers, ParserInfo{Key: key, Formats: slices.Clone(binding.Parser.SupportedFormats())})
	}
	slices.SortFunc(parsers, func(a, b ParserInfo) int { return strings.Compare(a.Key, b.Key) })
	return parsers, nil
}

// WithParsers snapshots the bindings and registers them in order during New.
// Empty slices do nothing. Blank keys, duplicate keys across registrations and nil
// parsers cause DispatchSource to fail before reading.
func WithParsers(bindings []ParserBinding) Option {
	bindings = slices.Clone(bindings)
	return func(k *BuiltinKnowledge) {
		r := &k.registry
		for _, b := range bindings {
			if !r.accept("parser", b.Key, b.Parser, r.parsers[b.Key].Parser != nil) {
				return
			}
			if r.parsers == nil {
				r.parsers = make(map[string]ParserBinding, len(bindings))
			}
			r.parsers[b.Key] = b
		}
	}
}

// WithParser registers one parser under the same rules as WithParsers.
func WithParser(key string, parser extractor.Parser) Option {
	return WithParsers([]ParserBinding{{Key: key, Parser: parser}})
}

// WithParserSelector chooses the parser key for an ItemIngest that will parse its
// original. The selector receives the stored item and returns a registered key; an
// empty key keeps the stored parser. Index-only replays of ready items skip selection.
// A changed key is saved before parsing. Selector or unknown-key errors mark the item
// failed without replacing its previous chunks.
func WithParserSelector(selectParser func(context.Context, store.Scope, store.Item) (string, error)) Option {
	return func(k *BuiltinKnowledge) { k.selectParser = selectParser }
}

// DispatchSource reads a registered source and calls yield in order with each material
// and its selected parser. Parsing and persistence are left to the caller, who must
// authorize scope, supply a non-nil input of the registered type and a non-nil yield.
// The configured knowledge store must confirm the scope before the handler runs.
// The caller retains ownership of the registered parsers.
// Cancellation, unknown keys and handler or callback errors stop dispatch.
func (k *BuiltinKnowledge) DispatchSource(ctx context.Context, scope store.Scope, key string, input any,
	yield func(source.Material, extractor.Parser) error) error {
	var consume func(*store.Knowledge, source.Material, extractor.Parser) error
	if yield != nil {
		consume = func(_ *store.Knowledge, m source.Material, parser extractor.Parser) error {
			return yield(m, parser)
		}
	}
	return k.dispatchSource(ctx, scope, key, input, consume)
}

func (k *BuiltinKnowledge) dispatchSource(ctx context.Context, scope store.Scope, key string, input any,
	yield func(*store.Knowledge, source.Material, extractor.Parser) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if k.registry.err != nil {
		return k.registry.err
	}
	bind := k.registry.handlers[key].bind
	if bind == nil {
		return fmt.Errorf("unknown source handler %q", key)
	}
	if len(k.registry.parsers) == 0 {
		return errors.New("no parsers registered")
	}
	if yield == nil {
		return errors.New("nil source callback")
	}

	read, err := bind(input)
	if err != nil {
		return err
	}
	base, err := k.sourceKnowledge(ctx, scope)
	if err != nil {
		return err
	}
	var stopped error
	var index int
	err = read(ctx, scope, func(m source.Material) error {
		if stopped != nil {
			return stopped
		}
		if stopped = ctx.Err(); stopped != nil {
			return stopped
		}
		index++
		parser := k.registry.parsers[m.Parser].Parser
		if parser == nil {
			stopped = fmt.Errorf("unknown parser %q for source %q material %d", m.Parser, key, index)
		} else {
			stopped = yield(base, m, parser)
		}
		return stopped
	})
	if err != nil {
		return err
	}
	if stopped != nil {
		return stopped
	}
	return ctx.Err()
}
