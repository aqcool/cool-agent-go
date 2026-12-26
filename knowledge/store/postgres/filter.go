package postgres

import (
	"encoding/json"
	"reflect"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// 字段定义使用原始键名，查询条件中的 metadata. 前缀由查询层处理。
func metadataField(schema store.MetadataSchema, key string) (store.FieldDefinition, bool) {
	for _, field := range schema {
		if field.Key == key {
			return field, true
		}
	}
	return store.FieldDefinition{}, false
}

// 不同库的同名字段可能类型不同。转换前先检查 JSON 类型，避免把字符串或数组当成数字。
func metadataScalarSQL(field store.FieldDefinition) string {
	key := "'" + strings.ReplaceAll(field.Key, "'", "''") + "'"
	text := "(metadata ->> " + key + ")"
	switch field.Type {
	case store.FieldTypeInteger, store.FieldTypeNumber:
		return "CASE WHEN jsonb_typeof(metadata -> " + key + ") = 'number' THEN " + text + "::numeric END"
	case store.FieldTypeBoolean:
		return "CASE WHEN jsonb_typeof(metadata -> " + key + ") = 'boolean' THEN " + text + "::boolean END"
	default:
		return text + ` COLLATE "C"`
	}
}

type predicate struct {
	sql  string `desc:"参数化过滤条件"`
	args []any  `desc:"过滤条件绑定参数"`
}

func metadataFilter(schema store.MetadataSchema, condition *searchfilter.UniversalFilterCondition, depth int) (predicate, error) {
	if condition == nil || depth > 32 {
		return predicate{}, invalid("filter depth or missing condition")
	}
	operator := condition.Operator
	if operator != searchfilter.OperatorAnd && operator != searchfilter.OperatorOr {
		key, prefixed := strings.CutPrefix(condition.Field, "metadata.")
		field, found := metadataField(schema, key)
		if !prefixed || !found || !field.Filterable {
			return predicate{}, invalid("filter field")
		}
		return fieldFilter(field, operator, condition.Value)
	}

	children, ok := condition.Value.([]*searchfilter.UniversalFilterCondition)
	if !ok || len(children) == 0 || condition.Field != "" {
		return predicate{}, invalid("logical condition")
	}
	var parts []string
	var args []any
	for _, child := range children {
		filter, err := metadataFilter(schema, child, depth+1)
		if err != nil {
			return predicate{}, err
		}
		parts = append(parts, filter.sql)
		args = append(args, filter.args...)
	}
	return predicate{sql: "(" + strings.Join(parts, " "+operator+" ") + ")", args: args}, nil
}

func fieldFilter(field store.FieldDefinition, operator string, value any) (predicate, error) {
	var comparison string
	switch operator {
	case searchfilter.OperatorEqual, searchfilter.OperatorIn:
		if field.Multiple && operator == searchfilter.OperatorEqual {
			return predicate{}, store.ErrUnsupported
		}
		values, err := filterValues(field, operator, value)
		if err != nil {
			return predicate{}, err
		}
		return metadataContains(field, values)
	case searchfilter.OperatorBetween:
		comparison = " BETWEEN ? AND ?"
	case searchfilter.OperatorGreaterThan:
		comparison = " > ?"
	case searchfilter.OperatorGreaterThanOrEqual:
		comparison = " >= ?"
	case searchfilter.OperatorLessThan:
		comparison = " < ?"
	case searchfilter.OperatorLessThanOrEqual:
		comparison = " <= ?"
	default:
		return predicate{}, store.ErrUnsupported
	}

	values, err := filterValues(field, operator, value)
	if err != nil {
		return predicate{}, err
	}
	if field.Multiple || field.Type == store.FieldTypeString || field.Type == store.FieldTypeBoolean {
		return predicate{}, store.ErrUnsupported
	}
	return predicate{sql: "(" + metadataScalarSQL(field) + comparison + ")", args: values}, nil
}

// IN 和 BETWEEN 可接收不同类型的切片，每个元素按同一字段定义校验。
func filterValues(field store.FieldDefinition, operator string, value any) ([]any, error) {
	if operator != searchfilter.OperatorIn && operator != searchfilter.OperatorBetween {
		scalar, err := field.Scalar(value)
		if err != nil {
			return nil, err
		}
		return []any{scalar}, nil
	}

	operands := reflect.ValueOf(value)
	if operands.Kind() != reflect.Slice || operands.Len() == 0 {
		return nil, invalid("filter operands")
	}
	if operator == searchfilter.OperatorBetween && operands.Len() != 2 {
		return nil, invalid("filter operands")
	}
	values := make([]any, operands.Len())
	for i := range values {
		normalized, err := field.Scalar(operands.Index(i).Interface())
		if err != nil {
			return nil, err
		}
		values[i] = normalized
	}
	return values, nil
}

// 每个包含条件都能使用 JSONB GIN 索引。多值字段只要命中其中一个元素即可。
func metadataContains(field store.FieldDefinition, values []any) (predicate, error) {
	var parts []string
	var args []any
	for _, value := range values {
		if field.Multiple {
			value = []any{value}
		}
		raw, err := json.Marshal(store.Metadata{field.Key: value})
		if err != nil {
			return predicate{}, invalid("filter value")
		}
		parts = append(parts, "metadata @> ?::jsonb")
		args = append(args, string(raw))
	}
	return predicate{sql: "(" + strings.Join(parts, " OR ") + ")", args: args}, nil
}
