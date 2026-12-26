package sqlitevec

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

// promotedColumns lists the columns that are stored directly in the vec0 table
// and can be compared without going through the metadata index table.
// 列出直接存于 vec0 表、无须经元数据索引表即可比较的列。
var promotedColumns = map[string]bool{
	"id":         true,
	"name":       true,
	"content":    true,
	"created_at": true,
	"updated_at": true,
}

// sqlFragment holds a SQL condition fragment with its bound parameters.
// 保存 SQL 条件片段及绑定参数。
type sqlFragment struct {
	sql    string `desc:"待执行的 SQL"`
	params []any  `desc:"参数集合"`
}

// filterBuilder converts SearchFilter and UniversalFilterCondition into SQL
// WHERE clauses.
// 将搜索过滤器和通用过滤条件转为 SQL 过滤子句。
type filterBuilder struct {
	vecTable  string `desc:"向量表名"`
	metaTable string `desc:"元数据表名"`
}

func newFilterBuilder(vecTable, metaTable string) *filterBuilder {
	return &filterBuilder{
		vecTable:  vecTable,
		metaTable: metaTable,
	}
}

// buildFilterClauses converts a vectorstore.SearchFilter into SQL fragments.
// It returns a combined WHERE fragment and a list of bound parameters.
// 将搜索过滤器转为合并后的 WHERE 片段和绑定参数列表。
func (fb *filterBuilder) buildFilterClauses(
	ids []string,
	metadata map[string]any,
	cond *searchfilter.UniversalFilterCondition,
) (string, []any, error) {
	var parts []string
	var params []any

	// ID filter.
	// 标识过滤条件。
	if len(ids) > 0 {
		placeholders := make([]string, len(ids))
		for i, id := range ids {
			placeholders[i] = "?"
			params = append(params, id)
		}
		parts = append(parts, fmt.Sprintf("v.id IN (%s)", strings.Join(placeholders, ",")))
	}

	// Simple metadata filter (equality match).
	// 简单元数据等值过滤。
	for key, value := range metadata {
		frag := fb.buildEqualityFilter(key, value)
		parts = append(parts, frag.sql)
		params = append(params, frag.params...)
	}

	// Universal filter condition.
	// 通用过滤条件。
	if cond != nil {
		frag, err := fb.convertCondition(cond)
		if err != nil {
			return "", nil, err
		}
		if frag.sql != "" {
			parts = append(parts, frag.sql)
			params = append(params, frag.params...)
		}
	}

	if len(parts) == 0 {
		return "", nil, nil
	}
	return strings.Join(parts, " AND "), params, nil
}

// buildEqualityFilter generates an equality condition for a given key.
// 为指定键生成等值条件。
func (fb *filterBuilder) buildEqualityFilter(key string, value any) sqlFragment {
	col := fb.resolveColumn(key)
	if col != "" {
		return sqlFragment{
			sql:    fmt.Sprintf("v.%s = ?", col),
			params: []any{value},
		}
	}

	// Metadata key — use EXISTS subquery on the metadata index table.
	// 元数据键使用索引表上的 EXISTS 子查询。
	metaKey := stripMetadataPrefix(key)
	return fb.metadataExistsEq(metaKey, value)
}

// metadataExistsEq builds an EXISTS subquery checking a metadata key equals
// the given value using the appropriate typed column.
// 以相应类型列构造 EXISTS 子查询，检查元数据键是否等于给定值。
func (fb *filterBuilder) metadataExistsEq(key string, value any) sqlFragment {
	col, param := typedMetadataColumn(value)
	sql := fmt.Sprintf(
		`EXISTS (SELECT 1 FROM %s m WHERE m.doc_id = v.id AND m.key = ? AND m.%s = ?)`,
		fb.metaTable, col,
	)
	return sqlFragment{sql: sql, params: []any{key, param}}
}

// convertCondition recursively converts a UniversalFilterCondition into SQL.
// 递归将通用过滤条件转为 SQL。
func (fb *filterBuilder) convertCondition(cond *searchfilter.UniversalFilterCondition) (sqlFragment, error) {
	if cond == nil {
		return sqlFragment{}, nil
	}

	switch cond.Operator {
	case searchfilter.OperatorAnd, searchfilter.OperatorOr:
		return fb.convertLogical(cond)
	case searchfilter.OperatorEqual, searchfilter.OperatorNotEqual,
		searchfilter.OperatorGreaterThan, searchfilter.OperatorGreaterThanOrEqual,
		searchfilter.OperatorLessThan, searchfilter.OperatorLessThanOrEqual:
		return fb.convertComparison(cond)
	case searchfilter.OperatorIn, searchfilter.OperatorNotIn:
		return fb.convertIn(cond)
	case searchfilter.OperatorLike, searchfilter.OperatorNotLike:
		return fb.convertLike(cond)
	case searchfilter.OperatorBetween:
		return fb.convertBetween(cond)
	default:
		return sqlFragment{}, fmt.Errorf("unsupported operator: %s", cond.Operator)
	}
}

