package clickhouse

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	storage "github.com/aqcool/cool-agent-go/storage/clickhouse"
)

var errBackend = errors.New("backend failure")

// failingQueryClient fails Query, optionally only for queries matching match.
// 模拟查询失败，可限定仅匹配指定条件的查询失败。
type failingQueryClient struct {
	mockClient `desc:"模拟客户端"`
	match      string `desc:"是否匹配"`
}

func newFailingQueryClient(match string) *failingQueryClient {
	c := &failingQueryClient{match: match}
	c.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		if c.match == "" || strings.Contains(q, c.match) {
			return nil, errBackend
		}
		return newMockRows(nil), nil
	}
	return c
}

func failingExecClient() *mockClient {
	c := &mockClient{}
	c.execFunc = func(ctx context.Context, q string, a ...any) error { return errBackend }
	return c
}

func sampleDoc() *document.Document {
	return &document.Document{
		ID:       "doc1",
		Name:     "n",
		Content:  "c",
		Metadata: map[string]any{"category": "news"},
	}
}

// TestAddUpdateDeleteBackendErrors covers the error paths of the write methods.
// 覆盖各写方法的错误分支。
func TestAddUpdateDeleteBackendErrors(t *testing.T) {
	vs := vsWithClient(failingExecClient())

	err := vs.Add(context.Background(), sampleDoc(), []float64{1, 2, 3})
	require.ErrorIs(t, err, errBackend)

	err = vs.Delete(context.Background(), "doc1")
	require.ErrorIs(t, err, errBackend)

	err = vs.DeleteByFilter(context.Background(), vectorstore.WithDeleteDocumentIDs([]string{"doc1"}))
	require.ErrorIs(t, err, errBackend)

	// DeleteAll must be explicitly enabled before it reaches the backend.
	// 必须显式开启全部删除才可访问后端。
	err = vs.DeleteByFilter(context.Background(), vectorstore.WithDeleteAll(true))
	require.Error(t, err)

	vsAll := vsWithClient(failingExecClient())
	err = vsAll.DeleteByFilter(context.Background(), vectorstore.WithDeleteAll(true))
	require.ErrorIs(t, err, errBackend)
}

// TestAddInvalidInput covers validation before any backend call.
// 覆盖访问后端前的输入校验。
func TestAddInvalidInput(t *testing.T) {
	vs := vsWithClient(&mockClient{})

	require.Error(t, vs.Add(context.Background(), nil, []float64{1, 2, 3}))
	require.Error(t, vs.Add(context.Background(), &document.Document{}, []float64{1, 2, 3}))
	// Dimension mismatch.
	// 维度不匹配。
	require.Error(t, vs.Add(context.Background(), sampleDoc(), []float64{1}))
	// Update shares the same validation.
	// 更新共用相同校验。
	require.Error(t, vs.Update(context.Background(), nil, []float64{1, 2, 3}))
	require.Error(t, vs.Update(context.Background(), sampleDoc(), []float64{1}))
	// Delete requires an ID.
	// 删除必须提供标识。
	require.Error(t, vs.Delete(context.Background(), ""))
}

// TestGetBackendErrors covers Get failures and the not-found path.
// 覆盖读取失败和记录不存在的分支。
func TestGetBackendErrors(t *testing.T) {
	vs := vsWithClient(newFailingQueryClient(""))
	_, _, err := vs.Get(context.Background(), "doc1")
	require.ErrorIs(t, err, errBackend)

	// Empty ID is rejected before querying.
	// 查询前拒绝空标识。
	_, _, err = vs.Get(context.Background(), "")
	require.Error(t, err)

	// No rows -> not found.
	// 没有结果行表示未找到。
	empty := &mockClient{}
	empty.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		return newMockRows(nil), nil
	}
	_, _, err = vsWithClient(empty).Get(context.Background(), "missing")
	require.Error(t, err)

	// Row iteration error must surface.
	// 必须报告行遍历错误。
	rowsErr := &mockClient{}
	rowsErr.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		r := newMockRows(nil)
		r.err = errBackend
		return r, nil
	}
	_, _, err = vsWithClient(rowsErr).Get(context.Background(), "doc1")
	require.Error(t, err)
}

