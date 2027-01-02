// Package mysql implements the knowledge store on MySQL.
// Apply migrations/001_store.sql and migrations/002_ngram.sql in order.
// Apply migrations/004_parser_key.sql before upgrading this store.
// Enable parseTime in the DSN.
package mysql

import (
	"context"
	"errors"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore"
	driver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

type base = gormstore.Store

// Store uses a caller-owned MySQL connection pool and supports concurrent use.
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
	s, err := gormstore.New(db, mysqlError, opts...)
	if err != nil {
		return nil, err
	}
	return &Store{s}, nil
}

func mysqlError(err error) error {
	var e *driver.MySQLError
	if errors.As(err, &e) {
		switch e.Number {
		case 1062, 1205, 1213, 1451, 1452:
			return store.ErrConflict
		case 1048, 1264, 1292, 1366, 1406, 3140, 3819:
			return store.ErrInvalid
		}
	}
	return err
}

// Hit pairs a visible chunk with its MySQL full-text relevance score.
type Hit = store.ChunkHit

// SearchChunks searches chunk content using MySQL's natural language mode
// and ngram index. Results are ordered by descending relevance, then ID.
// Blank text and nonpositive limits return store.ErrInvalid.
func (s *Store) SearchChunks(ctx context.Context, scope store.Scope, text string, limit int) ([]Hit, error) {
	if strings.TrimSpace(text) == "" || limit <= 0 {
		return nil, store.ErrInvalid
	}
	const match = "MATCH(knowledge_chunk.content) AGAINST (? IN NATURAL LANGUAGE MODE)"
	query := gormstore.VisibleChunks(ctx, s.base, scope).
		Select("knowledge_chunk.*, "+match+" AS score", text).
		Where(match, text)
	return gormstore.RankedChunks(query, limit)
}
