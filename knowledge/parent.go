package knowledge

import "github.com/aqcool/cool-agent-go/knowledge/store"

// WithSearchScope limits Search to an authorized knowledge base. It requires
// WithKnowStore and the metadata written by HandleTask. Search returns each
// visible parent once, retaining the highest-ranked child's ID and location.
// FAQ hits return the ordered answers, standard_question and matched_question.
// A missing answer or an exact negative match (trimmed, case-insensitive)
// suppresses that entry.
// Hybrid fusion resolves parents before reranking. Other modes resolve them
// after the configured retriever has ranked its results.
// When available, source.MetaLocations identifies the matched child in the original.
// Without this option Search returns the retriever's documents directly.
func WithSearchScope(scope store.Scope) Option {
	return func(k *BuiltinKnowledge) { k.searchScope = &scope }
}