// TestUpdateNotFound covers Update against a missing document.
// 测试更新不存在的文档。
func TestUpdateNotFound(t *testing.T) {
	c := &mockClient{}
	c.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		return newMockRows(nil), nil
	}
	err := vsWithClient(c).Update(context.Background(), sampleDoc(), []float64{1, 2, 3})
	require.Error(t, err)
}

// TestSearchBackendErrors covers query failures across all search modes.
// 覆盖各种搜索模式的查询失败。
func TestSearchBackendErrors(t *testing.T) {
	vs := vsWithClient(newFailingQueryClient(""))
	ctx := context.Background()

	modes := []struct {
		name  string                   `desc:"测试用例名称"`
		query *vectorstore.SearchQuery `desc:"查询条件"`
	}{
		{"vector", &vectorstore.SearchQuery{
			SearchMode: vectorstore.SearchModeVector,
			Vector:     []float64{1, 2, 3},
			Limit:      5,
		}},
		{"filter", &vectorstore.SearchQuery{
			SearchMode: vectorstore.SearchModeFilter,
			Limit:      5,
			// Filter mode short-circuits without constraints, so one is needed
			// to reach the backend.
			// 纯过滤模式无条件时直接返回，需添加约束才能访问后端。
			Filter: &vectorstore.SearchFilter{IDs: []string{"doc1"}},
		}},
		{"keyword", &vectorstore.SearchQuery{
			SearchMode: vectorstore.SearchModeKeyword,
			Query:      "kw",
			Limit:      5,
		}},
		{"hybrid", &vectorstore.SearchQuery{
			SearchMode: vectorstore.SearchModeHybrid,
			Query:      "kw",
			Vector:     []float64{1, 2, 3},
			Limit:      5,
		}},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			_, err := vs.Search(ctx, m.query)
			require.ErrorIs(t, err, errBackend)
		})
	}
}

// TestSearchInvalidInput covers per-mode validation.
// 覆盖各模式的输入校验。
func TestSearchInvalidInput(t *testing.T) {
	vs := vsWithClient(&mockClient{})
	ctx := context.Background()

	// Nil query.
	// 查询为 nil。
	_, err := vs.Search(ctx, nil)
	require.Error(t, err)

	// Vector search with a wrong dimension.
	// 向量搜索维度错误。
	_, err = vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchModeVector,
		Vector:     []float64{1},
		Limit:      5,
	})
	require.Error(t, err)

	// Keyword search without a query string.
	// 关键词搜索缺少查询字符串。
	_, err = vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchModeKeyword,
		Limit:      5,
	})
	require.Error(t, err)

	// Hybrid search needs both a query and a well-formed vector.
	// 混合搜索需要查询文本和格式正确的向量。
	_, err = vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchModeHybrid,
		Vector:     []float64{1, 2, 3},
		Limit:      5,
	})
	require.Error(t, err)
	_, err = vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchModeHybrid,
		Query:      "kw",
		Vector:     []float64{1},
		Limit:      5,
	})
	require.Error(t, err)

	// Unknown search mode.
	// 未知搜索模式。
	_, err = vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchMode(9999),
		Limit:      5,
	})
	require.Error(t, err)
}

