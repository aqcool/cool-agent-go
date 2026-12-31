// Package chunking provides document chunking strategies and utilities.
// chunking 包提供文档分块策略和辅助工具。
package chunking

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	ijson "github.com/aqcool/cool-agent-go/knowledge/internal/json"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

// JSONChunking implements a chunking strategy optimized for JSON documents.
// JSON text inputs retain their numeric literals without float64 conversion.
// 针对 JSON 文档分块，文本输入中的数字保留原始写法，不转换为 float64。
type JSONChunking struct {
	maxChunkSize int `desc:"最大分块大小"`
	minChunkSize int `desc:"最小分块大小"`
}

// JSONOption represents a functional option for configuring JSONChunking.
// 配置 JSON 分块策略的函数式选项。
type JSONOption func(*JSONChunking)

// WithJSONChunkSize sets the maximum serialized size of each chunk in bytes.
// 以字节为单位设置每块序列化后的大小上限。
func WithJSONChunkSize(size int) JSONOption {
	const minChunkSize = 50
	const margin = 200
	return func(j *JSONChunking) {
		j.maxChunkSize = size
		j.minChunkSize = max(size-margin, minChunkSize)
	}
}

// WithJSONMinChunkSize sets the minimum serialized size of each chunk in bytes.
// 以字节为单位设置每块序列化后的大小下限。
func WithJSONMinChunkSize(size int) JSONOption {
	return func(j *JSONChunking) {
		j.minChunkSize = size
	}
}

// NewJSONChunking creates a new JSON chunking strategy with the given options.
// 按给定选项创建 JSON 分块策略。
func NewJSONChunking(opts ...JSONOption) *JSONChunking {
	j := &JSONChunking{
		maxChunkSize: 2000,
		minChunkSize: 1800,
	}
	for _, opt := range opts {
		opt(j)
	}
	return j
}

// Split splits a JSON document into smaller chunks while preserving structure.
// 在保留结构的前提下拆分 JSON 文档。
func (j *JSONChunking) Split(doc *document.Document) ([]*document.Document, error) {
	if doc == nil {
		return nil, ErrNilDocument
	}
	// Parse JSON content.
	// 解析 JSON 内容。
	var jsonData any
	if err := ijson.Unmarshal([]byte(doc.Content), &jsonData); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	// Convert to map for processing.
	// 转为映射以便处理。
	dataMap, ok := jsonData.(map[string]any)
	if !ok {
		// If not a map, wrap it in a map for processing.
		// 根值不是映射时，在外层包装一层映射。
		dataMap = map[string]any{"content": jsonData}
	}

	// Split JSON into chunks.
	// 将 JSON 拆分为多个块。
	chunks, err := j.splitJSON(dataMap, false)
	if err != nil {
		return nil, err
	}

	// Convert chunks to documents.
	// 将分块转换为文档。
	var documents []*document.Document
	for i, chunk := range chunks {
		chunkJSON, err := marshalOrderedJSON(chunk)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal chunk %d: %w", i, err)
		}

		chunkDoc := createChunk(doc, string(chunkJSON), i+1)
		chunkDoc.Metadata[source.MetaChunkType] = "json"
		documents = append(documents, chunkDoc)
	}

	return documents, nil
}

// splitJSON recursively splits JSON data into chunks while preserving hierarchy.
// 递归拆分 JSON 数据并保留层次结构。
func (j *JSONChunking) splitJSON(
	data map[string]any,
	convertLists bool,
) ([]map[string]any, error) {
	if j.maxChunkSize <= 0 {
		return nil, ErrInvalidChunkSize
	}

	// Preprocess data if convertLists is true.
	// 启用 convertLists 时先预处理数据。
	if convertLists {
		processed := j.listToDictPreprocessing(data)
		if processedMap, ok := processed.(map[string]any); ok {
			data = processedMap
		}
	}

	// Split the JSON data.
	// 拆分 JSON 数据。
	chunks, err := j.jsonSplit(data, nil, []map[string]any{{}})
	if err != nil {
		return nil, err
	}

	// Remove empty chunks.
	// 移除空块。
	if len(chunks) > 0 && len(chunks[len(chunks)-1]) == 0 {
		chunks = chunks[:len(chunks)-1]
	}

	return chunks, nil
}

