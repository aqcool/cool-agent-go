// Package gormstore implements the shared knowledge store operations.
package gormstore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store shares the caller-owned database pool across concurrent calls.
type Store struct {
	driverError func(error) error
	db          *gorm.DB          `desc:"宿主提供的数据库连接"`
	idGenerator store.IDGenerator `desc:"知识库、知识和分块的主键生成器"`
}

var (
	_ store.Store       = (*Store)(nil)
	_ store.ChunkReader = (*Store)(nil)
)

// Option configures a store.
type Option func(*Store)

// WithIDGenerator sets the ID generator, or restores the default for nil.
func WithIDGenerator(generate store.IDGenerator) Option {
	return func(s *Store) { s.idGenerator = generate }
}

// New binds a database and optional driver error translation to a store.
func New(db *gorm.DB, driverError func(error) error, opts ...Option) (*Store, error) {
	s := &Store{db: db, driverError: driverError}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.idGenerator == nil {
		if sharedIDsErr != nil {
			return nil, sharedIDsErr
		}
		s.idGenerator = defaultID
	}
	return s, nil
}

func invalid(field string) error { return fmt.Errorf("%w: %s", store.ErrInvalid, field) }

// dbError 将数据库错误转换为 Store 对外约定的错误。
func (s *Store) dbError(err error) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) {
		return store.ErrNotFound
	}
	if errors.Is(err, gorm.ErrCheckConstraintViolated) {
		return store.ErrInvalid
	}
	var unsupported *json.UnsupportedTypeError
	var value *json.UnsupportedValueError
	if errors.As(err, &unsupported) || errors.As(err, &value) {
		return invalid("json value")
	}
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		switch state.SQLState() {
		case "23505", "23503", "40001", "40P01": // 唯一键、外键、并发写入冲突或死锁
			return store.ErrConflict
		case "23514", "23502", "22P02", "22003", "22001", "22P05": // 字段约束、格式、范围或编码错误
			return store.ErrInvalid
		}
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) || errors.Is(err, gorm.ErrForeignKeyViolated) {
		return store.ErrConflict
	}
	if err != nil && s.driverError != nil {
		return s.driverError(err)
	}
	return err
}

func validStatus(status string) bool {
	return status == store.StatusEnabled || status == store.StatusDisabled
}

// MySQL needs an explicit read under the write lock in place of RETURNING.
// Read even on zero changed rows to distinguish no-op updates from missing rows.
func writeReturning(query *gorm.DB, row any, write func(*gorm.DB) *gorm.DB) error {
	if query.Name() == "mysql" {
		return query.Session(&gorm.Session{DisableNestedTransaction: true}).Transaction(func(tx *gorm.DB) error {
			if err := write(tx.Session(&gorm.Session{})).Error; err != nil {
				return err
			}
			return tx.Take(row).Error
		})
	}
	result := write(query.Session(&gorm.Session{}).Clauses(clause.Returning{}))
	if result.Error != nil || result.RowsAffected != 0 {
		return result.Error
	}
	return query.Take(row).Error
}

func (s *Store) updateStatus(query *gorm.DB, row any, column, status string) error {
	return s.dbError(writeReturning(query, row, func(db *gorm.DB) *gorm.DB {
		return db.Model(row).Where(clause.Neq{Column: column, Value: status}).Update(column, status)
	}))
}

// 事务内保留数据库原始错误，统一在事务结束后转换。
func checkWrite(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return store.ErrNotFound
	}
	return nil
}