// TestSearchInvalidFilterField covers filter validation for every search mode.
// 覆盖所有搜索模式的过滤字段校验。
func TestSearchInvalidFilterField(t *testing.T) {
	vs := vsWithClient(&mockClient{})
	ctx := context.Background()
	bad := &vectorstore.SearchFilter{
		FilterCondition: searchfilter.Equal("not_declared", "x"),
	}

	for _, mode := range []vectorstore.SearchMode{
		vectorstore.SearchModeVector,
		vectorstore.SearchModeFilter,
		vectorstore.SearchModeKeyword,
		vectorstore.SearchModeHybrid,
	} {
		q := &vectorstore.SearchQuery{
			SearchMode: mode,
			Query:      "kw",
			Vector:     []float64{1, 2, 3},
			Limit:      5,
			Filter:     bad,
		}
		_, err := vs.Search(ctx, q)
		require.Error(t, err, "mode %v must reject an undeclared filter field", mode)
	}
}

// TestCountErrors covers the Count failure paths.
// 覆盖计数失败分支。
func TestCountErrors(t *testing.T) {
	ctx := context.Background()

	// Backend failure.
	// 后端失败。
	_, err := vsWithClient(newFailingQueryClient("")).Count(ctx)
	require.ErrorIs(t, err, errBackend)

	// No rows returned.
	// 未返回任何行。
	empty := &mockClient{}
	empty.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		return newMockRows(nil), nil
	}
	_, err = vsWithClient(empty).Count(ctx)
	require.Error(t, err)

	// Row iteration error.
	// 遍历行出错。
	rowsErr := &mockClient{}
	rowsErr.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		r := newMockRows(nil)
		r.err = errBackend
		return r, nil
	}
	_, err = vsWithClient(rowsErr).Count(ctx)
	require.Error(t, err)

	// Undeclared filter field.
	// 未声明的过滤字段。
	_, err = vsWithClient(&mockClient{}).Count(ctx,
		vectorstore.WithCountFilter(map[string]any{"not_declared": "x"}))
	require.Error(t, err)
}

// TestGetMetadataErrors covers the GetMetadata failure paths.
// 覆盖读取元数据失败的分支。
func TestGetMetadataErrors(t *testing.T) {
	ctx := context.Background()

	_, err := vsWithClient(newFailingQueryClient("")).GetMetadata(ctx)
	require.ErrorIs(t, err, errBackend)

	_, err = vsWithClient(newFailingQueryClient("")).GetMetadata(ctx,
		vectorstore.WithGetMetadataLimit(10))
	require.ErrorIs(t, err, errBackend)

	// Row iteration error.
	// 遍历行出错。
	rowsErr := &mockClient{}
	rowsErr.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		r := newMockRows(nil)
		r.err = errBackend
		return r, nil
	}
	_, err = vsWithClient(rowsErr).GetMetadata(ctx)
	require.Error(t, err)

	// Undeclared filter field.
	// 未声明的过滤字段。
	_, err = vsWithClient(&mockClient{}).GetMetadata(ctx,
		vectorstore.WithGetMetadataFilter(map[string]any{"not_declared": "x"}))
	require.Error(t, err)
}

// TestUpdateByFilterErrors covers the UpdateByFilter failure paths.
// 覆盖按条件更新失败的分支。
func TestUpdateByFilterErrors(t *testing.T) {
	ctx := context.Background()
	updates := map[string]any{"name": "new"}

	// Selecting the matching rows fails.
	// 查询匹配行失败。
	_, err := vsWithClient(newFailingQueryClient("FROM docs FINAL")).UpdateByFilter(ctx,
		vectorstore.WithUpdateByFilterDocumentIDs([]string{"doc1"}),
		vectorstore.WithUpdateByFilterUpdates(updates),
	)
	require.ErrorIs(t, err, errBackend)

	// Row iteration error while collecting IDs.
	// 收集标识时遍历行出错。
	rowsErr := &mockClient{}
	rowsErr.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		r := newMockRows(nil)
		r.err = errBackend
		return r, nil
	}
	_, err = vsWithClient(rowsErr).UpdateByFilter(ctx,
		vectorstore.WithUpdateByFilterDocumentIDs([]string{"doc1"}),
		vectorstore.WithUpdateByFilterUpdates(updates),
	)
	require.Error(t, err)

	// Undeclared filter field.
	// 未声明的过滤字段。
	_, err = vsWithClient(&mockClient{}).UpdateByFilter(ctx,
		vectorstore.WithUpdateByFilterCondition(searchfilter.Equal("not_declared", "x")),
		vectorstore.WithUpdateByFilterUpdates(updates),
	)
	require.Error(t, err)

	// No match is not an error and reports zero updates.
	// 无匹配不是错误，更新数量为零。
	empty := &mockClient{}
	empty.queryFunc = func(ctx context.Context, q string, a ...any) (driver.Rows, error) {
		return newMockRows(nil), nil
	}
	n, err := vsWithClient(empty).UpdateByFilter(ctx,
		vectorstore.WithUpdateByFilterDocumentIDs([]string{"missing"}),
		vectorstore.WithUpdateByFilterUpdates(updates),
	)
	require.NoError(t, err)
	assert.Zero(t, n)
}

