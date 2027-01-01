package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	faqparser "github.com/aqcool/cool-agent-go/knowledge/extractor/faq"
	"github.com/aqcool/cool-agent-go/knowledge/faq"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
)

// GenerationSchema returns fresh optional fields for generated knowledge,
// including wiki.Schema. Merge missing definitions with existing fields.
// The host may set generation_locked to protect a manually edited result.
func GenerationSchema() store.MetadataSchema {
	fields := wiki.Schema()
	for _, key := range []string{"wiki_summary", "generation_key", "generation_input", "generation_history", "generation_refs", "faq_sources", "faq_aliases", "faq_generated", "wiki_generated", "generation_conflict", "generation_locked", "generation_retired", "generation_dirty"} {
		f := store.FieldDefinition{Key: key, Type: store.FieldTypeString, Filterable: key != "generation_history" && key != "generation_input" && key != "wiki_summary"}
		switch key {
		case "generation_refs", "faq_sources", "faq_aliases":
			f.Multiple = true
		case "faq_generated", "wiki_generated", "generation_conflict", "generation_locked", "generation_retired", "generation_dirty":
			f.Type = store.FieldTypeBoolean
		}
		fields = append(fields, f)
	}
	return fields
}

type generationOptions struct {
	faq       faq.Config
	wiki      wiki.Config
	summarize func(context.Context, store.Scope, string) (string, error)
	questions func(context.Context, store.Scope, string) ([]string, error)
	lock      func(context.Context, store.Scope, func(context.Context) error) error
	report    func(context.Context, store.Scope, []Issue) error
	gate      chan struct{}
}

// WithFAQGeneration registers FAQ generation and retrieval policies. Automatic
// generation requires Processing["faq"] = true and GenerationSchema on the base.
func WithFAQGeneration(c faq.Config) Option { return func(k *BuiltinKnowledge) { k.gen.faq = c } }

// WithWikiGeneration registers Wiki generation. Processing["wiki"] must be
// true on the base. Manually authored pages keep their original content.
func WithWikiGeneration(c wiki.Config) Option { return func(k *BuiltinKnowledge) { k.gen.wiki = c } }

// WithSummary registers a concurrent, cancellable passage summarizer for
// Processing["summary"]. Outputs are joined in source order.
func WithSummary(f func(context.Context, store.Scope, string) (string, error)) Option {
	return func(k *BuiltinKnowledge) { k.gen.summarize = f }
}

// WithQuestions supplies retrieval phrasings for Processing["questions"].
// The callback must honor cancellation and support concurrent calls.
// Phrasings enrich embeddings while retrieval keeps the original passage.
func WithQuestions(f func(context.Context, store.Scope, string) ([]string, error)) Option {
	return func(k *BuiltinKnowledge) { k.gen.questions = f }
}

// WithMaintenanceLock registers host-owned exclusion across workers. The
// callback must run fn once under an exclusive scope lock or return an error.
// It must propagate fn's error. Nil serializes maintenance on this instance only.
func WithMaintenanceLock(f func(context.Context, store.Scope, func(context.Context) error) error) Option {
	return func(k *BuiltinKnowledge) { k.gen.lock = f }
}

type processing struct{ faq, wiki, summary, questions, history, audit, batch bool }

func (k *BuiltinKnowledge) processing(base *store.Knowledge) (processing, error) {
	var p processing
	if k.gen.faq.Hooks.Generate == nil && k.gen.wiki.Hooks.Extract == nil && k.gen.summarize == nil &&
		k.gen.questions == nil && k.gen.report == nil && !slices.ContainsFunc(base.MetadataSchema, func(f store.FieldDefinition) bool { return f.Key == "generation_key" }) {
		return p, nil
	}
	for name, dst := range map[string]*bool{"faq": &p.faq, "wiki": &p.wiki, "summary": &p.summary, "questions": &p.questions, "history": &p.history, "audit": &p.audit, "batch": &p.batch} {
		if v, ok := base.Processing[name]; ok {
			enabled, ok := v.(bool)
			if !ok {
				return p, fmt.Errorf("knowledge processing %q must be boolean", name)
			}
			*dst = enabled
		}
	}
	return p, k.validateProcessing(p)
}

func (k *BuiltinKnowledge) validateProcessing(p processing) error {
	g := k.gen
	switch {
	case p.faq && (g.faq.Hooks.Generate == nil || g.faq.Save == nil || isNil(k.registry.parsers[g.faq.Parser].Parser)):
		return errors.New("faq generation requires generator, saver and parser")
	case p.wiki && (g.wiki.Hooks.Extract == nil || g.wiki.Save == nil || isNil(k.registry.parsers[g.wiki.Parser].Parser)):
		return errors.New("wiki generation requires extractor, saver and parser")
	case p.questions && g.questions == nil:
		return errors.New("missing question generator")
	case p.summary && g.summarize == nil && !p.wiki:
		return errors.New("missing summarizer")
	case p.batch && (p.faq || p.wiki) && g.lock == nil:
		return errors.New("batch processing requires a shared maintenance lock")
	case p.audit && g.report == nil:
		return errors.New("missing audit reporter")
	}
	return nil
}

type contribution struct {
	Wiki wiki.Extraction `json:"wiki"`
	FAQ  []extractor.FAQ `json:"faq,omitempty"`
}

