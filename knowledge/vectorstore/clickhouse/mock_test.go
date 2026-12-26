package clickhouse

import (
	"context"
	"fmt"
	"reflect"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	storage "github.com/aqcool/cool-agent-go/storage/clickhouse"
)

// mockClient is a mock implementation of storage.Client for testing.
// 用于测试的模拟存储客户端。
type mockClient struct {
	execFunc        func(ctx context.Context, query string, args ...any) error                                           `desc:"执行语句的函数"`
	queryFunc       func(ctx context.Context, query string, args ...any) (driver.Rows, error)                            `desc:"查询多行的函数"`
	queryRowFunc    func(ctx context.Context, dest []any, query string, args ...any) error                               `desc:"查询单行的函数"`
	batchInsertFunc func(ctx context.Context, query string, fn storage.BatchFn, opts ...driver.PrepareBatchOption) error `desc:"批量插入函数"`
	closeFunc       func() error                                                                                         `desc:"关闭连接的函数"`

	// execCalls records every Exec invocation for assertions.
	// 记录每次执行调用供断言。
	execCalls []execCall `desc:"语句执行记录"`
	// queryCalls records every Query invocation for assertions.
	// 记录每次查询调用供断言。
	queryCalls []queryCall `desc:"查询调用记录"`
}

type execCall struct {
	query string `desc:"查询条件"`
	args  []any  `desc:"调用参数"`
	// ctx is the context the call was issued with, so tests can assert that a
	// statement carries query settings such as mutations_sync.
	// 保存调用上下文，供测试检查语句是否携带同步变更等查询设置。
	ctx context.Context `desc:"调用上下文"`
}

type queryCall struct {
	query string `desc:"查询条件"`
	args  []any  `desc:"调用参数"`
}

func (m *mockClient) Exec(ctx context.Context, query string, args ...any) error {
	m.execCalls = append(m.execCalls, execCall{query: query, args: append([]any(nil), args...), ctx: ctx})
	if m.execFunc != nil {
		return m.execFunc(ctx, query, args...)
	}
	return nil
}

func (m *mockClient) Query(ctx context.Context, query string, args ...any) (driver.Rows, error) {
	m.queryCalls = append(m.queryCalls, queryCall{query: query, args: append([]any(nil), args...)})
	if m.queryFunc != nil {
		return m.queryFunc(ctx, query, args...)
	}
	return &mockRows{}, nil
}

func (m *mockClient) QueryRow(ctx context.Context, dest []any, query string, args ...any) error {
	if m.queryRowFunc != nil {
		return m.queryRowFunc(ctx, dest, query, args...)
	}
	return nil
}

func (m *mockClient) QueryToStruct(ctx context.Context, dest any, query string, args ...any) error {
	return nil
}

func (m *mockClient) QueryToStructs(ctx context.Context, dest any, query string, args ...any) error {
	return nil
}

func (m *mockClient) BatchInsert(ctx context.Context, query string, fn storage.BatchFn, opts ...driver.PrepareBatchOption) error {
	if m.batchInsertFunc != nil {
		return m.batchInsertFunc(ctx, query, fn, opts...)
	}
	return nil
}

func (m *mockClient) AsyncInsert(ctx context.Context, query string, wait bool, args ...any) error {
	return nil
}

func (m *mockClient) Close() error {
	if m.closeFunc != nil {
		return m.closeFunc()
	}
	return nil
}

// mockRows is a mock implementation of driver.Rows.
// 模拟驱动返回的结果行。
type mockRows struct {
	driver.Rows `desc:"数据库结果行"`
	data        [][]any `desc:"输入数据"`
	current     int     `desc:"当前项"`
	err         error   `desc:"错误"`
}

func newMockRows(data [][]any) *mockRows {
	return &mockRows{data: data, current: -1}
}

func (m *mockRows) Next() bool {
	m.current++
	return m.current < len(m.data)
}

func (m *mockRows) Scan(dest ...any) error {
	if m.current < 0 || m.current >= len(m.data) {
		return nil
	}
	row := m.data[m.current]
	for i := 0; i < len(row) && i < len(dest); i++ {
		if err := setDest(dest[i], row[i]); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockRows) Close() error { return nil }

func (m *mockRows) Err() error { return m.err }

// setDest assigns a source value to a destination pointer via reflection. It
// supports *string, *int64, *uint64, *float64, *[]float64, *time.Time and *any.
//
// A non-convertible pair is reported as an error rather than silently skipped,
// so tests cannot pass with scan destinations the real driver would reject.
// 通过反射向目标指针赋值，支持上述标量、切片、时间和接口指针。类型不可转换时报错，避免测试通过而真实驱动拒绝扫描。
func setDest(dest, src any) error {
	dv := reflect.ValueOf(dest)
	if dv.Kind() != reflect.Ptr {
		return fmt.Errorf("mock: scan destination %T is not a pointer", dest)
	}
	elem := dv.Elem()
	if src == nil {
		// Leave zero value for nil sources.
		// 源为 nil 时保留零值。
		return nil
	}
	sv := reflect.ValueOf(src)

	// *any: set the interface value directly.
	// 目标为任意接口指针时直接设置接口值。
	if elem.Kind() == reflect.Interface {
		elem.Set(sv)
		return nil
	}
	if sv.Type().ConvertibleTo(elem.Type()) {
		elem.Set(sv.Convert(elem.Type()))
		return nil
	}
	return fmt.Errorf("mock: converting %s to %s is unsupported", sv.Type(), elem.Type())
}
