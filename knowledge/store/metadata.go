package store

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"time"
)

const (
	// FieldTypeString 表示字符串。
	FieldTypeString = "string"
	// FieldTypeInteger 表示有符号 64 位整数。
	FieldTypeInteger = "integer"
	// FieldTypeNumber 表示有限浮点数。
	FieldTypeNumber = "number"
	// FieldTypeBoolean 表示布尔值。
	FieldTypeBoolean = "boolean"
	// FieldTypeDate 表示不含时间的日期。
	FieldTypeDate = "date"
	// FieldTypeDateTime 表示带时区的日期时间。
	FieldTypeDateTime = "datetime"
)

// MetadataSchema 按显示顺序保存库内的元数据字段定义。
type MetadataSchema []FieldDefinition

// FieldDefinition 定义单个字段的类型、取值约束和查询能力。
type FieldDefinition struct {
	// Key 在库内唯一，格式为 [a-z][a-z0-9_]{0,63}，查询时写作 metadata.<key>。
	Key string `json:"key" desc:"字段键"`
	// Name 修改显示名称不会改变已保存的字段键。
	Name string `json:"name" desc:"字段显示名称"`
	// Type 支持 string、integer、number、boolean、date 和 datetime。
	Type string `json:"type" desc:"字段值类型"`
	// Multiple 开启后，字段值必须是由同一类型元素组成的数组。
	Multiple bool `json:"multiple" desc:"是否允许多值"`
	// Required 必填字段不允许缺失、空字符串或空数组。0 和 false 均为有效值。
	Required bool `json:"required" desc:"是否必填"`
	// Filterable 允许在过滤条件中使用此字段，实际索引由后端管理。
	Filterable bool `json:"filterable" desc:"是否允许过滤"`
	// Sortable 仅单值字段支持排序。
	Sortable bool `json:"sortable" desc:"是否允许排序"`
	// Default 仅创建时缺少该字段才应用默认值，nil 表示未配置。
	Default any `json:"default" desc:"创建知识时的默认值"`
}

// Metadata 按字段键保存动态元数据值。
type Metadata map[string]any

// MetadataPatch 只修改指定字段。Set 和 Unset 不能包含相同的键。
type MetadataPatch struct {
	// Set 只接受当前定义的字段，保留显式传入的零值。
	Set Metadata `json:"set" desc:"需要设置的字段及其值"`
	// Unset 可移除可选字段或已删除定义的历史值，不会重新填入默认值。
	Unset []string `json:"unset" desc:"需要移除的字段键列表"`
}

var fieldKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

// Validate 校验字段键、数据类型、多值约束及默认值。
func (schema MetadataSchema) Validate() error {
	seen := make(map[string]bool, len(schema))
	for _, field := range schema {
		if !fieldKey.MatchString(field.Key) || seen[field.Key] || field.Multiple && field.Sortable {
			return fmt.Errorf("%w: field definition %q", ErrInvalid, field.Key)
		}
		seen[field.Key] = true
		switch field.Type {
		case FieldTypeString, FieldTypeInteger, FieldTypeNumber, FieldTypeBoolean, FieldTypeDate, FieldTypeDateTime:
		default:
			return fmt.Errorf("%w: field type for %q", ErrInvalid, field.Key)
		}
		if field.Default != nil {
			if _, err := field.normalize(field.Default); err != nil {
				return err
			}
		}
	}
	return nil
}

// Scalar 校验单个字段值或查询参数。大整数请使用 int64 或 json.Number。
func (field FieldDefinition) Scalar(value any) (any, error) {
	switch field.Type {
	case FieldTypeString:
		if text, ok := value.(string); ok {
			return text, nil
		}
	case FieldTypeBoolean:
		if flag, ok := value.(bool); ok {
			return flag, nil
		}
	case FieldTypeInteger, FieldTypeNumber:
		if number, ok := field.parseNumber(value); ok {
			return number, nil
		}
	case FieldTypeDate, FieldTypeDateTime:
		text, ok := value.(string)
		if !ok {
			break
		}
		if field.Type == FieldTypeDate {
			if _, err := time.Parse(time.DateOnly, text); err == nil {
				return text, nil
			}
			break
		}
		if timestamp, err := time.Parse(time.RFC3339Nano, text); err == nil {
			// 固定精度的 UTC 字符串按 PostgreSQL 的 C 排序规则比较时保持时间顺序。
			return timestamp.UTC().Format("2006-01-02T15:04:05.000000000Z"), nil
		}
	}
	return nil, fmt.Errorf("%w: metadata.%s expects %s", ErrInvalid, field.Key, field.Type)
}

// 整数和 json.Number 直接按十进制解析，避免通过 float64 丢失精度。
func (field FieldDefinition) parseNumber(value any) (any, bool) {
	var text string
	switch number := value.(type) {
	case json.Number:
		text = number.String()
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		text = fmt.Sprint(number)
	case float32, float64:
		decimal := reflect.ValueOf(number).Float()
		if field.Type == FieldTypeInteger && math.Abs(decimal) >= 1<<53 {
			return nil, false
		}
		text = strconv.FormatFloat(decimal, 'f', -1, reflect.TypeOf(number).Bits())
	default:
		return nil, false
	}

	if field.Type == FieldTypeInteger {
		integer, err := strconv.ParseInt(text, 10, 64)
		return integer, err == nil
	}
	decimal, err := strconv.ParseFloat(text, 64)
	return decimal, err == nil && !math.IsNaN(decimal) && !math.IsInf(decimal, 0)
}

func (field FieldDefinition) normalize(value any) (any, error) {
	if !field.Multiple {
		if field.Required && value == "" {
			return nil, fmt.Errorf("%w: empty metadata.%s", ErrInvalid, field.Key)
		}
		return field.Scalar(value)
	}
	values := reflect.ValueOf(value)
	if values.Kind() != reflect.Slice || values.IsNil() || field.Required && values.Len() == 0 {
		return nil, fmt.Errorf("%w: metadata.%s expects an array", ErrInvalid, field.Key)
	}
	result := make([]any, values.Len())
	for i := range result {
		normalized, err := field.Scalar(values.Index(i).Interface())
		if err != nil {
			return nil, err
		}
		result[i] = normalized
	}
	return result, nil
}

// Normalize 按已校验的字段定义返回元数据副本。只在创建时填充默认值，更新时保留未设置的字段。
func (schema MetadataSchema) Normalize(input Metadata, defaults bool) (Metadata, error) {
	result := make(Metadata, len(input))
	for _, field := range schema {
		value, ok := input[field.Key]
		// 仅缺少字段时才使用默认值，显式传入的 0 和 false 都是有效值。
		if !ok && defaults && field.Default != nil {
			value, ok = field.Default, true
		}
		if !ok {
			if field.Required {
				return nil, fmt.Errorf("%w: missing metadata.%s", ErrInvalid, field.Key)
			}
			continue
		}
		normalized, err := field.normalize(value)
		if err != nil {
			return nil, err
		}
		result[field.Key] = normalized
	}
	for key := range input {
		if _, ok := result[key]; !ok {
			return nil, fmt.Errorf("%w: undefined metadata.%s", ErrInvalid, key)
		}
	}
	return result, nil
}
