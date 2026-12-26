package store_test

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func TestNormalize(t *testing.T) {
	fields := store.MetadataSchema{
		{Key: "id", Name: "ID", Type: store.FieldTypeInteger, Required: true},
		{Key: "time", Name: "Time", Type: store.FieldTypeDateTime},
		{Key: "open", Name: "Open", Type: store.FieldTypeBoolean, Default: false},
		{Key: "tags", Name: "Tags", Type: store.FieldTypeString, Multiple: true},
	}
	if err := fields.Validate(); err != nil {
		t.Fatal(err)
	}
	input := store.Metadata{
		"id":   json.Number("9223372036854775807"),
		"time": "2024-02-29T09:00:00+08:00",
		"tags": []string{"a"},
	}
	got, err := fields.Normalize(input, true)
	if err != nil || got["id"] != int64(math.MaxInt64) ||
		got["time"] != "2024-02-29T01:00:00.000000000Z" || got["open"] != false {
		t.Fatal(got, err)
	}
	got["tags"].([]any)[0] = "changed"
	if input["tags"].([]string)[0] != "a" {
		t.Fatal("修改返回值不应影响输入数组")
	}
	got, err = fields.Normalize(input, false)
	if err != nil || got["open"] != nil {
		t.Fatal("更新时不应重新填入默认值", got, err)
	}
	for _, invalid := range []store.Metadata{
		{},
		{"id": 1.2},
		{"id": float64(1 << 53)},
		{"id": json.Number("9223372036854775808")},
		{"id": 1, "tags": []any{"a", 1}},
		{"id": 1, "tags": nil},
		{"id": 1, "unknown": true},
		{"id": 1, "time": "2023-02-29"},
	} {
		if _, err := fields.Normalize(invalid, true); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("应拒绝元数据 %v，实际错误为 %v", invalid, err)
		}
	}
}

func TestNumericFields(t *testing.T) {
	integer := store.FieldDefinition{Type: store.FieldTypeInteger}
	number := store.FieldDefinition{Type: store.FieldTypeNumber}
	for _, input := range []any{uint64(math.MaxInt64), json.Number("9223372036854775807")} {
		if got, err := integer.Scalar(input); err != nil || got != int64(math.MaxInt64) {
			t.Errorf("整数 %v 转换为 %v，错误 %v", input, got, err)
		}
	}
	for _, input := range []any{float32(0.1), float64(0.1), json.Number("0.1")} {
		if got, err := number.Scalar(input); err != nil || got != 0.1 {
			t.Errorf("数值 %v 转换为 %v，错误 %v", input, got, err)
		}
	}
	for _, input := range []any{"1", math.Inf(1), math.NaN()} {
		if _, err := number.Scalar(input); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("应拒绝数值 %v，实际错误为 %v", input, err)
		}
	}
}

func TestSchema(t *testing.T) {
	field := store.FieldDefinition{Key: "key", Name: "Field", Type: store.FieldTypeString}
	for _, schema := range []store.MetadataSchema{
		{field, field},
		{{Key: "bad.key", Name: "F", Type: store.FieldTypeString}},
		{{Key: "a", Name: "F", Type: store.FieldTypeDate, Default: "2023-02-29"}},
		{{Key: "a", Name: "F", Type: store.FieldTypeInteger, Multiple: true, Sortable: true}},
		{{Key: "n", Name: "N", Type: store.FieldTypeNumber, Default: math.NaN()}},
	} {
		if !errors.Is(schema.Validate(), store.ErrInvalid) {
			t.Errorf("应拒绝字段定义 %+v", schema)
		}
	}
}
