// Package postgres implements the knowledge store on PostgreSQL.
// Apply migrations/001_store.sql for storage and 003_fulltext.sql for SearchChunks.
// Apply migrations/004_parser_key.sql before upgrading this store.
package postgres

import (
	"context"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore"
	"gorm.io/gorm"
)

type base = gormstore.Store

// Store uses a caller-owned PostgreSQL connection pool and supports concurrent use.
type Store struct{ *base }

var (
	_ store.ChunkSearcher = (*Store)(nil)
	_ store.ChunkReader   = (*Store)(nil)
)

// Option configures one Store.
type Option = gormstore.Option

// WithIDGenerator assigns IDs to knowledge bases, items and chunks.
// Pass nil to restore the process-wide Sonyflake generator.
func WithIDGenerator(generate store.IDGenerator) Option {
	return gormstore.WithIDGenerator(generate)
}

// New uses db without opening, migrating or closing it. Options run in order,
// skipping nil. It returns an error if the default generator cannot start.
// Use WithIDGenerator to coordinate IDs across multiple writer processes.
func New(db *gorm.DB, opts ...Option) (*Store, error) {
	s, err := gormstore.New(db, nil, opts...)
	if err != nil {
		return nil, err
	}
	return &Store{s}, nil
}

// Hit pairs a visible chunk with its PostgreSQL ts_rank score.
type Hit = store.ChunkHit

// SearchChunks matches any Han bigram or alphanumeric word in text.
// Hits are ordered by descending score, then ascending ID.
// Blank text and nonpositive limits return store.ErrInvalid.
func (s *Store) SearchChunks(ctx context.Context, scope store.Scope, text string, limit int) ([]Hit, error) {
	if strings.TrimSpace(text) == "" || limit <= 0 {
		return nil, store.ErrInvalid
	}
	// A function scan parses the query once, even with a generic prepared plan.
	query := gormstore.VisibleChunks(ctx, s.base, scope).
		Joins("CROSS JOIN to_tsquery('simple', knowledge_search_terms(?, ' | ')) AS search(terms)", text).
		Select("knowledge_chunk.*, ts_rank(knowledge_chunk.search_vector, search.terms) AS score").
		Where("knowledge_chunk.search_vector @@ search.terms")
	return gormstore.RankedChunks(query, limit)
}
