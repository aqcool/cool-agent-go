package chroma

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	storage "github.com/aqcool/cool-agent-go/storage/chroma"
)

// docToRecord converts a Document and embedding into a Chroma RecordBatch.
// Metadata keys with a reserved '$' or '#' prefix are rejected up front.
// 将文档及向量转为 Chroma 记录批次，提前拒绝以 $ 或 # 开头的保留元数据键。
func (vs *VectorStore) docToRecord(doc *document.Document, embedding []float64, now int64) (storage.RecordBatch, error) {
	if doc == nil {
		return storage.RecordBatch{}, errDocumentRequired
	}
	if doc.ID == "" {
		return storage.RecordBatch{}, errDocumentIDRequired
	}
	md := map[string]any{}
	if doc.Name != "" {
		md[metaName] = doc.Name
	}
	created := now
	if !doc.CreatedAt.IsZero() {
		created = doc.CreatedAt.Unix()
	}
	md[metaCreatedAt] = created
	md[metaUpdatedAt] = now

	nested := map[string]any{}
	for k, v := range doc.Metadata {
		if isReservedKey(k) || vs.opts.sparseSearch && k == vs.opts.sparseSearchKey {
			return storage.RecordBatch{}, fmt.Errorf(
				"chroma: metadata key %q conflicts with a reserved document field",
				k,
			)
		}
		if strings.HasPrefix(k, "$") || strings.HasPrefix(k, "#") {
			return storage.RecordBatch{}, fmt.Errorf(
				"chroma: metadata key %q uses a reserved prefix",
				k,
			)
		}
		if _, ok := v.([]byte); ok {
			return storage.RecordBatch{}, fmt.Errorf("chroma: metadata value for %q must not be []byte", k)
		}
		if isScalar(v) {
			md[k] = v
			continue
		}
		nested[k] = v
	}
	if len(nested) > 0 {
		raw, err := json.Marshal(nested)
		if err != nil {
			return storage.RecordBatch{}, fmt.Errorf("chroma: marshal nested metadata: %w", err)
		}
		md[metaJSON] = string(raw)
	}

	rec := storage.RecordBatch{
		IDs:       []string{doc.ID},
		Documents: []string{doc.Content},
		Metadatas: []map[string]any{md},
	}
	if len(embedding) > 0 {
		rec.Embeddings = [][]float32{toFloat32(embedding)}
	}
	return rec, nil
}

// recordToDoc converts the i-th record in a GetResult back into a Document and embedding.
// 将读取结果中第 i 条记录还原为文档及向量。
func (vs *VectorStore) recordToDoc(res *storage.GetResult, i int) (*document.Document, []float64, error) {
	if res == nil || i < 0 || i >= len(res.IDs) {
		return nil, nil, fmt.Errorf("%w: %d", errRecordIndexOutOfRange, i)
	}
	doc := &document.Document{ID: res.IDs[i]}
	if i < len(res.Documents) {
		doc.Content = res.Documents[i]
	}
	if i < len(res.Metadatas) && res.Metadatas[i] != nil {
		if err := applyRecordMetadata(doc, res.Metadatas[i]); err != nil {
			return nil, nil, err
		}
	}
	var emb []float64
	if i < len(res.Embeddings) {
		emb = toFloat64(res.Embeddings[i])
	}
	return doc, emb, nil
}

// applyRecordMetadata populates Document fields from a Chroma metadata map.
// 从 Chroma 元数据映射填充文档字段。
func applyRecordMetadata(doc *document.Document, src map[string]any) error {
	if name, ok := asString(src[metaName]); ok {
		doc.Name = name
	}
	if ts, ok := asUnix(src[metaCreatedAt]); ok {
		doc.CreatedAt = time.Unix(ts, 0)
	}
	if ts, ok := asUnix(src[metaUpdatedAt]); ok {
		doc.UpdatedAt = time.Unix(ts, 0)
	}
	md := map[string]any{}
	if err := mergeNestedMetadata(md, src[metaJSON]); err != nil {
		return err
	}
	for k, v := range src {
		if isReservedKey(k) || v == nil || isSparseVectorValue(v) {
			continue
		}
		md[k] = v
	}
	if len(md) > 0 {
		doc.Metadata = md
	}
	return nil
}

