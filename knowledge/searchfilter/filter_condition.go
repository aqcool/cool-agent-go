// Package searchfilter provides search and filter functionality for cool-agent-go.
// 为框架提供搜索和过滤功能。
package searchfilter

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// OperatorAnd is the "and" operator.
	// 逻辑与运算符。
	OperatorAnd = "and"

	// OperatorOr is the "or" operator.
	// 逻辑或运算符。
	OperatorOr = "or"

	// OperatorEqual is the "equal" operator.
	// 等于运算符。
	OperatorEqual = "eq"

	// OperatorNotEqual is the "not equal" operator.
	// 不等于运算符。
	OperatorNotEqual = "ne"

	// OperatorGreaterThan is the "greater than" operator.
	// 大于运算符。
	OperatorGreaterThan = "gt"

	// OperatorGreaterThanOrEqual is the "greater than or equal" operator.
	// 大于等于运算符。
	OperatorGreaterThanOrEqual = "gte"

	// OperatorLessThan is the "less than" operator.
	// 小于运算符。
	OperatorLessThan = "lt"

	// OperatorLessThanOrEqual is the "less than or equal" operator.
	// 小于等于运算符。
	OperatorLessThanOrEqual = "lte"

	// OperatorIn is the "in" operator.
	// 属于集合运算符。
	OperatorIn = "in"

	// OperatorNotIn is the "not in" operator.
	// 不属于集合运算符。
	OperatorNotIn = "not in"

	// OperatorLike is the "contains" operator.
	// 包含运算符。
	OperatorLike = "like"

	// OperatorNotLike is the "not contains" operator.
	// 不包含运算符。
	OperatorNotLike = "not like"

	// OperatorBetween is the "between" operator.
	// 区间运算符。
	OperatorBetween = "between"
)

// Converter is an interface for converting universal filter conditions to specific query formats.
// 定义将通用过滤条件转换为特定查询格式的接口。
type Converter[T any] interface {
	// Convert converts a universal filter condition to a specific query format.
	// 将通用过滤条件转换为特定查询格式。
	Convert(condition *UniversalFilterCondition) (T, error)
}

// UniversalFilterCondition represents a single condition for a search filter.
// 表示单个搜索过滤条件。
type UniversalFilterCondition struct {
	// Field is the metadata field to filter on.
	// Required for comparison operators, not used for logical operators (and/or).
	// 待过滤的元数据字段；比较运算必填，逻辑运算不使用。
	Field string `json:"field,omitempty" description:"The metadata field to filter on. Use it for comparison operators and ignore it for logical operators and or." desc:"字段名称"`

	// Operator is the comparison or logical operator.
	// Comparison operators: eq, ne, gt, gte, lt, lte, in, not in, like, not like, between
	// Logical operators: and, or
	// 指定比较或逻辑运算符，支持大小比较、集合、模式、区间及与或运算。
	Operator string `json:"operator,omitempty" description:"The operator to use. Valid values are eq ne gt gte lt lte in not in like not like between and or." jsonschema:"enum=eq,enum=ne,enum=gt,enum=gte,enum=lt,enum=lte,enum=in,enum=not in,enum=like,enum=not like,enum=between,enum=and,enum=or" desc:"运算符"`

	// Value is the value to compare against or sub-conditions for logical operators.
	// For comparison operators: single value, array for "in"/"not in"/"between"
	// For logical operators (and/or): array of UniversalFilterCondition objects
	// 比较时使用单值，集合或区间运算使用数组；逻辑运算使用子条件数组。
	Value any `json:"value,omitempty" description:"Comparison value for eq ne gt gte lt lte. Use an array for in not in between. Use an array of nested filter conditions for and or." desc:"比较值"`
}

// UnmarshalJSON implements custom JSON unmarshaling for UniversalFilterCondition.
// This handles the recursive structure where Value can be []*UniversalFilterCondition for logical operators.
// 自定义 JSON 解码，递归处理逻辑运算符对应的子条件指针切片。
func (c *UniversalFilterCondition) UnmarshalJSON(data []byte) error {
	// Use an auxiliary struct to avoid infinite recursion
	// 使用辅助结构体避免无限递归。
	type Alias struct {
		Field    string `json:"field,omitempty" desc:"字段名称"`
		Operator string `json:"operator" desc:"运算符"`
		Value    any    `json:"value,omitempty" desc:"比较值"`
	}

	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	c.Field = aux.Field
	c.Operator = strings.ToLower(aux.Operator)

	// Handle logical operators (and/or) - Value should be []*UniversalFilterCondition
	// 处理逻辑与、或，值应为子条件指针切片。
	if c.Operator == OperatorAnd || c.Operator == OperatorOr {
		// Value can be an array of conditions
		// 值可以是条件数组。
		valueSlice, ok := aux.Value.([]any)
		if !ok {
			return fmt.Errorf("logical operator %s requires an array of conditions", c.Operator)
		}

		conditions := make([]*UniversalFilterCondition, 0, len(valueSlice))
		for i, v := range valueSlice {
			// Re-marshal and unmarshal to convert map[string]any to UniversalFilterCondition
			// 重新编码再解码，将映射转为通用过滤条件。
			condBytes, err := json.Marshal(v)
			if err != nil {
				return fmt.Errorf("failed to marshal condition at index %d: %w", i, err)
			}

			var cond UniversalFilterCondition
			if err := json.Unmarshal(condBytes, &cond); err != nil {
				return fmt.Errorf("failed to unmarshal condition at index %d: %w", i, err)
			}
			conditions = append(conditions, &cond)
		}
		c.Value = conditions
	} else {
		// For comparison operators, keep the value as-is
		// 比较运算保留原值。
		c.Value = aux.Value
	}

	return nil
}

// MarshalJSON implements custom JSON marshaling for UniversalFilterCondition.
// 自定义通用过滤条件的 JSON 编码。
func (c *UniversalFilterCondition) MarshalJSON() ([]byte, error) {
	type Alias struct {
		Field    string `json:"field,omitempty" desc:"字段名称"`
		Operator string `json:"operator" desc:"运算符"`
		Value    any    `json:"value,omitempty" desc:"比较值"`
	}

	return json.Marshal(&Alias{
		Field:    c.Field,
		Operator: c.Operator,
		Value:    c.Value,
	})
}
