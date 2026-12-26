package pgvector

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/aqcool/cool-agent-go/storage/postgres"
	"github.com/stretchr/testify/require"
)

// testClient wraps a postgres.Client for testing
// 为测试包装 PostgreSQL 客户端。
type testClient struct {
	client postgres.Client `desc:"服务客户端"`
	mock   sqlmock.Sqlmock `desc:"模拟对象"`
	db     *sql.DB         `desc:"数据库连接"`
}

// newTestClient creates a new test client with sqlmock
// 用 sqlmock 创建测试客户端。
func newTestClient(t *testing.T) *testClient {
	// Use QueryMatcherOption to allow partial SQL matching
	// 设置查询匹配选项以允许部分匹配 SQL。
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	require.NoError(t, err)

	// Create a test postgres client that wraps the mock DB
	// Since we can't directly create postgres.Client, we use a wrapper
	// 无法直接创建客户端，故包装模拟数据库作为测试客户端。
	client := &testPostgresClient{db: db}

	return &testClient{
		client: client,
		mock:   mock,
		db:     db,
	}
}

// testPostgresClient wraps sql.DB to implement postgres.Client for testing
// 包装标准库数据库连接以实现测试用 PostgreSQL 客户端接口。
type testPostgresClient struct {
	db *sql.DB `desc:"数据库连接"`
}

func (c *testPostgresClient) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return c.db.ExecContext(ctx, query, args...)
}

func (c *testPostgresClient) Query(ctx context.Context, handler postgres.HandlerFunc, query string, args ...any) error {
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	if err := handler(rows); err != nil {
		return err
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("rows iteration: %w", err)
	}

	return nil
}

func (c *testPostgresClient) Transaction(ctx context.Context, fn postgres.TxFunc) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		} else if err != nil {
			_ = tx.Rollback()
		}
	}()

	err = fn(tx)
	if err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

func (c *testPostgresClient) Close() error {
	return c.db.Close()
}

// Close closes the test client
// 关闭测试客户端。
func (tc *testClient) Close() {
	tc.db.Close()
}

// ExpectExec adds an expectation for ExecContext
// 添加执行语句的预期。
func (tc *testClient) ExpectExec(query string) *sqlmock.ExpectedExec {
	return tc.mock.ExpectExec(query)
}

// ExpectQuery adds an expectation for Query
// 添加查询预期。
func (tc *testClient) ExpectQuery(query string) *sqlmock.ExpectedQuery {
	return tc.mock.ExpectQuery(query)
}

// ExpectBegin adds an expectation for transaction begin
// 添加开启事务的预期。
func (tc *testClient) ExpectBegin() *sqlmock.ExpectedBegin {
	return tc.mock.ExpectBegin()
}

// ExpectCommit adds an expectation for transaction commit
// 添加提交事务的预期。
func (tc *testClient) ExpectCommit() *sqlmock.ExpectedCommit {
	return tc.mock.ExpectCommit()
}

// ExpectRollback adds an expectation for transaction rollback
// 添加回滚事务的预期。
func (tc *testClient) ExpectRollback() *sqlmock.ExpectedRollback {
	return tc.mock.ExpectRollback()
}

// AssertExpectations verifies all expectations were met
// 验证所有预期均已满足。
func (tc *testClient) AssertExpectations(t *testing.T) {
	require.NoError(t, tc.mock.ExpectationsWereMet())
}

// newTestVectorStore creates a VectorStore with test client for testing
// 使用测试客户端创建向量存储。
func newTestVectorStore(t *testing.T, opts ...Option) (*VectorStore, *testClient) {
	tc := newTestClient(t)

	option := defaultOptions
	// Disable TSVector by default in tests
	// 测试中默认禁用文本搜索向量。
	option.enableTSVector = false

	for _, opt := range opts {
		opt(&option)
	}

	// Mock CREATE EXTENSION and table creation
	// 模拟创建扩展及建表。
	tc.ExpectExec("CREATE EXTENSION IF NOT EXISTS vector").
		WillReturnResult(sqlmock.NewResult(0, 0))

	tc.ExpectExec("CREATE TABLE IF NOT EXISTS").
		WillReturnResult(sqlmock.NewResult(0, 0))

	tc.ExpectExec("CREATE INDEX IF NOT EXISTS (.+)_embedding_idx").
		WillReturnResult(sqlmock.NewResult(0, 0))

	tc.expectFilterKeywords()
	vs := &VectorStore{
		client: tc.client,
		option: option,
	}

	// Initialize DB (will use our mocked expectations)
	// 按模拟预期初始化数据库。
	err := vs.initDB(context.Background())
	require.NoError(t, err)

	return vs, tc
}

