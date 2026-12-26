// helpers.go contains conversion utilities between Qdrant types and domain types.
// 提供 Qdrant 类型和领域类型间的转换工具。
package qdrant

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// qdrantNamespace is a randomly generated UUID namespace for deterministic UUID v5 generation
// from document IDs. Using a dedicated namespace prevents collisions with other systems.
// 使用专用的随机 UUID 命名空间，由文档标识确定性生成版本 5 的 UUID，避免与其他系统冲突。
var qdrantNamespace = uuid.MustParse("a3f2b8c1-7d4e-4f5a-9b6c-8e1d2f3a4b5c")

// idToUUID converts a document ID to a UUID.
// If the ID is already a valid UUID, it returns it as-is.
// Otherwise, it generates a deterministic UUID v5 from the ID.
// 文档标识已是合法 UUID 时原样返回，否则确定性生成版本 5 的 UUID。
func idToUUID(id string) string {
	if _, err := uuid.Parse(id); err == nil {
		return id
	}
	return uuid.NewSHA1(qdrantNamespace, []byte(id)).String()
}

// toFloat32Slice converts a float64 slice to float32 for Qdrant vector storage.
// 将双精度切片转为 Qdrant 存储使用的单精度切片。
func toFloat32Slice(f64 []float64) []float32 {
	f32 := make([]float32, len(f64))
	for i, v := range f64 {
		f32[i] = float32(v)
	}
	return f32
}

// pointIDToStr converts a Qdrant PointId to its string representation.
// 将 Qdrant 数据点标识转为字符串。
func pointIDToStr(id *qdrant.PointId) string {
	if id == nil {
		return ""
	}
	switch v := id.PointIdOptions.(type) {
	case *qdrant.PointId_Uuid:
		return v.Uuid
	case *qdrant.PointId_Num:
		return strconv.FormatUint(v.Num, 10)
	default:
		return ""
	}
}

// stringsToPointIDs converts a slice of string IDs to Qdrant PointId pointers.
// 将字符串标识切片转为数据点标识指针切片。
func stringsToPointIDs(ids []string) []*qdrant.PointId {
	result := make([]*qdrant.PointId, len(ids))
	for i, id := range ids {
		result[i] = qdrant.NewID(idToUUID(id))
	}
	return result
}

// getPayloadString extracts a string value from a Qdrant payload by key.
// 按键提取载荷中的字符串。
func getPayloadString(payload map[string]*qdrant.Value, key string) string {
	if payload == nil {
		return ""
	}
	v, ok := payload[key]
	if !ok || v == nil {
		return ""
	}
	if sv, ok := v.Kind.(*qdrant.Value_StringValue); ok {
		return sv.StringValue
	}
	return ""
}

// getPayloadInt64 extracts an int64 value from a Qdrant payload by key.
// 按键提取载荷中的 64 位整数。
func getPayloadInt64(payload map[string]*qdrant.Value, key string) int64 {
	if payload == nil {
		return 0
	}
	v, ok := payload[key]
	if !ok || v == nil {
		return 0
	}
	if iv, ok := v.Kind.(*qdrant.Value_IntegerValue); ok {
		return iv.IntegerValue
	}
	if dv, ok := v.Kind.(*qdrant.Value_DoubleValue); ok {
		return int64(dv.DoubleValue)
	}
	return 0
}

// extractPayloadMetadata extracts the metadata struct from a Qdrant payload.
// 从载荷提取元数据结构。
func extractPayloadMetadata(payload map[string]*qdrant.Value) map[string]any {
	if payload == nil {
		return nil
	}
	v, ok := payload[fieldMetadata]
	if !ok || v == nil {
		return nil
	}
	if sv, ok := v.Kind.(*qdrant.Value_StructValue); ok && sv.StructValue != nil {
		return convertStructToMap(sv.StructValue)
	}
	return nil
}

// convertStructToMap converts a Qdrant Struct to a Go map.
// 将 Qdrant 结构转为 Go 映射。
func convertStructToMap(s *qdrant.Struct) map[string]any {
	if s == nil || s.Fields == nil {
		return nil
	}
	result := make(map[string]any, len(s.Fields))
	for k, v := range s.Fields {
		result[k] = convertValueToAny(v)
	}
	return result
}

// convertValueToAny converts a Qdrant Value to its Go native type.
// 将 Qdrant 值转为 Go 原生类型。
func convertValueToAny(v *qdrant.Value) any {
	if v == nil {
		return nil
	}
	switch k := v.Kind.(type) {
	case *qdrant.Value_StringValue:
		return k.StringValue
	case *qdrant.Value_IntegerValue:
		return k.IntegerValue
	case *qdrant.Value_DoubleValue:
		return k.DoubleValue
	case *qdrant.Value_BoolValue:
		return k.BoolValue
	case *qdrant.Value_StructValue:
		return convertStructToMap(k.StructValue)
	case *qdrant.Value_ListValue:
		if k.ListValue == nil {
			return nil
		}
		list := make([]any, len(k.ListValue.Values))
		for i, lv := range k.ListValue.Values {
			list[i] = convertValueToAny(lv)
		}
		return list
	case *qdrant.Value_NullValue:
		return nil
	default:
		return nil
	}
}