// mergeNestedMetadata unmarshals the _json metadata key and merges its entries into md.
// 解码 _json 元数据并将其中条目合并到目标映射。
func mergeNestedMetadata(md map[string]any, rawJSON any) error {
	if rawJSON == nil {
		return nil
	}
	raw, ok := asString(rawJSON)
	if !ok {
		return fmt.Errorf("chroma: nested metadata %q must be a JSON string", metaJSON)
	}
	if raw == "" {
		return nil
	}
	var nested map[string]any
	if err := json.Unmarshal([]byte(raw), &nested); err != nil {
		return fmt.Errorf("chroma: decode nested metadata: %w", err)
	}
	for k, v := range nested {
		md[k] = v
	}
	return nil
}

// isReservedKey reports whether k is an internal metadata key.
// 判断是否为内部元数据键。
func isReservedKey(k string) bool {
	for _, key := range reservedMetadataKeys {
		if k == key {
			return true
		}
	}
	return false
}

// isScalar reports whether v is a Chroma-native scalar or a homogeneous scalar slice.
// 判断是否为 Chroma 原生标量或同类型标量切片。
func isScalar(v any) bool {
	switch v.(type) {
	case nil:
		return false
	case string, bool, json.Number,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array || rv.Len() == 0 {
		return false
	}
	var kind reflect.Kind
	for i := 0; i < rv.Len(); i++ {
		item := rv.Index(i)
		for item.Kind() == reflect.Interface {
			if item.IsNil() {
				return false
			}
			item = item.Elem()
		}
		switch item.Kind() {
		case reflect.String, reflect.Bool,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64:
		default:
			return false
		}
		if i == 0 {
			kind = scalarKind(item.Kind())
		} else if scalarKind(item.Kind()) != kind {
			return false
		}
	}
	return true
}

// asString extracts a string from v, returning false for non-string types.
// 提取字符串，类型不符时返回假。
func asString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	default:
		return "", false
	}
}

// asUnix extracts a Unix timestamp from v, accepting int, int64, float64,
// json.Number, and numeric strings.
// 提取 Unix 时间戳，支持整数、浮点数、JSON 数字和数字字符串。
func asUnix(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(x, 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

// toFloat32 narrows a float64 slice to float32 for Chroma wire format.
// 将双精度切片转为 Chroma 传输所需的单精度切片。
func toFloat32(in []float64) []float32 {
	out := make([]float32, len(in))
	for i, v := range in {
		out[i] = float32(v)
	}
	return out
}

// toFloat64 widens a float32 slice from Chroma wire format to float64.
// 将 Chroma 传输的单精度切片转为双精度切片。
func toFloat64(in []float32) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = float64(v)
	}
	return out
}

// validateEmbedding checks dimension, finiteness, and non-zero norm.
// 检查向量维度、数值有限性及范数非零。
func validateEmbedding(embedding []float64, dim int, required bool) error {
	if len(embedding) == 0 && !required {
		return nil
	}
	if len(embedding) != dim {
		return fmt.Errorf("%w: want=%d got=%d", errVectorDimMismatch, dim, len(embedding))
	}
	var wireNorm float64
	for i, v := range embedding {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > math.MaxFloat32 {
			return fmt.Errorf("chroma: embedding value %d is not a finite float32", i)
		}
		wireValue := float32(v)
		wireNorm += float64(wireValue) * float64(wireValue)
	}
	if wireNorm == 0 {
		return fmt.Errorf("chroma: cosine embedding must not be a zero vector")
	}
	return nil
}
