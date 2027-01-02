// Package paradedb implements the knowledge store on ParadeDB.
// Apply postgres/migrations/001_store.sql and then migrations/002_bm25.sql.
// Apply ../postgres/migrations/004_parser_key.sql before upgrading this store.
// Optional migration 003_join_scan.sql accelerates ranked multi-table queries.
package paradedb

import (
	"context"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore"
	"gorm.io/gorm"
)

type base = gormstore.Store

// Store uses a caller-owned ParadeDB connection pool and supports concurrent use.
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

// Hit pairs a visible chunk with its raw BM25 score.
type Hit = store.ChunkHit

// SearchChunks matches any token in text against chunk content, ordered by
// descending BM25 score and then ascending ID. Blank text and nonpositive
// limits return store.ErrInvalid.
func (s *Store) SearchChunks(ctx context.Context, scope store.Scope, text string, limit int) ([]Hit, error) {
	if strings.TrimSpace(text) == "" || limit <= 0 {
		return nil, store.ErrInvalid
	}
	query := gormstore.VisibleChunks(ctx, s.base, scope).
		Select("knowledge_chunk.*, pdb.score(knowledge_chunk.id) AS score").
		Where("knowledge_chunk.content ||| ?", text)
	return gormstore.RankedChunks(query, limit)
}
