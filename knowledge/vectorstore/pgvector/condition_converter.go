package pgvector

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/storage/postgres"
	"github.com/jackc/pgx/v5"
)

var comparisonOperators = map[string]string{
	searchfilter.OperatorEqual:              "=",
	searchfilter.OperatorNotEqual:           "!=",
	searchfilter.OperatorGreaterThan:        ">",
	searchfilter.OperatorGreaterThanOrEqual: ">=",
	searchfilter.OperatorLessThan:           "<",
	searchfilter.OperatorLessThanOrEqual:    "<=",
}

type condConvertResult struct {
	bindsMetadataKey bool   `desc:"是否绑定元数据键"`
	cond             string `desc:"过滤条件"`
	args             []any  `desc:"调用参数"`
}

// pgVectorConverter converts a filter condition to a postgres vector query.
// 将过滤条件转为 PostgreSQL 向量查询。
type pgVectorConverter struct {
	metadataFieldName string          `desc:"元数据字段名"`
	reservedColumns   map[string]bool `desc:"保留列名"`
}

// Load the connected server's keyword rules once per store. For example,
// system_user became reserved in PostgreSQL 16. Never share this map across stores.
// 每个存储只加载一次所连服务器的关键词规则，不跨实例共享；例如 system_user 从 PostgreSQL 16 起为保留字。
func newFilterConverter(ctx context.Context, client postgres.Client, metadataFieldName string) (*pgVectorConverter, error) {
	const query = "SELECT word FROM pg_catalog.pg_get_keywords() WHERE catcode IN ('R', 'T')"
	reserved := make(map[string]bool)
	err := client.Query(ctx, func(rows *sql.Rows) error {
		for rows.Next() {
			var word string
			if err := rows.Scan(&word); err != nil {
				return err
			}
			reserved[word] = true
		}
		return rows.Err()
	}, query)
	if err != nil {
		return nil, fmt.Errorf("pgvector load column keywords: %w", err)
	}
	if len(reserved) == 0 {
		return nil, fmt.Errorf("pgvector: empty server keyword list")
	}
	return &pgVectorConverter{metadataFieldName: metadataFieldName, reservedColumns: reserved}, nil
}

// Convert converts a filter condition to a postgres vector query filter.
// 将过滤条件转为 PostgreSQL 向量查询过滤器。
func (c *pgVectorConverter) Convert(cond *searchfilter.UniversalFilterCondition) (result *condConvertResult, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = fmt.Errorf("pgvector filter conversion failed")
			log.Errorf(log.PanicPrefix+" panic during pgvector filter conversion\n%s", debug.Stack())
		}
	}()

	return c.convertCondition(cond)
}

// Match one PostgreSQL identifier, including non-ASCII characters in UTF-8 names.
// 匹配单个 PostgreSQL 标识符，支持 UTF-8 名称中的非 ASCII 字符。
var (
	bareColumn   = regexp.MustCompile(`^[A-Za-z_\x{80}-\x{10FFFF}][A-Za-z_0-9$\x{80}-\x{10FFFF}]*$`)
	quotedColumn = regexp.MustCompile(`^"([^"]|"")+"$`)
)

// filterColumn returns a quoted column for a condition format string.
// 返回用于条件格式串的带引号列名。
func (c *pgVectorConverter) filterColumn(name string) (string, error) {
	if !utf8.ValidString(name) || strings.IndexByte(name, 0) >= 0 {
		return "", fmt.Errorf("invalid filter column")
	}
	switch {
	case bareColumn.MatchString(name):
		// PostgreSQL folds only ASCII capitals in UTF-8 identifiers.
		// PostgreSQL 对 UTF-8 标识符只将 ASCII 大写字母转为小写。
		name = strings.Map(func(r rune) rune {
			if r >= 'A' && r <= 'Z' {
				return r + ('a' - 'A')
			}
			return r
		}, name)
		// Implicitly quoting a keyword could change its meaning.
		// 隐式为关键词加引号可能改变含义。
		if c.reservedColumns[name] {
			return "", fmt.Errorf("reserved filter column requires double quotes")
		}
	case quotedColumn.MatchString(name):
		name = strings.ReplaceAll(name[1:len(name)-1], `""`, `"`)
	default:
		return "", fmt.Errorf("expected a single filter column")
	}
	// The builder formats parameter indexes after combining the conditions.
	// 构建器在合并条件后才格式化参数序号。
	return strings.ReplaceAll(pgx.Identifier{name}.Sanitize(), "%", "%%"), nil
}

func (c *pgVectorConverter) convertFieldName(field string) (*condConvertResult, error) {
	if field == "" {
		return nil, fmt.Errorf("field is empty")
	}
	key, metadata := strings.CutPrefix(field, source.MetadataFieldPrefix)
	if metadata {
		if !utf8.ValidString(key) || strings.IndexByte(key, 0) >= 0 {
			return nil, fmt.Errorf("invalid metadata key")
		}
		field = c.metadataFieldName
	}
	column, err := c.filterColumn(field)
	if err != nil {
		return nil, err
	}
	if metadata {
		// Bind a single text key, including an empty key or one containing dots.
		// 绑定单个文本键，包括空键或含点号的键。
		return &condConvertResult{cond: column + " ->> ($%d::text)", args: []any{key}, bindsMetadataKey: true}, nil
	}
	return &condConvertResult{cond: column}, nil
}