// convertLogical handles AND / OR operators.
// 处理逻辑与、或运算。
func (fb *filterBuilder) convertLogical(cond *searchfilter.UniversalFilterCondition) (sqlFragment, error) {
	children, ok := cond.Value.([]*searchfilter.UniversalFilterCondition)
	if !ok {
		return sqlFragment{}, fmt.Errorf("logical operator %s: value must be []*UniversalFilterCondition", cond.Operator)
	}

	var parts []string
	var params []any
	for _, child := range children {
		frag, err := fb.convertCondition(child)
		if err != nil {
			return sqlFragment{}, err
		}
		if frag.sql != "" {
			parts = append(parts, "("+frag.sql+")")
			params = append(params, frag.params...)
		}
	}

	if len(parts) == 0 {
		return sqlFragment{}, nil
	}

	op := " AND "
	if cond.Operator == searchfilter.OperatorOr {
		op = " OR "
	}
	return sqlFragment{
		sql:    "(" + strings.Join(parts, op) + ")",
		params: params,
	}, nil
}

// convertComparison handles eq, ne, gt, gte, lt, lte operators.
// 处理等于、不等于及大小比较。
func (fb *filterBuilder) convertComparison(cond *searchfilter.UniversalFilterCondition) (sqlFragment, error) {
	if cond.Field == "" {
		return sqlFragment{}, fmt.Errorf("comparison operator %s: field is required", cond.Operator)
	}

	sqlOp := comparisonSQLOp(cond.Operator)

	col := fb.resolveColumn(cond.Field)
	if col != "" {
		return sqlFragment{
			sql:    fmt.Sprintf("v.%s %s ?", col, sqlOp),
			params: []any{cond.Value},
		}, nil
	}

	// Metadata path.
	// 元数据路径。
	metaKey := stripMetadataPrefix(cond.Field)
	typedCol, param := typedMetadataColumn(cond.Value)
	sql := fmt.Sprintf(
		`EXISTS (SELECT 1 FROM %s m WHERE m.doc_id = v.id AND m.key = ? AND m.%s %s ?)`,
		fb.metaTable, typedCol, sqlOp,
	)
	return sqlFragment{sql: sql, params: []any{metaKey, param}}, nil
}

// convertIn handles IN / NOT IN operators.
// 处理集合包含及排除运算。
func (fb *filterBuilder) convertIn(cond *searchfilter.UniversalFilterCondition) (sqlFragment, error) {
	if cond.Field == "" {
		return sqlFragment{}, fmt.Errorf("in operator: field is required")
	}

	rv := reflect.ValueOf(cond.Value)
	if rv.Kind() != reflect.Slice || rv.Len() == 0 {
		return sqlFragment{}, fmt.Errorf("in operator: value must be a non-empty slice")
	}

	placeholders := make([]string, rv.Len())
	var params []any
	for i := 0; i < rv.Len(); i++ {
		placeholders[i] = "?"
		params = append(params, rv.Index(i).Interface())
	}
	inList := strings.Join(placeholders, ",")

	not := ""
	if cond.Operator == searchfilter.OperatorNotIn {
		not = "NOT "
	}

	col := fb.resolveColumn(cond.Field)
	if col != "" {
		return sqlFragment{
			sql:    fmt.Sprintf("v.%s %sIN (%s)", col, not, inList),
			params: params,
		}, nil
	}

	// Metadata path.
	// 元数据路径。
	metaKey := stripMetadataPrefix(cond.Field)
	typedCol, _ := typedMetadataColumn(rv.Index(0).Interface())
	allParams := []any{metaKey}
	for i := 0; i < rv.Len(); i++ {
		_, param := typedMetadataColumn(rv.Index(i).Interface())
		allParams = append(allParams, param)
	}
	existsNot := "EXISTS"
	if cond.Operator == searchfilter.OperatorNotIn {
		existsNot = "NOT EXISTS"
	}
	sql := fmt.Sprintf(
		`%s (SELECT 1 FROM %s m WHERE m.doc_id = v.id AND m.key = ? AND m.%s IN (%s))`,
		existsNot, fb.metaTable, typedCol, inList,
	)
	return sqlFragment{sql: sql, params: allParams}, nil
}