func managed(meta store.Metadata) bool {
	return meta["faq_generated"] == true || meta["wiki_generated"] == true
}

func (k *BuiltinKnowledge) enrich(ctx context.Context, base *store.Knowledge, item *store.Item, specs []store.ChunkSpec) error {
	p, err := k.processing(base)
	if err != nil {
		return err
	}
	var summaries []string
	for i := range specs {
		if err := ctx.Err(); err != nil {
			return err
		}
		s := &specs[i]
		if _, ok := s.Metadata[chunk.Contribution]; ok {
			return errors.New("reserved chunk contribution")
		}
		if _, ok := s.Metadata[chunk.SourceRefs]; ok {
			return errors.New("reserved generation references")
		}
		if managed(item.Metadata) {
			ensureMetadata(s)
			s.Metadata[chunk.SourceRefs] = item.Metadata["generation_refs"]
		}
		if s.Type == chunk.FAQQuestion {
			if err = k.prepareQuestion(s, specs); err != nil {
				return err
			}
			continue
		}
		if managed(item.Metadata) || !p.extracts(s) {
			continue
		}
		ensureMetadata(s)
		data, err := k.extractPassage(ctx, item.Scope, p, s)
		if err != nil {
			return fmt.Errorf("generate chunk %d: %w", i, err)
		}
		if data.Wiki.Summary != "" {
			summaries = append(summaries, data.Wiki.Summary)
		}
		if p.faq || p.wiki {
			raw, err := json.Marshal(data)
			if err != nil {
				return err
			}
			s.Metadata[chunk.Contribution] = string(raw)
		}
	}
	if !managed(item.Metadata) && (p.summary || p.wiki) {
		return k.patchItem(ctx, item, store.MetadataPatch{Set: store.Metadata{"wiki_summary": strings.Join(summaries, "\n\n")}})
	}
	return nil
}

func (k *BuiltinKnowledge) prepareQuestion(s *store.ChunkSpec, specs []store.ChunkSpec) error {
	if s.ParentIndex == nil || *s.ParentIndex < 0 || *s.ParentIndex >= len(specs) || *s.ParentIndex >= s.Index || specs[*s.ParentIndex].Type != store.ChunkTypeParent {
		return errors.New("missing FAQ answer")
	}
	parent := &specs[*s.ParentIndex]
	if k.gen.faq.IndexAnswers {
		if s.Metadata == nil {
			s.Metadata = store.Metadata{}
		}
		s.Metadata[chunk.QuestionText] = s.Content
		s.Content += "\n\n" + parent.Content
	}
	return nil
}

func (k *BuiltinKnowledge) extractPassage(ctx context.Context, scope store.Scope, p processing, s *store.ChunkSpec) (contribution, error) {
	var c contribution
	var err error
	if p.questions {
		questions, err := k.gen.questions(ctx, scope, s.Content)
		if err != nil {
			return c, err
		}
		if len(questions) > 0 {
			text, _ := s.Metadata[source.MetaEmbeddingText].(string)
			if text == "" {
				text = s.Content
			}
			s.Metadata[source.MetaEmbeddingText] = text + "\n" + strings.Join(questions, "\n")
		}
	}
	if p.faq {
		c.FAQ, err = k.gen.faq.Hooks.Generate(ctx, scope, s.Content)
		if err != nil {
			return c, err
		}
		for i := range c.FAQ {
			if err := faqparser.Normalize(&c.FAQ[i]); err != nil {
				return c, err
			}
		}
	}
	if p.wiki {
		c.Wiki, err = k.gen.wiki.Hooks.Extract(ctx, scope, s.Content)
		if err != nil {
			return c, err
		}
		for i := range c.Wiki.Topics {
			t := &c.Wiki.Topics[i]
			t.Title = strings.TrimSpace(t.Title)
			t.Facts = slices.DeleteFunc(t.Facts, func(v string) bool { return strings.TrimSpace(v) == "" })
			if (t.Type != "entity" && t.Type != "concept") || t.Title == "" || len(t.Facts) == 0 {
				return c, errors.New("invalid wiki topic")
			}
		}
	}
	if p.summary && k.gen.summarize != nil {
		c.Wiki.Summary, err = k.gen.summarize(ctx, scope, s.Content)
	}
	return c, err
}

func (k *BuiltinKnowledge) patchItem(ctx context.Context, item *store.Item, patch store.MetadataPatch) error {
	updated, err := k.knowStore.PatchMetadata(ctx, item.Scope, item.ID, patch)
	if err != nil {
		return err
	}
	if updated == nil || updated.Scope != item.Scope || updated.ID != item.ID {
		return store.ErrNotFound
	}
	item.Metadata = updated.Metadata
	return nil
}

func validateSourceMetadata(m store.Metadata) error {
	for key := range m {
		if strings.HasPrefix(key, "generation_") || key == "wiki_generated" || key == "faq_generated" {
			return fmt.Errorf("reserved knowledge field %q", key)
		}
	}
	return nil
}

func ensureMetadata(s *store.ChunkSpec) {
	s.Metadata = maps.Clone(s.Metadata)
	if s.Metadata == nil {
		s.Metadata = store.Metadata{}
	}
}

func (p processing) extracts(s *store.ChunkSpec) bool {
	return s.Type != store.ChunkTypeParent && s.Status != store.StatusDisabled && (p.wiki || p.faq || p.summary || p.questions)
}
