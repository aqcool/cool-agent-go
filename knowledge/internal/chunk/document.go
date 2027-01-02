// Package chunk shares the index identity used during ingestion and retrieval.
package chunk

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Document binds a stored chunk to its index identity, taking ownership of metadata.
func Document(c store.Chunk, metadata map[string]any) *document.Document {
	metadata["tenant_id"] = strconv.FormatInt(c.TenantID, 10)
	metadata["knowledge_id"] = strconv.FormatInt(c.KnowledgeID, 10)
	metadata["item_id"] = strconv.FormatInt(c.ItemID, 10)
	metadata["chunk_id"] = strconv.FormatInt(c.ID, 10)
	metadata[source.MetaChunkIndex] = c.Index
	return &document.Document{
		ID:      fmt.Sprintf("kb:%d:%d:%d", c.TenantID, c.KnowledgeID, c.ID),
		Content: c.Content, Metadata: metadata,
	}
}

// ID reads a decimal identifier from indexed metadata. Invalid values return zero.
func ID(metadata map[string]any, key string) int64 {
	raw, _ := metadata[key].(string)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// MatchesScope checks both indexed scope identifiers.
func MatchesScope(m map[string]any, scope store.Scope) bool {
	return m["tenant_id"] == strconv.FormatInt(scope.TenantID, 10) && m["knowledge_id"] == strconv.FormatInt(scope.KnowledgeID, 10)
}

// FAQQuestion and FAQNegative identify searchable questions and private parent exclusions.
const (
	FAQQuestion  = "faq_question"
	FAQAnswers   = source.MetaPrefix + "faq_answers"
	QuestionText = source.MetaPrefix + "question_text"
	Contribution = source.MetaPrefix + "contribution"
	SourceRefs   = source.MetaPrefix + "source_refs"
	FAQNegative  = source.MetaPrefix + "faq_negative"
)

// RelationsKey and ParserGraphKey identify private graph replay data.
const (
	RelationsKey   = source.MetaPrefix + "relations"
	ParserGraphKey = source.MetaPrefix + "parser_graph"
)

// Indexed reconstructs the fields used for both vector indexing and filtering.
func Indexed(c store.Chunk, item *store.Item) *document.Document {
	metadata := map[string]any{}
	maps.Copy(metadata, c.Metadata)
	embedding, _ := metadata[source.MetaEmbeddingText].(string)
	maps.Copy(metadata, item.Metadata)
	delete(metadata, source.MetaEmbeddingText)
	delete(metadata, source.MetaLocations)
	delete(metadata, Contribution)
	delete(metadata, SourceRefs)
	delete(metadata, QuestionText)
	delete(metadata, "generation_history")
	delete(metadata, "generation_dirty")
	delete(metadata, "generation_retired")
	delete(metadata, "generation_refs")
	delete(metadata, "wiki_summary")
	delete(metadata, "generation_input")
	delete(metadata, RelationsKey)
	delete(metadata, ParserGraphKey)
	delete(metadata, "parent_chunk_id")

	doc := Document(c, metadata)
	doc.Name, doc.EmbeddingText = item.Title, embedding
	return doc
}
