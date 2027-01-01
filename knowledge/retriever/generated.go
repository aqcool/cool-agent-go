package retriever

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func (s *Scoped) answer(ctx context.Context, query string, child, parent store.Chunk) (string, error) {
	if child.ID == parent.ID {
		return "", nil
	}
	terms, ok := chunk.Strings(parent.Metadata[chunk.FAQNegative])
	if !ok {
		return "", nil
	}
	for _, term := range terms {
		if strings.EqualFold(strings.TrimSpace(query), strings.TrimSpace(term)) {
			return "", nil
		}
	}
	if len(terms) > 0 && s.RejectFAQ != nil {
		reject, err := s.RejectFAQ(ctx, s.Scope, query, terms)
		if err != nil || reject {
			return "", err
		}
	}
	answers, ok := chunk.Strings(parent.Metadata[chunk.FAQAnswers])
	if !ok || len(answers) == 0 {
		return parent.Content, nil
	}
	switch s.AnswerStrategy {
	case "", "all":
		return parent.Content, nil
	case "first":
		return answers[0], nil
	case "random":
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(answers))))
		if err != nil {
			return "", err
		}
		return answers[n.Int64()], nil
	default:
		return "", errors.New("invalid FAQ answer strategy")
	}
}

// Recheck the underlying evidence even while asynchronous cleanup is pending.
func checkSources(ctx context.Context, db store.Chunks, scope store.Scope, visible map[int64]store.Chunk) error {
	var ids []int64
	needed := map[int64][]int64{}
	for id, row := range visible {
		raw, generated := row.Metadata[chunk.SourceRefs]
		if !generated {
			continue
		}
		refs, err := chunk.RefIDs(raw)
		if err != nil {
			return err
		}
		needed[id] = refs
		ids = append(ids, refs...)
	}
	if len(ids) == 0 {
		return nil
	}
	live, err := chunk.VisibleIDs(ctx, db, scope, ids)
	if err != nil {
		return err
	}
	for id, refs := range needed {
		for _, ref := range refs {
			if !live[ref] {
				delete(visible, id)
				break
			}
		}
	}
	return nil
}
