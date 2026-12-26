package clickhouse

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

func TestBuildFilterExprOperators(t *testing.T) {
	allowed := map[string]struct{}{"category": {}, "score": {}, "tags": {}, "price": {}}
	tests := []struct {
		name string                                 `desc:"测试用例名称"`
		cond *searchfilter.UniversalFilterCondition `desc:"过滤条件"`
		want string                                 `desc:"预期结果"`
	}{
		{"eq", searchfilter.Equal("category", "news"), "category = 'news'"},
		{"ne", searchfilter.NotEqual("category", "news"), "category != 'news'"},
		{"gt", searchfilter.GreaterThan("score", 10), "score > 10"},
		{"gte", searchfilter.GreaterThanOrEqual("score", 10), "score >= 10"},
		{"lt", searchfilter.LessThan("score", 10), "score < 10"},
		{"lte", searchfilter.LessThanOrEqual("score", 10), "score <= 10"},
		{"in", searchfilter.In("category", "a", "b"), "category IN ('a', 'b')"},
		{"not in", searchfilter.NotIn("category", "a", "b"), "category NOT IN ('a', 'b')"},
		{"like", searchfilter.Like("category", "ne%"), "category LIKE 'ne%'"},
		{"not like", searchfilter.NotLike("category", "ne%"), "category NOT LIKE 'ne%'"},
		{"between", searchfilter.Between("price", 1, 10), "price BETWEEN 1 AND 10"},
		{
			"and",
			searchfilter.And(searchfilter.Equal("category", "news"), searchfilter.GreaterThan("score", 10)),
			"(category = 'news') AND (score > 10)",
		},
		{
			"or",
			searchfilter.Or(searchfilter.Equal("category", "news"), searchfilter.Equal("category", "sports")),
			"(category = 'news') OR (category = 'sports')",
		},
		{
			"and single",
			searchfilter.And(searchfilter.Equal("category", "news")),
			"(category = 'news')",
		},
		{
			// A nested OR must stay grouped when it is the only subcondition,
			// otherwise an AND-appending caller would widen the row set.
			// 单个嵌套 OR 也须保留分组，避免追加 AND 时扩大匹配范围。
			"and single nested or",
			searchfilter.And(searchfilter.Or(
				searchfilter.Equal("category", "news"),
				searchfilter.Equal("category", "sports"),
			)),
			"((category = 'news') OR (category = 'sports'))",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildFilterExpr(tt.cond, allowed)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBuildFilterExprErrors(t *testing.T) {
	allowed := map[string]struct{}{"category": {}}

	// Every filter validation failure is matchable through ErrInvalidFilter.
	// Field not allowed.
	// 过滤校验失败均可匹配统一错误，此处字段不在允许列表中。
	_, err := buildFilterExpr(searchfilter.Equal("notallowed", "x"), allowed)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidFilter)
	assert.ErrorIs(t, err, errFieldNotAllowed)

	// Invalid field name.
	// 字段名无效。
	_, err = buildFilterExpr(searchfilter.Equal("bad name", "x"), allowed)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidFilter)
	assert.ErrorIs(t, err, errFieldNameInvalid)

	// Empty IN array.
	// IN 数组为空。
	_, err = buildFilterExpr(searchfilter.In("category"), allowed)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidFilter)
	assert.ErrorIs(t, err, errEmptyValueArray)

	// Unknown operator.
	// 未知运算符。
	_, err = buildFilterExpr(&searchfilter.UniversalFilterCondition{Operator: "??", Field: "category"}, allowed)
	require.Error(t, err)

	// Between with a non-2-element array.
	// 区间数组元素数不是 2。
	_, err = buildFilterExpr(&searchfilter.UniversalFilterCondition{
		Operator: searchfilter.OperatorBetween, Field: "category", Value: []any{"x"},
	}, allowed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "2-element")

	// nil condition yields empty.
	// nil 条件返回空串。
	got, err := buildFilterExpr(nil, allowed)
	require.NoError(t, err)
	assert.Equal(t, "", got)
}

