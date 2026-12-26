package clickhouse

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/document"
)

func TestDocToRow(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	doc := &document.Document{
		ID:       "doc1",
		Name:     "Doc",
		Content:  "hello",
		Metadata: map[string]any{"category": "news"},
	}
	r, err := vs.docToRow(doc, []float64{1, 2, 3}, now)
	require.NoError(t, err)
	assert.Equal(t, "doc1", r.id)
	assert.Equal(t, "Doc", r.name)
	assert.Equal(t, "hello", r.content)
	assert.Equal(t, []float64{1, 2, 3}, r.embedding)
	assert.Equal(t, "news", r.metadata["category"])
	assert.Equal(t, now, r.createdAt)
	assert.Equal(t, now, r.updatedAt)
}

func TestDocToRowErrors(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	_, err := vs.docToRow(nil, nil, time.Now())
	require.ErrorIs(t, err, errDocumentRequired)

	_, err = vs.docToRow(&document.Document{}, nil, time.Now())
	require.ErrorIs(t, err, errDocumentIDRequired)
}

func TestRowToDoc(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	r := &row{
		id:        "doc1",
		name:      "Doc",
		content:   "hello",
		embedding: []float64{1, 2},
		metadata:  map[string]any{"k": "v"},
		createdAt: now,
		updatedAt: now,
	}
	doc, emb, err := vs.rowToDoc(r)
	require.NoError(t, err)
	assert.Equal(t, "doc1", doc.ID)
	assert.Equal(t, "Doc", doc.Name)
	assert.Equal(t, "hello", doc.Content)
	assert.Equal(t, "v", doc.Metadata["k"])
	assert.Equal(t, []float64{1, 2}, emb)

	_, _, err = vs.rowToDoc(nil)
	require.Error(t, err)
}

func TestMarshalUnmarshalMetadata(t *testing.T) {
	// nil metadata and no embedding text.
	// 元数据为 nil，且无向量化文本。
	s, err := marshalMetadata(nil, "")
	require.NoError(t, err)
	m, text, err := unmarshalMetadata(s)
	require.NoError(t, err)
	assert.Empty(t, m)
	assert.Empty(t, text)

	// populated metadata and embedding text survive together.
	// 元数据和向量化文本均应完整保留。
	s, err = marshalMetadata(map[string]any{"a": 1, "b": "x"}, "embedded")
	require.NoError(t, err)
	m, text, err = unmarshalMetadata(s)
	require.NoError(t, err)
	assert.Equal(t, float64(1), m["a"])
	assert.Equal(t, "x", m["b"])
	assert.Equal(t, "embedded", text)

	// A caller key equal to the internal envelope key is preserved, because
	// caller metadata is nested one level below the envelope.
	// 用户元数据嵌套在封装下，因此与内部键同名的用户键也能保留。
	s, err = marshalMetadata(map[string]any{internalMetadataKey: "caller value"}, "embedded")
	require.NoError(t, err)
	m, text, err = unmarshalMetadata(s)
	require.NoError(t, err)
	assert.Equal(t, "caller value", m[internalMetadataKey])
	assert.Equal(t, "embedded", text)

	// A value written without the envelope is treated as plain metadata.
	// 无封装写入的值按普通元数据处理。
	m, text, err = unmarshalMetadata(`{"a":1}`)
	require.NoError(t, err)
	assert.Equal(t, float64(1), m["a"])
	assert.Empty(t, text)

	// empty string.
	// 空字符串。
	m, _, err = unmarshalMetadata("")
	require.NoError(t, err)
	assert.Empty(t, m)

	// invalid JSON.
	// 无效 JSON。
	_, _, err = unmarshalMetadata("{invalid")
	require.Error(t, err)
}

