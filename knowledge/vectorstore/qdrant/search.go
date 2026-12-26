package qdrant

import (
	"context"
	"fmt"
	"strings"

	"github.com/qdrant/go-client/qdrant"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// Search performs similarity search.
// 执行相似度搜索。
func (vs *VectorStore) Search(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query == nil {
		return nil, errQueryRequired
	}

	switch query.SearchMode {
	case vectorstore.SearchModeFilter:
		return vs.searchByFilter(ctx, query)
	case vectorstore.SearchModeKeyword:
		return vs.searchByKeyword(ctx, query)
	case vectorstore.SearchModeHybrid:
		return vs.searchByHybrid(ctx, query)
	default:
		return vs.searchByVector(ctx, query)
	}
}

// searchByVector performs dense vector similarity search.
// 执行稠密向量相似度搜索。
func (vs *VectorStore) searchByVector(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if len(query.Vector) == 0 {
		return nil, errVectorRequired
	}
	if len(query.Vector) != vs.opts.dimension {
		return nil, fmt.Errorf("%w: expected %d dimensions, got %d",
			ErrInvalidInput, vs.opts.dimension, len(query.Vector))
	}

	filter, err := vs.buildSearchFilter(query.Filter)
	if err != nil {
		return nil, err
	}

	limit := uint64(query.Limit)
	if limit == 0 {
		limit = uint64(vs.opts.maxResults)
	}

	// Build query based on vector configuration
	// 根据向量配置构建查询。
	var queryReq *qdrant.QueryPoints
	if vs.opts.bm25Enabled {
		// Named vector query
		// 命名向量查询。
		queryReq = &qdrant.QueryPoints{
			CollectionName: vs.opts.collectionName,
			Query:          qdrant.NewQueryDense(toFloat32Slice(query.Vector)),
			Using:          qdrant.PtrOf(vectorNameDense),
			Filter:         filter,
			Limit:          qdrant.PtrOf(limit),
			WithPayload:    qdrant.NewWithPayload(true),
		}
		if query.MinScore > 0 {
			queryReq.ScoreThreshold = qdrant.PtrOf(float32(query.MinScore))
		}
	} else {
		// Single vector query
		// 单向量查询。
		queryReq = &qdrant.QueryPoints{
			CollectionName: vs.opts.collectionName,
			Query:          qdrant.NewQuery(toFloat32Slice(query.Vector)...),
			Filter:         filter,
			Limit:          qdrant.PtrOf(limit),
			WithPayload:    qdrant.NewWithPayload(true),
		}
		if query.MinScore > 0 {
			queryReq.ScoreThreshold = qdrant.PtrOf(float32(query.MinScore))
		}
	}

	results, err := retry(ctx, vs.retryCfg, func() ([]*qdrant.ScoredPoint, error) {
		return vs.client.Query(ctx, queryReq)
	})
	if err != nil {
		return nil, fmt.Errorf("search in %q: %w", vs.opts.collectionName, err)
	}

	return toSearchResult(results), nil
}

// searchByFilter performs filter-only search without vector similarity.
// 仅按条件过滤，不计算向量相似度。
func (vs *VectorStore) searchByFilter(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	filter, err := vs.buildSearchFilter(query.Filter)
	if err != nil {
		return nil, err
	}

	limit := uint32(query.Limit)
	if limit == 0 {
		limit = uint32(vs.opts.maxResults)
	}

	points, err := retry(ctx, vs.retryCfg, func() ([]*qdrant.RetrievedPoint, error) {
		return vs.client.Scroll(ctx, &qdrant.ScrollPoints{
			CollectionName: vs.opts.collectionName,
			Filter:         filter,
			Limit:          qdrant.PtrOf(limit),
			WithPayload:    qdrant.NewWithPayload(true),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("filter search in %q: %w", vs.opts.collectionName, err)
	}

	return toFilterSearchResult(points), nil
}

// searchByKeyword performs BM25 sparse vector search.
// 使用 BM25 稀疏向量搜索。
func (vs *VectorStore) searchByKeyword(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if !vs.opts.bm25Enabled {
		return nil, fmt.Errorf("%w: keyword search requires WithBM25(true) option", ErrUnsupportedSearchMode)
	}
	if query.Query == "" {
		return nil, errQueryTextRequired
	}

	filter, err := vs.buildSearchFilter(query.Filter)
	if err != nil {
		return nil, err
	}

	limit := uint64(query.Limit)
	if limit == 0 {
		limit = uint64(vs.opts.maxResults)
	}

	// Use BM25 sparse vector search with Document inference
	// 使用文档推理执行 BM25 稀疏向量搜索。
	results, err := retry(ctx, vs.retryCfg, func() ([]*qdrant.ScoredPoint, error) {
		queryReq := &qdrant.QueryPoints{
			CollectionName: vs.opts.collectionName,
			Query: qdrant.NewQueryDocument(&qdrant.Document{
				Text:  query.Query,
				Model: defaultBM25Model,
			}),
			Using:       qdrant.PtrOf(vectorNameSparse),
			Filter:      filter,
			Limit:       qdrant.PtrOf(limit),
			WithPayload: qdrant.NewWithPayload(true),
		}
		if query.MinScore > 0 {
			queryReq.ScoreThreshold = qdrant.PtrOf(float32(query.MinScore))
		}
		return vs.client.Query(ctx, queryReq)
	})
	if err != nil {
		return nil, fmt.Errorf("keyword search in %q: %w", vs.opts.collectionName, err)
	}

	return toSearchResult(results), nil
}

// searchByHybrid performs hybrid search combining dense vectors and BM25.
// If BM25 is not enabled, it falls back to vector-only search.
// 结合稠密向量与 BM25 搜索，未启用 BM25 时回退到纯向量搜索。
func (vs *VectorStore) searchByHybrid(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if !vs.opts.bm25Enabled {
		if vs.opts.logger != nil {
			vs.opts.logger.Warn("hybrid search falling back to vector search: BM25 not enabled (use WithBM25(true) for full hybrid search)")
		}
		return vs.searchByVector(ctx, query)
	}

	if len(query.Vector) == 0 {
		return nil, errVectorRequired
	}
	if len(query.Vector) != vs.opts.dimension {
		return nil, fmt.Errorf("%w: expected %d dimensions, got %d",
			ErrInvalidInput, vs.opts.dimension, len(query.Vector))
	}
	if query.Query == "" {
		return nil, errQueryTextRequired
	}

	filter, err := vs.buildSearchFilter(query.Filter)
	if err != nil {
		return nil, err
	}

	limit := uint64(query.Limit)
	if limit == 0 {
		limit = uint64(vs.opts.maxResults)
	}

	// Prefetch more results for better fusion (capped to avoid excessive memory usage)
	// 预取更多结果以改善融合质量，并设置上限防止内存过高。
	prefetchLimit := limit * uint64(vs.opts.prefetchMultiplier)
	if prefetchLimit < minPrefetchLimit {
		prefetchLimit = minPrefetchLimit
	}
	if prefetchLimit > maxPrefetchLimit {
		prefetchLimit = maxPrefetchLimit
	}

	// Hybrid search with Prefetch + RRF fusion
	// 通过预取和倒数排名融合执行混合搜索。
	prefetches := []*qdrant.PrefetchQuery{
		// Dense vector search
		// 稠密向量搜索。
		{
			Query:  qdrant.NewQueryDense(toFloat32Slice(query.Vector)),
			Using:  qdrant.PtrOf(vectorNameDense),
			Filter: filter,
			Limit:  qdrant.PtrOf(prefetchLimit),
		},
		// BM25 sparse vector search
		// BM25 稀疏向量检索。
		{
			Query: qdrant.NewQueryDocument(&qdrant.Document{
				Text:  query.Query,
				Model: defaultBM25Model,
			}),
			Using:  qdrant.PtrOf(vectorNameSparse),
			Filter: filter,
			Limit:  qdrant.PtrOf(prefetchLimit),
		},
	}

	results, err := retry(ctx, vs.retryCfg, func() ([]*qdrant.ScoredPoint, error) {
		queryReq := &qdrant.QueryPoints{
			CollectionName: vs.opts.collectionName,
			Prefetch:       prefetches,
			Query:          qdrant.NewQueryFusion(qdrant.Fusion_RRF),
			Limit:          qdrant.PtrOf(limit),
			WithPayload:    qdrant.NewWithPayload(true),
		}
		if query.MinScore > 0 {
			queryReq.ScoreThreshold = qdrant.PtrOf(float32(query.MinScore))
		}
		return vs.client.Query(ctx, queryReq)
	})
	if err != nil {
		return nil, fmt.Errorf("hybrid search in %q: %w", vs.opts.collectionName, err)
	}

	return toSearchResult(results), nil
}

// buildSearchFilter converts a SearchFilter to a Qdrant Filter.
// 将搜索过滤器转为 Qdrant 过滤器。
func (vs *VectorStore) buildSearchFilter(filter *vectorstore.SearchFilter) (*qdrant.Filter, error) {
	if filter == nil {
		return nil, nil
	}

	var conditions []*qdrant.Condition

	// Add ID filter if present (uses special HasId condition)
	// 存在标识过滤条件时使用专用的标识匹配条件。
	if len(filter.IDs) > 0 {
		conditions = append(conditions, &qdrant.Condition{
			ConditionOneOf: &qdrant.Condition_HasId{
				HasId: &qdrant.HasIdCondition{
					HasId: stringsToPointIDs(filter.IDs),
				},
			},
		})
	}

	// Build metadata and filter conditions using the converter
	// 使用转换器构建元数据及过滤条件。
	var universalFilters []*searchfilter.UniversalFilterCondition

	for key, value := range filter.Metadata {
		if !strings.HasPrefix(key, source.MetadataFieldPrefix) {
			key = source.MetadataFieldPrefix + key
		}
		universalFilters = append(universalFilters, &searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorEqual,
			Field:    key,
			Value:    value,
		})
	}

	if filter.FilterCondition != nil {
		universalFilters = append(universalFilters, filter.FilterCondition)
	}

	// Convert universal filters to Qdrant filter
	// 将通用过滤器转换为 Qdrant 过滤器。
	if len(universalFilters) > 0 {
		converted, err := vs.filterConverter.Convert(&searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorAnd,
			Value:    universalFilters,
		})
		if err != nil {
			return nil, fmt.Errorf("convert filter: %w", err)
		}
		// Extract conditions from converted filter and add to our conditions
		// 提取转换后的条件并加入当前条件列表。
		if converted != nil {
			conditions = append(conditions, converted.Must...)
			conditions = append(conditions, converted.Should...)
			// MustNot needs special handling - wrap in a nested filter
			// 排除条件须包装为嵌套过滤器。
			if len(converted.MustNot) > 0 {
				conditions = append(conditions, qdrant.NewFilterAsCondition(&qdrant.Filter{MustNot: converted.MustNot}))
			}
		}
	}

	if len(conditions) == 0 {
		return nil, nil
	}

	return &qdrant.Filter{Must: conditions}, nil
}