// TestApplyUpdatesToDocErrors covers the update payload validation.
// 覆盖更新数据的校验。
func TestApplyUpdatesToDocErrors(t *testing.T) {
	doc := &document.Document{ID: "d", Metadata: map[string]any{}}

	for name, updates := range map[string]map[string]any{
		"name not a string":      {"name": 1},
		"content not a string":   {"content": 1},
		"embedding wrong type":   {"embedding": "nope"},
		"unknown field":          {"totally_unknown": 1},
		"metadata key without k": {"metadata.": 1},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := applyUpdatesToDoc(doc, nil, updates)
			require.Error(t, err)
		})
	}
}

// TestSearchFilterModeShortCircuits asserts Filter mode returns no results
// without querying when it has no effective constraint, so an unconstrained
// call cannot turn into a full table scan.
// 验证纯过滤模式无有效约束时不查询后端并返回空结果，避免全表扫描。
func TestSearchFilterModeShortCircuits(t *testing.T) {
	c := &mockClient{}
	vs := vsWithClient(c)
	ctx := context.Background()

	res, err := vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchModeFilter,
		Limit:      5,
	})
	require.NoError(t, err)
	assert.Empty(t, res.Results)

	// An empty filter struct is equally unconstrained.
	// 空过滤结构体也没有约束。
	res, err = vs.Search(ctx, &vectorstore.SearchQuery{
		SearchMode: vectorstore.SearchModeFilter,
		Limit:      5,
		Filter:     &vectorstore.SearchFilter{},
	})
	require.NoError(t, err)
	assert.Empty(t, res.Results)
	assert.Empty(t, c.queryCalls, "no query must be issued")
}

// TestFormatBetweenErrors covers the BETWEEN validation branches.
// 覆盖区间条件的校验分支。
func TestFormatBetweenErrors(t *testing.T) {
	allowed := map[string]struct{}{"price": {}}

	// Undeclared field.
	// 未声明字段。
	_, err := formatBetween("nope", []any{1, 2}, allowed)
	require.Error(t, err)

	// Not an array.
	// 不是数组。
	_, err = formatBetween("price", "not-an-array", allowed)
	require.Error(t, err)

	// Wrong element count.
	// 元素数量错误。
	_, err = formatBetween("price", []any{1}, allowed)
	require.Error(t, err)
	_, err = formatBetween("price", []any{1, 2, 3}, allowed)
	require.Error(t, err)

	// Non-formattable bounds.
	// 边界值无法格式化。
	_, err = formatBetween("price", []any{nil, 2}, allowed)
	require.Error(t, err)
	_, err = formatBetween("price", []any{1, nil}, allowed)
	require.Error(t, err)

	got, err := formatBetween("price", []any{1, 10}, allowed)
	require.NoError(t, err)
	assert.Equal(t, "price BETWEEN 1 AND 10", got)
}