// TestUnmarshalMetadataExternalEnvelopeKey asserts that external JSON carrying
// a top-level key named like the internal envelope is returned as caller
// metadata instead of being unpacked. Only a value the store writes itself has
// the envelope shape, so an external writer using that key never breaks Get.
// 验证外部 JSON 即使含同名顶层键也按用户元数据返回，仅解包本存储可生成的结构，避免读取失败。
func TestUnmarshalMetadataExternalEnvelopeKey(t *testing.T) {
	// A scalar under the reserved key, next to other caller keys.
	// 保留键的值为标量，另含其他用户键。
	m, text, err := unmarshalMetadata(`{"__clickhouse_v1":"caller value","other":1}`)
	require.NoError(t, err)
	assert.Equal(t, "caller value", m[internalMetadataKey])
	assert.Equal(t, float64(1), m["other"])
	assert.Empty(t, text)

	// The reserved key alone, still a scalar.
	// 只有保留键且值仍为标量。
	m, text, err = unmarshalMetadata(`{"__clickhouse_v1":"caller value"}`)
	require.NoError(t, err)
	assert.Equal(t, "caller value", m[internalMetadataKey])
	assert.Empty(t, text)

	// An object under the reserved key carrying a field the store never writes.
	// 保留键对应的对象含存储不会写入的字段。
	m, _, err = unmarshalMetadata(`{"__clickhouse_v1":{"unknown":1}}`)
	require.NoError(t, err)
	assert.Contains(t, m, internalMetadataKey)

	// A real envelope is still unpacked.
	// 真正的封装仍会解包。
	s, err := marshalMetadata(map[string]any{"a": 1}, "embedded")
	require.NoError(t, err)
	m, text, err = unmarshalMetadata(s)
	require.NoError(t, err)
	assert.Equal(t, float64(1), m["a"])
	assert.Equal(t, "embedded", text)
}

// TestUnmarshalMetadataRejectsShapesMarshalNeverWrites asserts that envelope
// shapes marshalMetadata cannot produce are returned as caller metadata.
//
// Both storedMetadata fields are omitempty, so an empty value is never emitted:
// these three inputs must come from an external writer and their top-level key
// must survive the round trip.
// 验证编码器不可能生成的结构按用户元数据返回；两个字段均忽略空值，因此这三种显式空值来自外部，须保留顶层键。
func TestUnmarshalMetadataRejectsShapesMarshalNeverWrites(t *testing.T) {
	for _, s := range []string{
		`{"__clickhouse_v1":{"metadata":null}}`,
		`{"__clickhouse_v1":{"metadata":{}}}`,
		`{"__clickhouse_v1":{"embedding_text":""}}`,
	} {
		m, text, err := unmarshalMetadata(s)
		require.NoErrorf(t, err, "input %s", s)
		assert.Containsf(t, m, internalMetadataKey, "input %s must stay caller metadata", s)
		assert.Emptyf(t, text, "input %s carries no embedding text", s)
	}

	// Confirm the premise: marshalMetadata never emits those shapes. An empty
	// document yields the empty envelope, which is the one reserved shape.
	// 确认编码器不会生成这些结构；空文档生成唯一保留的空封装。
	s, err := marshalMetadata(map[string]any{}, "")
	require.NoError(t, err)
	assert.JSONEq(t, `{"__clickhouse_v1":{}}`, s)
	m, text, err := unmarshalMetadata(s)
	require.NoError(t, err)
	assert.Empty(t, m)
	assert.Empty(t, text)
}

func TestFilterFieldValues(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	vs.option.filterFields = []FilterFieldSpec{
		{Name: "category", Type: FilterFieldString},
		{Name: "count", Type: FilterFieldInt64},
		{Name: "ratio", Type: FilterFieldFloat64},
	}
	vals, err := vs.filterFieldValues(map[string]any{
		"category": "news",
		"count":    10,
		"ratio":    0.5,
	})
	require.NoError(t, err)
	assert.Equal(t, "news", vals[0])
	assert.Equal(t, int64(10), vals[1])
	assert.Equal(t, float64(0.5), vals[2])

	// Missing fields map to NULL so they stay distinct from explicit zeros.
	// 缺失字段映射为 NULL，与显式零值区分。
	vals, err = vs.filterFieldValues(map[string]any{})
	require.NoError(t, err)
	assert.Nil(t, vals[0])
	assert.Nil(t, vals[1])
	assert.Nil(t, vals[2])

	// No filter fields.
	// 无过滤字段。
	vs2 := &VectorStore{option: defaultOptions}
	vals, err = vs2.filterFieldValues(map[string]any{"x": 1})
	require.NoError(t, err)
	assert.Nil(t, vals)
}