// metadataToCondition converts a metadata filter map to a UniversalFilterCondition.
// 将元数据过滤映射转为通用过滤条件。
func metadataToCondition(filter map[string]any) *searchfilter.UniversalFilterCondition {
	if len(filter) == 0 {
		return nil
	}

	// Extract and sort keys for deterministic ordering
	// 提取键并排序以确保顺序稳定。
	keys := make([]string, 0, len(filter))
	for key := range filter {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	conditions := make([]*searchfilter.UniversalFilterCondition, 0, len(filter))
	for _, key := range keys {
		value := filter[key]
		fieldKey := key
		if !strings.HasPrefix(fieldKey, source.MetadataFieldPrefix) {
			fieldKey = source.MetadataFieldPrefix + key
		}
		conditions = append(conditions, &searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorEqual,
			Field:    fieldKey,
			Value:    value,
		})
	}

	if len(conditions) == 1 {
		return conditions[0]
	}

	return &searchfilter.UniversalFilterCondition{
		Operator: searchfilter.OperatorAnd,
		Value:    conditions,
	}
}

// sanitizeMetadata recursively converts time.Time values to Unix timestamps
// since Qdrant's NewValueMap doesn't support time.Time.
// Qdrant 的值映射构造函数不支持时间类型，递归将其转换为 Unix 时间戳。
func sanitizeMetadata(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	result := make(map[string]any, len(m))
	for k, v := range m {
		result[k] = sanitizeValue(v)
	}
	return result
}

// sanitizeValue converts a single value, handling time.Time and nested structures.
// 转换单个值，处理时间和嵌套结构。
func sanitizeValue(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case time.Time:
		return val.Unix()
	case *time.Time:
		if val == nil {
			return nil
		}
		return val.Unix()
	case map[string]any:
		return sanitizeMetadata(val)
	case []any:
		result := make([]any, len(val))
		for i, item := range val {
			result[i] = sanitizeValue(item)
		}
		return result
	default:
		return v
	}
}

// toPoint converts a Document and embedding to a Qdrant PointStruct for storage.
// Note: For BM25 mode, the caller should override point.Vectors with named vectors.
// 将文档和向量转为待存储的数据点；BM25 模式下调用方应覆盖为命名向量。
func toPoint(doc *document.Document, emb []float64) *qdrant.PointStruct {
	now := time.Now().Unix()
	createdAt := now
	updatedAt := now
	if !doc.CreatedAt.IsZero() {
		createdAt = doc.CreatedAt.Unix()
	}
	if !doc.UpdatedAt.IsZero() {
		updatedAt = doc.UpdatedAt.Unix()
	}

	return &qdrant.PointStruct{
		Id:      qdrant.NewID(idToUUID(doc.ID)),
		Vectors: qdrant.NewVectors(toFloat32Slice(emb)...),
		Payload: qdrant.NewValueMap(map[string]any{
			// Store original ID in payload
			// 在载荷中保存原始标识。
			fieldID:        doc.ID,
			fieldName:      doc.Name,
			fieldContent:   doc.Content,
			fieldMetadata:  sanitizeMetadata(doc.Metadata),
			fieldCreatedAt: createdAt,
			fieldUpdatedAt: updatedAt,
		}),
	}
}

// payloadToDocument extracts a Document from a Qdrant point ID and payload.
// 根据数据点标识和载荷还原文档。
func payloadToDocument(id *qdrant.PointId, payload map[string]*qdrant.Value) *document.Document {
	// Try to get original ID from payload, fallback to point ID
	// 优先使用载荷中的原始标识，缺失时使用数据点标识。
	docID := getPayloadString(payload, fieldID)
	if docID == "" {
		docID = pointIDToStr(id)
	}
	return &document.Document{
		ID:        docID,
		Name:      getPayloadString(payload, fieldName),
		Content:   getPayloadString(payload, fieldContent),
		Metadata:  extractPayloadMetadata(payload),
		CreatedAt: time.Unix(getPayloadInt64(payload, fieldCreatedAt), 0),
		UpdatedAt: time.Unix(getPayloadInt64(payload, fieldUpdatedAt), 0),
	}
}

// toSearchResult converts Qdrant ScoredPoints to a SearchResult.
// 将带分数的数据点转为搜索结果。
func toSearchResult(results []*qdrant.ScoredPoint) *vectorstore.SearchResult {
	searchResult := &vectorstore.SearchResult{
		Results: make([]*vectorstore.ScoredDocument, 0, len(results)),
	}
	for _, pt := range results {
		searchResult.Results = append(searchResult.Results, &vectorstore.ScoredDocument{
			Document: payloadToDocument(pt.Id, pt.Payload),
			Score:    float64(pt.Score),
		})
	}
	return searchResult
}

// toFilterSearchResult converts Qdrant RetrievedPoints to a SearchResult.
// Used for filter-only searches where there is no similarity score.
// 将读取的数据点转为纯过滤搜索结果，此模式没有相似度分数。
func toFilterSearchResult(points []*qdrant.RetrievedPoint) *vectorstore.SearchResult {
	searchResult := &vectorstore.SearchResult{
		Results: make([]*vectorstore.ScoredDocument, 0, len(points)),
	}
	for _, pt := range points {
		searchResult.Results = append(searchResult.Results, &vectorstore.ScoredDocument{
			Document: payloadToDocument(pt.Id, pt.Payload),
			// No similarity score for filter-only search
			// 纯过滤搜索没有相似度分数。
			Score: 0,
		})
	}
	return searchResult
}

// extractVectorData extracts float64 data from a VectorOutput.
// 从向量输出提取双精度数据。
func extractVectorData(v *qdrant.VectorOutput) []float64 {
	if v == nil {
		return nil
	}
	dense := v.GetDenseVector()
	if dense == nil {
		return nil
	}
	f64 := make([]float64, len(dense.GetData()))
	for i, val := range dense.GetData() {
		f64[i] = float64(val)
	}
	return f64
}
