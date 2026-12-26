package chroma

import (
	"context"
	"fmt"
	"math"

	storage "github.com/aqcool/cool-agent-go/storage/chroma"
)

// SparseVector is a Chroma sparse embedding. Indices and Values must have the
// same length; Indices must be unique, strictly increasing, and fit in int32.
// 表示 Chroma 稀疏向量；索引和权重等长，索引须唯一、严格递增且在 int32 范围内。
type SparseVector struct {
	// Indices contains the non-zero dimensions in strictly increasing order.
	// 严格递增的非零维度索引。
	Indices []int `desc:"稀疏向量索引"`
	// Values contains one finite weight for each entry in Indices.
	// 每个索引对应一个有限权重。
	Values []float64 `desc:"稀疏向量分量值"`
}

// SparseEmbedder turns documents and queries into sparse vectors in one
// compatible vector space. Implementations must be safe for concurrent use.
// 将文档与查询编码到兼容的稀疏向量空间，实现须支持并发。
type SparseEmbedder interface {
	// EmbedDocument returns the sparse encoding of a stored document.
	// 返回存储文档的稀疏编码。
	EmbedDocument(ctx context.Context, text string) (SparseVector, error)
	// EmbedQuery returns the sparse encoding of a search query.
	// 返回搜索查询的稀疏编码。
	EmbedQuery(ctx context.Context, text string) (SparseVector, error)
}

// knnQuery returns an explicitly embedded sparse $knn query payload.
// 返回显式指定稀疏向量的近邻查询数据。
func (vs *VectorStore) knnQuery(ctx context.Context, query string) (any, error) {
	if vs.opts.sparseEmbedder == nil {
		return nil, fmt.Errorf("chroma: sparse search is not configured")
	}
	vec, err := vs.opts.sparseEmbedder.EmbedQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("chroma: sparse query embedder: %w", err)
	}
	return sparseVectorValue(vec)
}

func sparseVectorValue(vec SparseVector) (map[string]any, error) {
	if len(vec.Indices) != len(vec.Values) {
		return nil, fmt.Errorf("chroma: sparse embedder returned %d indices and %d values", len(vec.Indices), len(vec.Values))
	}
	previous := -1
	for i, index := range vec.Indices {
		if index < 0 || int64(index) > math.MaxInt32 {
			return nil, fmt.Errorf("chroma: sparse embedder returned invalid index %d at position %d", index, i)
		}
		if i > 0 && index <= previous {
			return nil, fmt.Errorf(
				"chroma: sparse embedder indices must be strictly increasing: index %d at position %d follows %d",
				index,
				i,
				previous,
			)
		}
		previous = index
		value := vec.Values[i]
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > math.MaxFloat32 {
			return nil, fmt.Errorf("chroma: sparse embedder returned invalid value at position %d", i)
		}
	}
	// Copy into non-nil slices so an empty vector encodes as "[]", not "null".
	// 复制到非 nil 切片，确保空向量编码为数组而非 null。
	indices := make([]int, len(vec.Indices))
	copy(indices, vec.Indices)
	values := make([]float64, len(vec.Values))
	copy(values, vec.Values)
	return map[string]any{
		"#type":   "sparse_vector",
		"indices": indices,
		"values":  values,
	}, nil
}

func (vs *VectorStore) attachSparseEmbedding(ctx context.Context, rec storage.RecordBatch, content string) error {
	if !vs.opts.sparseSearch || content == "" {
		return nil
	}
	embedding, err := vs.opts.sparseEmbedder.EmbedDocument(ctx, content)
	if err != nil {
		return fmt.Errorf("chroma: sparse document embedding: %w", err)
	}
	vec, err := sparseVectorValue(embedding)
	if err != nil {
		return fmt.Errorf("chroma: sparse document embedding: %w", err)
	}
	if len(rec.Metadatas) == 0 || rec.Metadatas[0] == nil {
		return nil
	}
	rec.Metadatas[0][vs.opts.sparseSearchKey] = vec
	return nil
}

func isSparseVectorValue(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if t, _ := m["#type"].(string); t == "sparse_vector" {
		return true
	}
	_, hasIdx := m["indices"]
	_, hasVal := m["values"]
	return hasIdx && hasVal
}