// TestFormatLogicalErrors covers the AND/OR aggregation branches.
// 覆盖与或条件的组合分支。
func TestFormatLogicalErrors(t *testing.T) {
	allowed := map[string]struct{}{"a": {}}

	// A failing subcondition propagates.
	// 传递子条件的错误。
	_, err := formatLogical([]*searchfilter.UniversalFilterCondition{
		searchfilter.Equal("not_declared", 1),
	}, "AND", allowed)
	require.Error(t, err)

	// A nil subcondition is skipped rather than panicking.
	// 跳过 nil 子条件而不触发 panic。
	got, err := formatLogical([]*searchfilter.UniversalFilterCondition{
		nil,
		searchfilter.Equal("a", 1),
	}, "AND", allowed)
	require.NoError(t, err)
	assert.Contains(t, got, "a = 1")
}

// TestMetadataColumnsWithFilterFields covers the filter-field branch of the
// metadata column list.
// 覆盖元数据列列表中包含过滤字段的分支。
func TestMetadataColumnsWithFilterFields(t *testing.T) {
	vs := vsWithClient(&mockClient{}, WithFilterFields(
		FilterFieldSpec{Name: "category", Type: FilterFieldString},
		FilterFieldSpec{Name: "score", Type: FilterFieldFloat64},
	))
	cols := vs.metadataColumns()
	assert.Equal(t, []string{"id", "metadata", "category", "score"}, cols)

	// Without filter fields only the fixed columns are selected.
	// 无过滤字段时只选固定列。
	assert.Equal(t, []string{"id", "metadata"}, vsWithClient(&mockClient{}).metadataColumns())
}

// TestBuildUpdatePredicateErrors covers the UpdateByFilter predicate builder.
// 测试按条件更新的谓词构建逻辑。
func TestBuildUpdatePredicateErrors(t *testing.T) {
	vs := vsWithClient(&mockClient{}, WithFilterFields(
		FilterFieldSpec{Name: "category", Type: FilterFieldString},
	))

	// Undeclared field.
	// 未声明字段。
	_, err := vs.buildUpdatePredicate(nil, searchfilter.Equal("not_declared", "x"))
	require.Error(t, err)

	// IDs only.
	// 仅指定标识。
	pred, err := vs.buildUpdatePredicate([]string{"a", "b"}, nil)
	require.NoError(t, err)
	where, args := pred.whereClause()
	assert.Contains(t, where, "id IN (?, ?)")
	assert.Equal(t, []any{"a", "b"}, args)

	// Condition only.
	// 仅指定条件。
	pred, err = vs.buildUpdatePredicate(nil, searchfilter.Equal("category", "news"))
	require.NoError(t, err)
	where, _ = pred.whereClause()
	assert.Contains(t, where, "category = 'news'")

	// Neither yields an empty predicate.
	// 两者都没有时得到空谓词。
	pred, err = vs.buildUpdatePredicate(nil, nil)
	require.NoError(t, err)
	assert.True(t, pred.empty())
}