// TestFilterFieldAbsenceVersusZeroValue asserts that a document without a
// filter field is stored as SQL NULL, so an equality filter such as
// "count = 0" cannot match it. Storing the zero value instead would let
// Search, Count, and DeleteByFilter match documents that never set the field.
// 验证缺失字段存为 NULL，避免搜索、计数或按条件删除时被等于零的条件误匹配。
func TestFilterFieldAbsenceVersusZeroValue(t *testing.T) {
	vs := &VectorStore{option: defaultOptions}
	vs.option.filterFields = []FilterFieldSpec{{Name: "count", Type: FilterFieldInt64}}

	absent, err := vs.filterFieldValues(map[string]any{})
	require.NoError(t, err)
	assert.Nil(t, absent[0], "an unset field must be stored as NULL")

	explicit, err := vs.filterFieldValues(map[string]any{"count": 0})
	require.NoError(t, err)
	assert.Equal(t, int64(0), explicit[0], "an explicit zero must stay a value")

	// Reading NULL back drops the key, while reading a value back restores the
	// declared column type instead of the JSON float64.
	// 读到 NULL 时移除键，有值时恢复声明的列类型而非 JSON 默认的双精度类型。
	var nullCount *int64
	md := map[string]any{"count": float64(0)}
	vs.mergeFilterDests(md, []any{&nullCount})
	assert.NotContains(t, md, "count")

	storedCount := int64(0)
	storedPtr := &storedCount
	md = map[string]any{"count": float64(9)}
	vs.mergeFilterDests(md, []any{&storedPtr})
	assert.Equal(t, int64(0), md["count"])
}

func TestConvertFilterFieldValue(t *testing.T) {
	// String.
	// 字符串类型。
	v, err := convertFilterFieldValue(FilterFieldString, "x")
	require.NoError(t, err)
	assert.Equal(t, "x", v)
	v, err = convertFilterFieldValue(FilterFieldString, nil)
	require.NoError(t, err)
	assert.Nil(t, v)
	_, err = convertFilterFieldValue(FilterFieldString, 123)
	require.Error(t, err)

	// Int64.
	// 有符号 64 位整数。
	v, err = convertFilterFieldValue(FilterFieldInt64, int64(5))
	require.NoError(t, err)
	assert.Equal(t, int64(5), v)
	v, err = convertFilterFieldValue(FilterFieldInt64, nil)
	require.NoError(t, err)
	assert.Nil(t, v)

	// Float64.
	// 双精度浮点数。
	v, err = convertFilterFieldValue(FilterFieldFloat64, float64(1.5))
	require.NoError(t, err)
	assert.Equal(t, float64(1.5), v)

	// Unknown type.
	// 未知类型。
	_, err = convertFilterFieldValue(FilterFieldType(99), nil)
	require.Error(t, err)
}

func TestNumericConversions(t *testing.T) {
	tests := []struct {
		in   any   `desc:"输入值"`
		want int64 `desc:"预期结果"`
		ok   bool  `desc:"是否成功"`
	}{
		{int(1), 1, true},
		{int8(2), 2, true},
		{int16(3), 3, true},
		{int32(4), 4, true},
		{int64(5), 5, true},
		{uint(6), 6, true},
		{uint8(7), 7, true},
		{uint16(8), 8, true},
		{uint32(9), 9, true},
		{uint64(10), 10, true},
		{float32(11), 11, true},
		{float64(12), 12, true},
		{json.Number("13"), 13, true},
		{"bad", 0, false},
	}
	for _, tt := range tests {
		got, err := toInt64(tt.in)
		if !tt.ok {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, tt.want, got)
	}

	// overflow and non-integer floats.
	// 溢出及含小数部分的浮点数。
	_, err := toInt64(uint64(1) << 63)
	require.Error(t, err)
	_, err = toInt64(3.14)
	require.Error(t, err)
	_, err = toInt64(math.NaN())
	require.Error(t, err)
	_, err = toInt64(math.Inf(1))
	require.Error(t, err)
	// 2^63 is not representable as int64. Comparing against math.MaxInt64 would
	// let it through, because that constant rounds up to 2^63 in float64.
	// 2 的 63 次方超出 int64 范围，而最大整数转为双精度时向上舍入至此值，直接比较会误放行。
	_, err = toInt64(float64(1) * (1 << 63))
	require.Error(t, err)
	_, err = toInt64(-float64(1) * (1 << 63) * 1.5)
	require.Error(t, err)
	// -2^63 is exactly representable and must be accepted.
	// 负 2 的 63 次方可精确表示，必须接受。
	got, err := toInt64(-float64(1) * (1 << 63))
	require.NoError(t, err)
	assert.Equal(t, int64(math.MinInt64), got)

	// toFloat64.
	// 测试转换为双精度浮点数。
	f, err := toFloat64(int64(3))
	require.NoError(t, err)
	assert.Equal(t, float64(3), f)
	_, err = toFloat64("bad")
	require.Error(t, err)
}