// convertLike handles LIKE / NOT LIKE operators.
// 处理模式匹配及排除运算。
func (fb *filterBuilder) convertLike(cond *searchfilter.UniversalFilterCondition) (sqlFragment, error) {
	if cond.Field == "" {
		return sqlFragment{}, fmt.Errorf("like operator: field is required")
	}

	not := ""
	if cond.Operator == searchfilter.OperatorNotLike {
		not = "NOT "
	}

	pattern := fmt.Sprintf("%%%v%%", cond.Value)

	col := fb.resolveColumn(cond.Field)
	if col != "" {
		return sqlFragment{
			sql:    fmt.Sprintf("v.%s %sLIKE ?", col, not),
			params: []any{pattern},
		}, nil
	}

	metaKey := stripMetadataPrefix(cond.Field)
	existsNot := "EXISTS"
	if cond.Operator == searchfilter.OperatorNotLike {
		existsNot = "NOT EXISTS"
	}
	sql := fmt.Sprintf(
		`%s (SELECT 1 FROM %s m WHERE m.doc_id = v.id AND m.key = ? AND m.value_text LIKE ?)`,
		existsNot, fb.metaTable,
	)
	return sqlFragment{sql: sql, params: []any{metaKey, pattern}}, nil
}

// convertBetween handles BETWEEN operators.
// 处理区间运算。
func (fb *filterBuilder) convertBetween(cond *searchfilter.UniversalFilterCondition) (sqlFragment, error) {
	if cond.Field == "" {
		return sqlFragment{}, fmt.Errorf("between operator: field is required")
	}

	rv := reflect.ValueOf(cond.Value)
	if rv.Kind() != reflect.Slice || rv.Len() != 2 {
		return sqlFragment{}, fmt.Errorf("between operator: value must be a slice of length 2")
	}
	low := rv.Index(0).Interface()
	high := rv.Index(1).Interface()

	col := fb.resolveColumn(cond.Field)
	if col != "" {
		return sqlFragment{
			sql:    fmt.Sprintf("v.%s BETWEEN ? AND ?", col),
			params: []any{low, high},
		}, nil
	}

	metaKey := stripMetadataPrefix(cond.Field)
	sql := fmt.Sprintf(
		`EXISTS (SELECT 1 FROM %s m WHERE m.doc_id = v.id AND m.key = ? AND m.value_num BETWEEN ? AND ?)`,
		fb.metaTable,
	)
	return sqlFragment{sql: sql, params: []any{metaKey, low, high}}, nil
}

// resolveColumn checks if the field maps to a promoted vec0 column.
// Returns the column name or empty string if metadata.
// 判断字段是否对应 vec0 直接存储列，元数据字段返回空串。
func (fb *filterBuilder) resolveColumn(field string) string {
	// An explicit metadata.* path must always target metadata storage,
	// even if the key name collides with a promoted vec0 column.
	// 显式元数据路径始终访问元数据，即使键名与 vec0 直接存储列冲突。
	if strings.HasPrefix(field, source.MetadataFieldPrefix) {
		return ""
	}

	// Strip "metadata." prefix — if the remaining key is a promoted column, use it.
	// 去掉元数据前缀后，若剩余键对应直接存储列则使用该列。
	raw := stripMetadataPrefix(field)
	if promotedColumns[raw] {
		return raw
	}
	// If the field has no prefix and is a promoted column, use it directly.
	// 无前缀且对应直接存储列时直接使用。
	if promotedColumns[field] {
		return field
	}
	return ""
}

// stripMetadataPrefix removes the "metadata." prefix if present.
// 移除已有的元数据前缀。
func stripMetadataPrefix(field string) string {
	return strings.TrimPrefix(field, source.MetadataFieldPrefix)
}

// typedMetadataColumn returns the appropriate column name and parameter
// for a metadata value based on its Go type.
// 按元数据值的 Go 类型返回相应列名和参数。
func typedMetadataColumn(value any) (string, any) {
	switch v := value.(type) {
	case bool:
		boolInt := int64(0)
		if v {
			boolInt = 1
		}
		return "value_bool", boolInt
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return "value_num", v
	case string:
		return "value_text", v
	default:
		return "value_text", fmt.Sprintf("%v", v)
	}
}

// comparisonSQLOp maps a searchfilter operator to a SQL comparison operator.
// 将过滤运算符映射为 SQL 比较运算符。
func comparisonSQLOp(op string) string {
	switch op {
	case searchfilter.OperatorEqual:
		return "="
	case searchfilter.OperatorNotEqual:
		return "!="
	case searchfilter.OperatorGreaterThan:
		return ">"
	case searchfilter.OperatorGreaterThanOrEqual:
		return ">="
	case searchfilter.OperatorLessThan:
		return "<"
	case searchfilter.OperatorLessThanOrEqual:
		return "<="
	default:
		return "="
	}
}