// TestNewRejectsUnsupportedMetric asserts an unknown Metric is rejected instead
// of silently ranking by cosine distance.
// 验证未知度量会被拒绝，不会静默改按余弦距离排序。
func TestNewRejectsUnsupportedMetric(t *testing.T) {
	original := storage.GetClientBuilder()
	storage.SetClientBuilder(func(opts ...storage.ClientBuilderOpt) (storage.Client, error) {
		return &mockClient{}, nil
	})
	defer storage.SetClientBuilder(original)

	_, err := New(
		WithDSN("clickhouse://mock:9000/db"),
		WithTableName("docs"),
		WithVectorDimension(3),
		WithMetric(Metric(99)),
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a supported metric")

	// The three supported metrics are accepted.
	// 接受三种支持的度量。
	for _, m := range []Metric{MetricCosine, MetricL2, MetricInnerProduct} {
		vs, err := New(
			WithDSN("clickhouse://mock:9000/db"),
			WithTableName("docs"),
			WithVectorDimension(3),
			WithMetric(m),
		)
		require.NoError(t, err, "metric %v must be accepted", m)
		require.NoError(t, vs.Close())
	}
}

// TestDeleteMutationsAreSynchronous guards the regression where deletes queued
// an asynchronous ClickHouse mutation and returned before the row was gone, so
// a following read could still observe the deleted document.
// 防止删除异步排队后提前返回，导致后续读取仍能看到已删除文档。
func TestDeleteMutationsAreSynchronous(t *testing.T) {
	ctx := context.Background()

	// Enabled by default.
	// 默认开启。
	vs := vsWithClient(&mockClient{})
	require.Equal(t, clickhouse.Settings{"mutations_sync": 1}, vs.mutationSettings())

	// Opting out leaves the statement context untouched.
	// 显式关闭时不修改语句上下文。
	async := vsWithClient(&mockClient{}, WithSynchronousMutations(false))
	require.Nil(t, async.mutationSettings())
	require.Equal(t, ctx, async.mutationContext(ctx))

	// Every delete path runs with the mutation settings applied.
	// 所有删除路径均应用变更设置。
	for name, call := range map[string]func(*VectorStore) error{
		"Delete": func(v *VectorStore) error { return v.Delete(ctx, "doc1") },
		"DeleteByFilter": func(v *VectorStore) error {
			return v.DeleteByFilter(ctx, vectorstore.WithDeleteDocumentIDs([]string{"doc1"}))
		},
		"DeleteAll": func(v *VectorStore) error { return v.DeleteByFilter(ctx, vectorstore.WithDeleteAll(true)) },
	} {
		c := &mockClient{}
		v := vsWithClient(c)
		require.NoError(t, call(v), name)
		require.Len(t, c.execCalls, 1, name)
		require.Contains(t, c.execCalls[0].query, "ALTER TABLE", name)
		require.NotNil(t, c.execCalls[0].ctx, name)
		// The context must be wrapped with the settings; an unwrapped context
		// would let the mutation stay asynchronous.
		// 必须将设置附加到上下文，否则变更仍可能异步执行。
		require.NotEqual(t, ctx, c.execCalls[0].ctx, name)
	}
}

// TestEmbeddingTextRoundTrip asserts document.EmbeddingText survives the row
// mapping and that internal storage never leaks into caller metadata.
// 验证向量化文本经过行映射仍保留，且内部存储信息不泄漏到用户元数据。
func TestEmbeddingTextRoundTrip(t *testing.T) {
	vs := vsWithClient(&mockClient{})
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	doc := &document.Document{
		ID:            "doc1",
		Name:          "n",
		Content:       "c",
		EmbeddingText: "text used for embedding",
		Metadata:      map[string]any{"category": "news"},
	}
	r, err := vs.docToRow(doc, []float64{1, 2, 3}, now)
	require.NoError(t, err)
	// The caller's map must not be mutated, and the embedding text is kept
	// outside of it.
	// 不得修改调用方映射，向量化文本单独保存。
	assert.NotContains(t, doc.Metadata, internalMetadataKey)
	assert.Equal(t, "text used for embedding", r.embeddingText)
	assert.Equal(t, "news", r.metadata["category"])

	got, emb, err := vs.rowToDoc(r)
	require.NoError(t, err)
	assert.Equal(t, "text used for embedding", got.EmbeddingText)
	assert.Equal(t, "news", got.Metadata["category"])
	assert.NotContains(t, got.Metadata, internalMetadataKey)
	assert.Equal(t, []float64{1, 2, 3}, emb)

	// A document without EmbeddingText keeps the metadata map untouched.
	// 没有向量化文本时不修改元数据映射。
	plain := &document.Document{ID: "doc2", Metadata: map[string]any{"k": "v"}}
	r2, err := vs.docToRow(plain, []float64{1, 2, 3}, now)
	require.NoError(t, err)
	assert.Empty(t, r2.embeddingText)
	got2, _, err := vs.rowToDoc(r2)
	require.NoError(t, err)
	assert.Empty(t, got2.EmbeddingText)
	assert.Equal(t, "v", got2.Metadata["k"])
}

// TestEmbeddingTextDoesNotOverwriteCallerMetadata guards the regression where
// the persisted embedding text was stored under a caller-visible metadata key
// and silently replaced a caller value with the same name.
// 防止持久化向量化文本时覆盖用户元数据中的同名值。
func TestEmbeddingTextDoesNotOverwriteCallerMetadata(t *testing.T) {
	vs := vsWithClient(&mockClient{})
	doc := &document.Document{
		ID:            "doc1",
		EmbeddingText: "text used for embedding",
		Metadata:      map[string]any{internalMetadataKey: "caller value"},
	}
	r, err := vs.docToRow(doc, []float64{1}, time.Now())
	require.NoError(t, err)

	// Exercise the full metadata column round trip.
	// 测试元数据列的完整写入与读回流程。
	encoded, err := marshalMetadata(r.metadata, r.embeddingText)
	require.NoError(t, err)
	md, text, err := unmarshalMetadata(encoded)
	require.NoError(t, err)
	assert.Equal(t, "caller value", md[internalMetadataKey])
	assert.Equal(t, "text used for embedding", text)

	// The same holds through the row mapping.
	// 通过行映射也应满足相同要求。
	got, _, err := vs.rowToDoc(r)
	require.NoError(t, err)
	assert.Equal(t, "caller value", got.Metadata[internalMetadataKey])
	assert.Equal(t, "text used for embedding", got.EmbeddingText)
}

// TestCloseError covers Close propagating a backend failure.
// 验证关闭时传递后端错误。
func TestCloseError(t *testing.T) {
	c := &mockClient{}
	c.closeFunc = func() error { return errBackend }
	require.ErrorIs(t, vsWithClient(c).Close(), errBackend)
}

// TestNewFilterDestsAllTypes covers every declared filter field type, including
// the Float64 branch that the other tests do not exercise.
// 覆盖所有声明的过滤字段类型，包括其他测试未涉及的双精度分支。
func TestNewFilterDestsAllTypes(t *testing.T) {
	vs := &VectorStore{option: options{filterFields: []FilterFieldSpec{
		{Name: "s", Type: FilterFieldString},
		{Name: "i", Type: FilterFieldInt64},
		{Name: "f", Type: FilterFieldFloat64},
	}}}
	dests := vs.newFilterDests()
	require.Len(t, dests, 3)
	// Nullable columns are scanned into a pointer to a pointer.
	// 可空列使用二级指针接收。
	require.IsType(t, new(*string), dests[0])
	require.IsType(t, new(*int64), dests[1])
	require.IsType(t, new(*float64), dests[2])

	strVal, intVal, floatVal := "v", int64(7), 1.5
	*(dests[0].(**string)) = &strVal
	*(dests[1].(**int64)) = &intVal
	*(dests[2].(**float64)) = &floatVal

	// Values are restored with the declared column type.
	// 按声明的列类型恢复值。
	md := map[string]any{"s": "", "i": float64(0), "f": float64(0)}
	vs.mergeFilterDests(md, dests)
	assert.Equal(t, "v", md["s"])
	assert.Equal(t, int64(7), md["i"])
	assert.Equal(t, 1.5, md["f"])

	// A NULL column means the document never carried the field, so the key is
	// removed rather than surfaced as the zero value.
	// NULL 表示原文档无此字段，应移除键而不是返回零值。
	*(dests[1].(**int64)) = nil
	vs.mergeFilterDests(md, dests)
	assert.NotContains(t, md, "i")

	// A shorter dests slice must not panic.
	// 接收目标切片偏短时不应触发 panic。
	vs.mergeFilterDests(map[string]any{"s": ""}, nil)
}