func TestBuildFilterExprNilValue(t *testing.T) {
	allowed := map[string]struct{}{"category": {}}
	_, err := buildFilterExpr(searchfilter.Equal("category", nil), allowed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must not be nil")
}

func TestFormatLiteral(t *testing.T) {
	tests := []struct {
		in   any    `desc:"输入值"`
		want string `desc:"预期结果"`
	}{
		{"hello", "'hello'"},
		{"o'brien", "'o''brien'"},
		{true, "true"},
		{false, "false"},
		{int(42), "42"},
		{int64(42), "42"},
		{uint64(42), "42"},
		{float64(3.14), "3.14"},
		{float32(1.5), "1.5"},
	}
	for _, tt := range tests {
		got, err := formatLiteral(tt.in)
		require.NoError(t, err)
		assert.Equal(t, tt.want, got)
	}

	_, err := formatLiteral(struct{}{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported filter literal type")
}

func TestQuoteString(t *testing.T) {
	tests := []struct {
		in   string `desc:"输入值"`
		want string `desc:"预期结果"`
	}{
		{"hello", "'hello'"},
		{"o'brien", "'o''brien'"},
		{"", "''"},
		// Backslash must be escaped first, otherwise it can escape a following
		// single quote and break out of the literal.
		// 须先转义反斜杠，否则可能转义后续单引号并突破字面量边界。
		{`a\b`, `'a\\b'`},
		{`a\'`, `'a\\'''`},
		// SQL injection attempt with adjacent backslash + quote is neutralized.
		// 阻止利用相邻反斜杠和引号的 SQL 注入。
		{`a\' OR 1=1 --`, `'a\\'' OR 1=1 --'`},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, quoteString(tt.in))
	}
}

func TestMetadataMapToExpr(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	vs.option.filterFields = []FilterFieldSpec{{Name: "category", Type: FilterFieldString}}

	got, err := vs.metadataMapToExpr(map[string]any{"category": "news", "name": "doc"})
	require.NoError(t, err)
	assert.Contains(t, got.sql, "category = 'news'")
	assert.Contains(t, got.sql, "name = 'doc'")
	assert.Nil(t, got.args, "metadata values are inlined as literals")

	// Empty map.
	// 空映射。
	got, err = vs.metadataMapToExpr(nil)
	require.NoError(t, err)
	assert.True(t, got.empty())

	// Not-allowed field.
	// 不允许的字段。
	_, err = vs.metadataMapToExpr(map[string]any{"notallowed": "x"})
	require.Error(t, err)
}

func TestAllowedFilterFields(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	vs.option.filterFields = []FilterFieldSpec{{Name: "category", Type: FilterFieldString}}
	allowed := vs.allowedFilterFields()
	assert.Contains(t, allowed, "name")
	assert.Contains(t, allowed, "content")
	assert.Contains(t, allowed, "created_at")
	assert.Contains(t, allowed, "updated_at")
	assert.Contains(t, allowed, "category")
}

func TestBuildFilterFromSearch(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	vs.option.filterFields = []FilterFieldSpec{
		{Name: "category", Type: FilterFieldString},
		{Name: "score", Type: FilterFieldInt64},
	}

	// nil filter.
	// 过滤器为 nil。
	got, err := vs.buildFilterFromSearch(nil)
	require.NoError(t, err)
	assert.True(t, got.empty())

	// Metadata + condition combined with AND.
	// 用 AND 合并元数据和条件。
	f := &vectorstore.SearchFilter{
		Metadata:        map[string]any{"category": "news"},
		FilterCondition: searchfilter.GreaterThan("score", 10),
	}
	got, err = vs.buildFilterFromSearch(f)
	require.NoError(t, err)
	assert.Contains(t, got.sql, "category = 'news'")
	assert.Contains(t, got.sql, "score > 10")
}

// TestFormatLiteralTime asserts that time.Time is accepted for the built-in
// created_at and updated_at filter fields, which are exposed as filterable but
// are naturally supplied as time values.
// 验证内置创建和更新时间字段支持直接传入时间值过滤。
func TestFormatLiteralTime(t *testing.T) {
	// The literal is normalized to UTC so it does not depend on the caller's
	// location.
	// 时间字面量统一为 UTC，不依赖调用方时区。
	utc := time.Date(2026, 3, 4, 5, 6, 7, 890123000, time.UTC)
	got, err := formatLiteral(utc)
	require.NoError(t, err)
	assert.Equal(t, "toDateTime64('2026-03-04 05:06:07.890123', 6, 'UTC')", got)

	// A non-UTC value is converted, so both spellings compare equal.
	// 非 UTC 时间经转换后，两种表示应相等。
	cst := time.FixedZone("CST", 8*3600)
	got, err = formatLiteral(utc.In(cst))
	require.NoError(t, err)
	assert.Equal(t, "toDateTime64('2026-03-04 05:06:07.890123', 6, 'UTC')", got)

	// The built-in timestamp fields therefore accept equality and range filters.
	// 内置时间戳字段支持相等及区间过滤。
	vs := &VectorStore{option: defaultOptions}
	expr, err := buildFilterExpr(
		searchfilter.GreaterThanOrEqual("created_at", utc),
		vs.allowedFilterFields(),
	)
	require.NoError(t, err)
	assert.Equal(t, "created_at >= toDateTime64('2026-03-04 05:06:07.890123', 6, 'UTC')", expr)
}

func TestJoinAnd(t *testing.T) {
	assert.Equal(t, "", joinAnd())
	assert.Equal(t, "", joinAnd("", "  "))
	// A single clause keeps its parentheses so callers can AND-append safely.
	// 单个子句也保留括号以便安全追加 AND。
	assert.Equal(t, "(a = 1)", joinAnd("a = 1"))
	assert.Equal(t, "(a = 1) AND (b = 2)", joinAnd("a = 1", "b = 2"))
	// A top-level OR must stay parenthesized, otherwise AND would bind tighter
	// and widen the matched row set.
	// 顶层 OR 必须加括号，否则 AND 优先结合会扩大匹配范围。
	assert.Equal(t, "(a = 1 OR b = 2)", joinAnd("a = 1 OR b = 2"))
	assert.Equal(t,
		"(id IN ('x')) AND (a = 1 OR b = 2)",
		joinAnd("id IN ('x')", "a = 1 OR b = 2"),
	)
}
