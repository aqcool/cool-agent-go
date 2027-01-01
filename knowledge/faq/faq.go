// Package faq groups questions and combines grounded answers without accessing storage.
package faq

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	parser "github.com/aqcool/cool-agent-go/knowledge/extractor/faq"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Config binds FAQ generation to the host's original storage and JSON parser.
// Callbacks must be concurrent-safe, respect cancellation and return owned results.
type Config struct {
	Hooks  Hooks
	Save   source.OriginalSaver
	Parser string
	// IndexAnswers adds answers to the indexed question text, preserving the original question for display.
	IndexAnswers bool
	// AnswerStrategy selects "all" (default), "first" or "random" at retrieval time.
	AnswerStrategy string
}

// Hooks supplies the model calls. Inputs are borrowed and limited to one scope.
type Hooks struct {
	// Generate extracts zero or more entries from one source passage.
	Generate func(context.Context, store.Scope, string) ([]extractor.FAQ, error)
	// Resolve optionally returns a candidate question or an empty string for a new intent.
	Resolve func(context.Context, store.Scope, extractor.FAQ, []string) (string, error)
	// Merge optionally reconciles answers and reports unresolved conflicts.
	// Without it distinct answers are retained and flagged for review.
	Merge func(context.Context, store.Scope, []extractor.FAQ) (answers []string, conflict bool, err error)
	// Reject optionally extends exact negative matching in scoped search.
	Reject func(context.Context, store.Scope, string, []string) (bool, error)
}

// Combine unions positive phrasings, removes ambiguous exclusions and keeps
// source order. The conflict flag requests review of distinct answers.
func Combine(ctx context.Context, scope store.Scope, h Hooks, entries []extractor.FAQ) (extractor.FAQ, bool, error) {
	if err := ctx.Err(); err != nil {
		return extractor.FAQ{}, false, err
	}
	if len(entries) == 0 {
		return extractor.FAQ{}, false, errors.New("faq: no contributions")
	}
	out := extractor.FAQ{StandardQuestion: entries[0].StandardQuestion}
	positive := map[string]bool{}
	for _, e := range entries {
		for _, q := range append([]string{e.StandardQuestion}, e.SimilarQuestions...) {
			positive[strings.ToLower(strings.TrimSpace(q))] = true
			out.SimilarQuestions = append(out.SimilarQuestions, q)
		}
		for _, a := range e.Answers {
			if !slices.Contains(out.Answers, a) {
				out.Answers = append(out.Answers, a)
			}
		}
	}
	conflict := false
	for _, e := range entries {
		for _, q := range e.NegativeQuestions {
			if positive[strings.ToLower(strings.TrimSpace(q))] {
				conflict = true
				continue
			}
			out.NegativeQuestions = append(out.NegativeQuestions, q)
		}
	}
	if len(entries) > 1 && len(out.Answers) > 1 {
		if h.Merge == nil {
			conflict = true
		} else {
			answers, review, err := h.Merge(ctx, scope, entries)
			if err != nil {
				return extractor.FAQ{}, false, err
			}
			out.Answers = answers
			conflict = conflict || review
		}
	}
	err := parser.Normalize(&out)
	return out, conflict, err
}