// jsonSplit recursively splits JSON into maximum size dictionaries while preserving structure.
// 按大小上限递归拆分 JSON 对象并保留其结构。
func (j *JSONChunking) jsonSplit(
	data map[string]any,
	currentPath []string,
	chunks []map[string]any,
) ([]map[string]any, error) {
	if currentPath == nil {
		currentPath = []string{}
	}

	for _, key := range orderedJSONKeys(data) {
		value := data[key]
		newPath := append(append([]string{}, currentPath...), key)
		if candidate, ok := j.withValueIfFits(
			chunks[len(chunks)-1],
			newPath,
			value,
		); ok {
			chunks[len(chunks)-1] = candidate
			continue
		}
		if len(chunks[len(chunks)-1]) > 0 &&
			j.jsonSize(chunks[len(chunks)-1]) >= j.minChunkSize {
			chunks = append(chunks, map[string]any{})
			if candidate, ok := j.withValueIfFits(
				chunks[len(chunks)-1],
				newPath,
				value,
			); ok {
				chunks[len(chunks)-1] = candidate
				continue
			}
		}

		switch nested := value.(type) {
		case map[string]any:
			if len(nested) == 0 {
				var err error
				chunks, err = j.addAtomicValue(chunks, newPath, value)
				if err != nil {
					return nil, err
				}
				continue
			}
			var err error
			chunks, err = j.jsonSplit(nested, newPath, chunks)
			if err != nil {
				return nil, err
			}
		case []any:
			if len(nested) == 0 {
				var err error
				chunks, err = j.addAtomicValue(chunks, newPath, value)
				if err != nil {
					return nil, err
				}
				continue
			}
			var err error
			chunks, err = j.jsonSplit(
				j.arrayToMap(nested),
				newPath,
				chunks,
			)
			if err != nil {
				return nil, err
			}
		case string:
			var err error
			if nested == "" {
				chunks, err = j.addAtomicValue(chunks, newPath, nested)
			} else {
				chunks, err = j.addStringValue(chunks, newPath, nested)
			}
			if err != nil {
				return nil, err
			}
		default:
			var err error
			chunks, err = j.addAtomicValue(chunks, newPath, value)
			if err != nil {
				return nil, err
			}
		}
	}

	return chunks, nil
}

func orderedJSONKeys(data map[string]any) []string {
	keys := make([]string, 0, len(data))
	numericKeys := make(map[string]*big.Int)
	for key := range data {
		keys = append(keys, key)
		if value, ok := parseJSONIntegerKey(key); ok {
			numericKeys[key] = value
		}
	}
	sort.Slice(keys, func(i, k int) bool {
		left, leftNumeric := numericKeys[keys[i]]
		right, rightNumeric := numericKeys[keys[k]]
		if leftNumeric != rightNumeric {
			return leftNumeric
		}
		if leftNumeric {
			if comparison := left.Cmp(right); comparison != 0 {
				return comparison < 0
			}
		}
		return keys[i] < keys[k]
	})
	return keys
}

func parseJSONIntegerKey(key string) (*big.Int, bool) {
	if key == "" {
		return nil, false
	}
	digitStart := 0
	if key[0] == '+' || key[0] == '-' {
		digitStart = 1
	}
	if digitStart == len(key) {
		return nil, false
	}
	for i := digitStart; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return nil, false
		}
	}
	value, ok := new(big.Int).SetString(key, 10)
	return value, ok
}

func marshalOrderedJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	if err := writeOrderedJSON(&buffer, value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func writeOrderedJSON(buffer *bytes.Buffer, value any) error {
	switch typed := value.(type) {
	case map[string]any:
		buffer.WriteByte('{')
		for i, key := range orderedJSONKeys(typed) {
			if i > 0 {
				buffer.WriteByte(',')
			}
			encodedKey, err := json.Marshal(key)
			if err != nil {
				return err
			}
			buffer.Write(encodedKey)
			buffer.WriteByte(':')
			if err := writeOrderedJSON(buffer, typed[key]); err != nil {
				return err
			}
		}
		buffer.WriteByte('}')
		return nil
	case []any:
		buffer.WriteByte('[')
		for i, item := range typed {
			if i > 0 {
				buffer.WriteByte(',')
			}
			if err := writeOrderedJSON(buffer, item); err != nil {
				return err
			}
		}
		buffer.WriteByte(']')
		return nil
	default:
		encodedValue, err := json.Marshal(value)
		if err != nil {
			return err
		}
		buffer.Write(encodedValue)
		return nil
	}
}

func (j *JSONChunking) addStringValue(
	chunks []map[string]any,
	path []string,
	value string,
) ([]map[string]any, error) {
	remaining := []rune(value)
	for len(remaining) > 0 {
		current := chunks[len(chunks)-1]
		prefixSize := j.largestStringPrefix(current, path, remaining)
		if prefixSize == 0 && len(current) > 0 {
			chunks = append(chunks, map[string]any{})
			continue
		}
		if prefixSize == 0 {
			candidate := cloneJSONMap(current)
			j.setNestedDict(candidate, path, string(remaining[:1]))
			return nil, fmt.Errorf(
				"json value at %q requires at least %d bytes, exceeds chunk size %d",
				strings.Join(path, "."),
				j.jsonSize(candidate),
				j.maxChunkSize,
			)
		}

		candidate, _ := j.withValueIfFits(
			current,
			path,
			string(remaining[:prefixSize]),
		)
		chunks[len(chunks)-1] = candidate
		remaining = remaining[prefixSize:]
		if len(remaining) > 0 {
			chunks = append(chunks, map[string]any{})
		}
	}
	return chunks, nil
}

func (j *JSONChunking) largestStringPrefix(
	current map[string]any,
	path []string,
	value []rune,
) int {
	left := 1
	right := len(value)
	best := 0
	for left <= right {
		middle := left + (right-left)/2
		if _, ok := j.withValueIfFits(
			current,
			path,
			string(value[:middle]),
		); ok {
			best = middle
			left = middle + 1
		} else {
			right = middle - 1
		}
	}
	return best
}

func (j *JSONChunking) addAtomicValue(
	chunks []map[string]any,
	path []string,
	value any,
) ([]map[string]any, error) {
	if len(chunks[len(chunks)-1]) > 0 {
		chunks = append(chunks, map[string]any{})
	}
	candidate, ok := j.withValueIfFits(
		chunks[len(chunks)-1],
		path,
		value,
	)
	if !ok {
		candidate = cloneJSONMap(chunks[len(chunks)-1])
		j.setNestedDict(candidate, path, value)
		return nil, fmt.Errorf(
			"json value at %q requires %d bytes, exceeds chunk size %d",
			strings.Join(path, "."),
			j.jsonSize(candidate),
			j.maxChunkSize,
		)
	}
	chunks[len(chunks)-1] = candidate
	return chunks, nil
}

func (j *JSONChunking) withValueIfFits(
	current map[string]any,
	path []string,
	value any,
) (map[string]any, bool) {
	candidate := cloneJSONMap(current)
	j.setNestedDict(candidate, path, value)
	return candidate, j.jsonSize(candidate) <= j.maxChunkSize
}

func cloneJSONMap(data map[string]any) map[string]any {
	result := make(map[string]any, len(data))
	for key, value := range data {
		result[key] = cloneJSONValue(value)
	}
	return result
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneJSONMap(typed)
	case []any:
		result := make([]any, len(typed))
		for i, item := range typed {
			result[i] = cloneJSONValue(item)
		}
		return result
	default:
		return value
	}
}

