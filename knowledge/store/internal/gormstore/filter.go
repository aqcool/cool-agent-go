package gormstore

import (
	"encoding/json"
	"reflect"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

type dialect string

// 字段定义使用原始键名，查询条件中的 metadata. 前缀由查询层处理。
func metadataField(schema store.MetadataSchema, key string) (store.FieldDefinition, bool) {
	for _, field := range schema {
		if field.Key == key {
			return field, true
		}
	}
	return store.FieldDefinition{}, false
}

func mysqlJSONField(key string) string {
	key = strings.ReplaceAll(key, "'", "''")
	return "JSON_EXTRACT(metadata, '$." + strings.ReplaceAll(key, `\`, `\\`) + "')"
}

// 不同库的同名字段可能类型不同。转换前先检查 JSON 类型，避免把字符串或数组当成数字。
func (d dialect) metadataScalarSQL(field store.FieldDefinition) string {
	if d == "mysql" {
		expr := mysqlJSONField(field.Key)
		types := "'STRING'"
		switch field.Type {
		case store.FieldTypeInteger, store.FieldTypeNumber:
			types = "'INTEGER','UNSIGNED INTEGER','DOUBLE','DECIMAL'"
		case store.FieldTypeBoolean:
			types = "'BOOLEAN'"
		}
		return "CASE WHEN JSON_TYPE(" + expr + ") IN (" + types + ") THEN " + expr + " END"
	}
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

func (d dialect) metadataFilter(schema store.MetadataSchema, condition *searchfilter.UniversalFilterCondition, depth int) (predicate, error) {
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
		return d.fieldFilter(field, operator, condition.Value)
	}

	children, ok := condition.Value.([]*searchfilter.UniversalFilterCondition)
	if !ok || len(children) == 0 || condition.Field != "" {
		return predicate{}, invalid("logical condition")
	}
	var parts []string
	var args []any
	for _, child := range children {
		filter, err := d.metadataFilter(schema, child, depth+1)
		if err != nil {
			return predicate{}, err
		}
		parts = append(parts, filter.sql)
		args = append(args, filter.args...)
	}
	return predicate{sql: "(" + strings.Join(parts, " "+operator+" ") + ")", args: args}, nil
}

func (d dialect) fieldFilter(field store.FieldDefinition, operator string, value any) (predicate, error) {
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
		return d.metadataContains(field, values)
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
	column := d.metadataScalarSQL(field)
	if d == "mysql" {
		// Retain JSON types for exact int64 comparisons. MySQL BETWEEN does not compare JSON values.
		for i, v := range values {
			raw, err := json.Marshal(v)
			if err != nil {
				return predicate{}, invalid("filter value")
			}
			values[i] = string(raw)
		}
		if operator == searchfilter.OperatorBetween {
			comparison = " >= ? AND " + column + " <= ?"
		}
		comparison = strings.ReplaceAll(comparison, "?", "CAST(? AS JSON)")
	}
	return predicate{sql: "(" + column + comparison + ")", args: values}, nil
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

// Matching any element is sufficient for multi-valued fields.
func (d dialect) metadataContains(field store.FieldDefinition, values []any) (predicate, error) {
	if d == "mysql" {
		raw, err := json.Marshal(values)
		if err != nil {
			return predicate{}, invalid("filter value")
		}
		args := []any{string(raw)}
		if field.Multiple {
			// An old scalar must not match an array field after a schema change.
			column := mysqlJSONField(field.Key)
			return predicate{sql: "(JSON_TYPE(" + column + ") = 'ARRAY' AND JSON_OVERLAPS(" + column + ", ?))", args: args}, nil
		}
		return predicate{sql: "JSON_OVERLAPS(" + d.metadataScalarSQL(field) + ", ?)", args: args}, nil
	}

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
