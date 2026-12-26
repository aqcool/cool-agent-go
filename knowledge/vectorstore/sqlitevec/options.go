// Package sqlitevec provides a sqlite-vec-backed implementation of the
// knowledge vector store.
// 提供基于 sqlite-vec 的知识向量存储。
package sqlitevec

import (
	"fmt"

	"github.com/aqcool/cool-agent-go/internal/session/sqldb"
)

const (
	defaultDriverName        = "sqlite3"
	defaultDSN               = ":memory:"
	defaultTableName         = "knowledge_documents"
	defaultMetadataTableName = "knowledge_document_meta"
	defaultIndexDimension    = 1536
	defaultMaxResults        = 10
)

type options struct {
	dsn               string `desc:"数据库连接字符串"`
	driverName        string `desc:"驱动名称"`
	tableName         string `desc:"数据表名"`
	metadataTableName string `desc:"元数据表名"`
	indexDimension    int    `desc:"索引向量维数"`
	maxResults        int    `desc:"最多返回的结果数"`
	skipDBInit        bool   `desc:"是否跳过数据库初始化"`
}

var defaultOptions = options{
	dsn:               defaultDSN,
	driverName:        defaultDriverName,
	tableName:         defaultTableName,
	metadataTableName: defaultMetadataTableName,
	indexDimension:    defaultIndexDimension,
	maxResults:        defaultMaxResults,
}

// Option configures the sqlitevec vector store.
// 配置 sqlitevec 向量存储。
type Option func(*options)

// WithDSN sets the SQLite DSN used when opening a database internally.
// Common mattn/go-sqlite3 DSN examples:
//   - ":memory:" for an in-memory database
//   - "file:/tmp/knowledge.db?_busy_timeout=5000" for a local file
//   - "file::memory:?cache=shared" for a shared in-memory database
//
// 设置内部打开 SQLite 数据库所用的连接串，以上分别示例内存库、本地文件和共享内存库。
func WithDSN(dsn string) Option {
	return func(o *options) {
		if dsn != "" {
			o.dsn = dsn
		}
	}
}

// WithDriverName sets the SQL driver name used with WithDSN.
// 设置与连接串配合使用的 SQL 驱动名称。
func WithDriverName(driverName string) Option {
	return func(o *options) {
		if driverName != "" {
			o.driverName = driverName
		}
	}
}

// WithTableName sets the vec0 table name.
// 设置 vec0 表名。
func WithTableName(tableName string) Option {
	return func(o *options) {
		if err := sqldb.ValidateTableName(tableName); err != nil {
			panic(fmt.Sprintf("invalid table name: %v", err))
		}
		o.tableName = tableName
	}
}

// WithMetadataTableName sets the metadata index table name.
// 设置元数据索引表名。
func WithMetadataTableName(tableName string) Option {
	return func(o *options) {
		if err := sqldb.ValidateTableName(tableName); err != nil {
			panic(fmt.Sprintf("invalid metadata table name: %v", err))
		}
		o.metadataTableName = tableName
	}
}

// WithIndexDimension sets the embedding dimension.
// 设置向量维度。
func WithIndexDimension(dimension int) Option {
	return func(o *options) {
		if dimension > 0 {
			o.indexDimension = dimension
		}
	}
}

// WithMaxResults sets the default search result limit.
// 设置默认搜索结果上限。
func WithMaxResults(maxResults int) Option {
	return func(o *options) {
		if maxResults > 0 {
			o.maxResults = maxResults
		}
	}
}

// WithSkipDBInit skips schema initialization.
// 跳过数据库结构初始化。
func WithSkipDBInit(skip bool) Option {
	return func(o *options) {
		o.skipDBInit = skip
	}
}