// jsonSize calculates the size of the serialized JSON object.
// 计算 JSON 对象序列化后的大小。
func (j *JSONChunking) jsonSize(data map[string]any) int {
	jsonBytes, err := marshalOrderedJSON(data)
	if err != nil {
		return 0
	}
	return len(jsonBytes)
}

// setNestedDict sets a value in a nested dictionary based on the given path.
// 按给定路径在嵌套映射中赋值。
func (j *JSONChunking) setNestedDict(d map[string]any, path []string, value any) {
	current := d
	for _, key := range path[:len(path)-1] {
		if nested, exists := current[key]; exists {
			if nestedMap, ok := nested.(map[string]any); ok {
				current = nestedMap
			} else {
				// Create new map if key exists but is not a map.
				// 键已存在但值不是映射时，新建映射。
				newMap := map[string]any{}
				current[key] = newMap
				current = newMap
			}
		} else {
			newMap := map[string]any{}
			current[key] = newMap
			current = newMap
		}
	}
	current[path[len(path)-1]] = value
}

// listToDictPreprocessing converts lists to dictionaries for better chunking.
// 预先将列表转为映射以便分块。
func (j *JSONChunking) listToDictPreprocessing(data any) any {
	switch v := data.(type) {
	case map[string]any:
		// Process each key-value pair in the dictionary.
		// 逐一处理映射中的键值对。
		result := make(map[string]any)
		for k, val := range v {
			result[k] = j.listToDictPreprocessing(val)
		}
		return result
	case []any:
		// Convert the list to a dictionary with index-based keys.
		// 将列表转为以索引为键的映射。
		result := make(map[string]any)
		for i, item := range v {
			result[strconv.Itoa(i)] = j.listToDictPreprocessing(item)
		}
		return result
	default:
		// Base case: the item is neither a dict nor a list, so return it unchanged.
		// 递归终止条件：既非映射也非列表的值原样返回。
		return data
	}
}

// arrayToMap converts an array to a map with index-based keys.
// 将数组转成以索引为键的映射。
func (j *JSONChunking) arrayToMap(arr []any) map[string]any {
	result := make(map[string]any)
	for i, item := range arr {
		result[strconv.Itoa(i)] = item
	}
	return result
}

// SplitJSON splits JSON data into chunks and returns them as strings.
// 拆分 JSON 数据并以字符串形式返回各块。
func (j *JSONChunking) SplitJSON(data map[string]any, convertLists bool) ([]string, error) {
	if _, err := json.Marshal(data); err != nil {
		return nil, fmt.Errorf("invalid JSON data: %w", err)
	}
	chunks, err := j.splitJSON(data, convertLists)
	if err != nil {
		return nil, err
	}

	var result []string
	for _, chunk := range chunks {
		jsonBytes, err := marshalOrderedJSON(chunk)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal chunk: %w", err)
		}
		result = append(result, string(jsonBytes))
	}

	return result, nil
}

// SplitJSONString splits a JSON string into chunks.
// 拆分 JSON 字符串。
func (j *JSONChunking) SplitJSONString(jsonStr string, convertLists bool) ([]string, error) {
	var data map[string]any
	if err := ijson.Unmarshal([]byte(jsonStr), &data); err != nil {
		return nil, fmt.Errorf("failed to parse JSON string: %w", err)
	}

	return j.SplitJSON(data, convertLists)
}

// Name returns the name of this chunking strategy.
// 返回分块策略名称。
func (j *JSONChunking) Name() string {
	return "JSONChunking"
}

// String returns a string representation of the JSON chunking strategy.
// 返回 JSON 分块策略的字符串表示。
func (j *JSONChunking) String() string {
	return fmt.Sprintf("JSONChunking(maxChunkSize=%d, minChunkSize=%d)",
		j.maxChunkSize, j.minChunkSize)
}
