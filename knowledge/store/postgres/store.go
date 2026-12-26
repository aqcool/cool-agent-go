// Package postgres 通过 GORM 实现 PostgreSQL 知识库存储。首次使用空库前执行一次 migrations/001_store.sql。
package postgres

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store 复用宿主提供的 PostgreSQL 连接池，支持并发调用。
type Store struct {
	db          *gorm.DB          `desc:"宿主提供的数据库连接"`
	idGenerator store.IDGenerator `desc:"知识库、知识和分块的主键生成器"`
}

var _ store.Store = (*Store)(nil)

// Option 在创建 PostgreSQL Store 时配置当前实例。
type Option func(*Store)

// WithIDGenerator 指定知识库、知识和分块的主键生成器。传 nil 时使用默认的 Sonyflake。
func WithIDGenerator(generate store.IDGenerator) Option {
	return func(s *Store) { s.idGenerator = generate }
}

// New 直接使用调用方传入的 GORM 连接，初始化和关闭由调用方负责。
// 应用选项后确定主键生成器。默认使用进程内共享的 Sonyflake，初始化失败时返回错误。
// 多进程写同一数据库时应通过 WithIDGenerator 统一发号。
// 选项按传入顺序生效，跳过 nil 选项。
func New(db *gorm.DB, opts ...Option) (*Store, error) {
	s := &Store{db: db}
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
func dbError(err error) error {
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
	return err
}

func validStatus(status string) bool {
	return status == store.StatusEnabled || status == store.StatusDisabled
}

// 相同状态不刷新更新时间。更新未命中时，原查询还能区分状态未变和记录不存在。
func updateStatus(query *gorm.DB, row any, column, status string) error {
	result := query.Session(&gorm.Session{}).
		Model(row).
		Where(clause.Neq{Column: column, Value: status}).
		Clauses(clause.Returning{}).
		Update(column, status)
	if result.Error != nil {
		return dbError(result.Error)
	}
	if result.RowsAffected == 0 {
		return dbError(query.Take(row).Error)
	}
	return nil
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