// Helper functions for creating common mock responses
// 创建常用模拟响应的辅助函数。

// mockDocumentRow creates a mock row for a document
// 创建模拟文档行。
func mockDocumentRow(id, name, content string, vector []float64, metadata map[string]any) *sqlmock.Rows {
	vectorJSON := "["
	for i, v := range vector {
		if i > 0 {
			vectorJSON += ","
		}
		vectorJSON += fmt.Sprintf("%f", v)
	}
	vectorJSON += "]"

	metadataJSON := mapToJSON(metadata)

	return sqlmock.NewRows([]string{
		"id", "name", "content", "embedding", "metadata", "created_at", "updated_at", "vector_score", "text_score", "score",
	}).AddRow(id, name, content, vectorJSON, metadataJSON, 1000000, 2000000, 0.0, 0.0, 0.0)
}

// mockSearchResultRow creates a mock row for search results
// 创建模拟搜索结果行。
func mockSearchResultRow(id, name, content string, vector []float64, metadata map[string]any, score float64) *sqlmock.Rows {
	vectorJSON := "["
	for i, v := range vector {
		if i > 0 {
			vectorJSON += ","
		}
		vectorJSON += fmt.Sprintf("%f", v)
	}
	vectorJSON += "]"

	metadataJSON := mapToJSON(metadata)
	vectorScore := score
	textScore := 0.0

	return sqlmock.NewRows([]string{
		"id", "name", "content", "embedding", "metadata", "created_at", "updated_at", "vector_score", "text_score", "score",
	}).AddRow(id, name, content, vectorJSON, metadataJSON, 1000000, 2000000, vectorScore, textScore, score)
}

// mockCountRow creates a mock row for count query
// 创建模拟计数查询行。
func mockCountRow(count int) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"count"}).AddRow(count)
}

// mockExistsRow creates a mock row for exists check
// 创建模拟存在性检查行。
func mockExistsRow(exists bool) *sqlmock.Rows {
	val := 0
	if exists {
		val = 1
	}
	return sqlmock.NewRows([]string{"exists"}).AddRow(val)
}

// newTestVectorStoreWithTSVector creates a VectorStore with TSVector enabled for testing
// 创建启用文本搜索向量的测试存储。
func newTestVectorStoreWithTSVector(t *testing.T, opts ...Option) (*VectorStore, *testClient) {
	tc := newTestClient(t)

	option := defaultOptions
	option.enableTSVector = true

	for _, opt := range opts {
		opt(&option)
	}

	// Mock CREATE EXTENSION, table creation, and both indexes
	// 模拟创建扩展、表和两个索引。
	tc.ExpectExec("CREATE EXTENSION IF NOT EXISTS vector").
		WillReturnResult(sqlmock.NewResult(0, 0))

	tc.ExpectExec("CREATE TABLE IF NOT EXISTS").
		WillReturnResult(sqlmock.NewResult(0, 0))

	tc.ExpectExec("CREATE INDEX IF NOT EXISTS (.+)_embedding_idx").
		WillReturnResult(sqlmock.NewResult(0, 0))

	// Expect text search index creation
	// 预期创建文本搜索索引。
	tc.ExpectExec("CREATE INDEX IF NOT EXISTS (.+)_content_fts_idx").
		WillReturnResult(sqlmock.NewResult(0, 0))

	tc.expectFilterKeywords()
	vs := &VectorStore{
		client: tc.client,
		option: option,
	}

	// Initialize DB (will use our mocked expectations)
	// 按模拟预期初始化数据库。
	err := vs.initDB(context.Background())
	require.NoError(t, err)

	return vs, tc
}

func (tc *testClient) expectFilterKeywords() {
	tc.mock.ExpectQuery("SELECT word FROM pg_catalog.pg_get_keywords").
		WillReturnRows(sqlmock.NewRows([]string{"word"}).AddRow("select").AddRow("join"))
}