func (c *pgVectorConverter) convertCondition(cond *searchfilter.UniversalFilterCondition) (*condConvertResult, error) {
	if cond == nil {
		return nil, fmt.Errorf("nil condition")
	}

	switch cond.Operator {
	case searchfilter.OperatorAnd, searchfilter.OperatorOr:
		return c.buildLogicalCondition(cond)
	case searchfilter.OperatorEqual, searchfilter.OperatorNotEqual,
		searchfilter.OperatorGreaterThan, searchfilter.OperatorGreaterThanOrEqual,
		searchfilter.OperatorLessThan, searchfilter.OperatorLessThanOrEqual:
		return c.buildComparisonCondition(cond)
	case searchfilter.OperatorIn, searchfilter.OperatorNotIn:
		return c.buildInCondition(cond)
	case searchfilter.OperatorLike, searchfilter.OperatorNotLike:
		return c.buildLikeCondition(cond)
	case searchfilter.OperatorBetween:
		return c.buildBetweenCondition(cond)
	default:
		return nil, fmt.Errorf("unsupported operation: %s", cond.Operator)
	}
}

func (c *pgVectorConverter) buildInCondition(cond *searchfilter.UniversalFilterCondition) (*condConvertResult, error) {
	field, err := c.convertFieldName(cond.Field)
	if err != nil {
		return nil, err
	}

	value := reflect.ValueOf(cond.Value)
	if value.Kind() != reflect.Slice || value.Len() <= 0 {
		return nil, fmt.Errorf("in operator value must be a slice with at least one value: %v", cond.Value)
	}

	itemNum := value.Len()
	field.args = slices.Grow(field.args, itemNum)
	args := make([]string, 0, itemNum)
	for i := 0; i < itemNum; i++ {
		field.args = append(field.args, value.Index(i).Interface())
		args = append(args, "$%d")
	}
	field.cond = fmt.Sprintf(`%s %s (%s)`, field.cond, strings.ToUpper(cond.Operator), strings.Join(args, ", "))
	return field, nil
}

func (c *pgVectorConverter) buildLogicalCondition(cond *searchfilter.UniversalFilterCondition) (*condConvertResult, error) {
	conds, ok := cond.Value.([]*searchfilter.UniversalFilterCondition)
	if !ok {
		return nil, fmt.Errorf("invalid logical condition: value must be of type []*searchfilter.UniversalFilterCondition: %v", cond.Value)
	}
	var condResult *condConvertResult
	for _, child := range conds {
		childFilter, err := c.convertCondition(child)
		if err != nil {
			return nil, err
		}
		if childFilter == nil || childFilter.cond == "" {
			return nil, fmt.Errorf("empty child filter")
		}
		if condResult == nil {
			condResult = childFilter
			continue
		}

		condResult.cond = fmt.Sprintf("(%s) %s (%s)", condResult.cond, strings.ToUpper(cond.Operator), childFilter.cond)
		condResult.args = append(condResult.args, childFilter.args...)
		condResult.bindsMetadataKey = condResult.bindsMetadataKey || childFilter.bindsMetadataKey
	}

	if condResult == nil {
		return nil, fmt.Errorf("empty logical condition")
	}

	return condResult, nil
}

func (c *pgVectorConverter) buildComparisonCondition(cond *searchfilter.UniversalFilterCondition) (*condConvertResult, error) {
	operator, ok := comparisonOperators[cond.Operator]
	if !ok {
		return nil, fmt.Errorf("unsupported comparison operator: %s", cond.Operator)
	}

	field, err := c.convertFieldName(cond.Field)
	if err != nil {
		return nil, err
	}

	field.cond += " " + operator + " $%d"
	field.args = append(field.args, cond.Value)
	return field, nil
}

func (c *pgVectorConverter) buildLikeCondition(cond *searchfilter.UniversalFilterCondition) (*condConvertResult, error) {
	field, err := c.convertFieldName(cond.Field)
	if err != nil {
		return nil, err
	}
	if cond.Value == nil || reflect.TypeOf(cond.Value).Kind() != reflect.String {
		return nil, fmt.Errorf("like operator value must be a string: %v", cond.Value)
	}

	field.cond += " " + strings.ToUpper(cond.Operator) + " $%d"
	field.args = append(field.args, cond.Value)
	return field, nil
}

func (c *pgVectorConverter) buildBetweenCondition(cond *searchfilter.UniversalFilterCondition) (*condConvertResult, error) {
	field, err := c.convertFieldName(cond.Field)
	if err != nil {
		return nil, err
	}
	value := reflect.ValueOf(cond.Value)
	if value.Kind() != reflect.Slice || value.Len() != 2 {
		return nil, fmt.Errorf("between operator value must be a slice with two elements: %v", cond.Value)
	}

	args := append(field.args, value.Index(0).Interface())
	args = append(args, field.args...)
	field.args = append(args, value.Index(1).Interface())
	field.cond += " >= $%d AND " + field.cond + " <= $%d"
	return field, nil
}
