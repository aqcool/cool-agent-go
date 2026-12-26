package clickhouse

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// defaultBatchSize is the page size used when GetMetadata has Limit=-1.
// 读取全部元数据时使用的分页大小。
const defaultBatchSize = 1000

// limitOrDefault returns limit when positive, or options.maxResults otherwise.
// 正限制值直接使用，否则取配置的最大结果数。
func (vs *VectorStore) limitOrDefault(limit int) int {
	if limit > 0 {
		return limit
	}
	return vs.option.maxResults
}

// Search dispatches to the Vector, Filter, Keyword, or Hybrid implementation.
// 按模式分派到向量、过滤、关键词或混合搜索。
func (vs *VectorStore) Search(ctx context.Context, query *vectorstore.SearchQuery) (*vectorstore.SearchResult, error) {
	if query == nil {
		return nil, errors.New("clickhouse: search query is required")
	}
	switch query.SearchMode {
	case vectorstore.SearchModeFilter:
		return vs.searchByFilter(ctx, query)
	case vectorstore.SearchModeKeyword:
		return vs.searchByKeyword(ctx, query)
	case vectorstore.SearchModeVector:
		return vs.searchByVector(ctx, query)
	case vectorstore.SearchModeHybrid:
		return vs.searchByHybrid(ctx, query)
	default:
		return nil, fmt.Errorf("clickhouse: unsupported SearchMode %d", query.SearchMode)
	}
}

// buildWherePredicate combines the IDs and the metadata or filter condition of a
// SearchFilter into one predicate.
// 将标识与元数据或过滤条件组合为一个谓词。
func (vs *VectorStore) buildWherePredicate(f *vectorstore.SearchFilter) (predicate, error) {
	if f == nil {
		return predicate{}, nil
	}
	expr, err := vs.buildFilterFromSearch(f)
	if err != nil {
		return predicate{}, err
	}
	return vs.idPredicate(f.IDs).and(expr), nil
}

// searchByVector performs KNN vector search with optional expression prefiltering.
// 执行近邻向量搜索，可先用表达式过滤。
func (vs *VectorStore) searchByVector(
	ctx context.Context,
	q *vectorstore.SearchQuery,
) (*vectorstore.SearchResult, error) {
	if len(q.Vector) != vs.option.vectorDimension {
		return nil, fmt.Errorf("%w: want=%d got=%d",
			errVectorDimMismatch, vs.option.vectorDimension, len(q.Vector))
	}
	where, err := vs.buildWherePredicate(q.Filter)
	if err != nil {
		return nil, err
	}
	whereSQL, whereArgs := where.whereClause()
	distanceExpr := fmt.Sprintf("%s(%s, ?)", vs.option.metric.distanceFunction(), vs.option.embeddingFieldName)
	cols := append(append([]string{}, vs.selectColumns()...), distanceExpr+" AS _distance")
	sql := fmt.Sprintf("SELECT %s FROM %s FINAL%s ORDER BY _distance %s LIMIT ?",
		strings.Join(cols, ", "), vs.option.tableName, whereSQL, vs.option.metric.orderByDirection())
	args := append([]any{q.Vector}, whereArgs...)
	args = append(args, vs.limitOrDefault(q.Limit))

	docs, err := vs.queryScored(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return &vectorstore.SearchResult{Results: applyMinScore(docs, q.MinScore)}, nil
}

// queryScored executes a query whose trailing column is the raw distance/product
// and returns the rows as scored documents with the metric-normalized score.
// 执行末列为原始距离或内积的查询，按度量归一化后返回带分数的文档。
func (vs *VectorStore) queryScored(ctx context.Context, sql string, args ...any) ([]*vectorstore.ScoredDocument, error) {
	rows, err := vs.client.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: search: %w", err)
	}
	defer rows.Close()
	var out []*vectorstore.ScoredDocument
	for rows.Next() {
		var raw float64
		r, err := vs.scanRow(rows, &raw)
		if err != nil {
			return nil, err
		}
		if r == nil {
			continue
		}
		doc, _, err := vs.rowToDoc(r)
		if err != nil {
			return nil, err
		}
		out = append(out, &vectorstore.ScoredDocument{Document: doc, Score: vs.option.metric.toScore(raw)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("clickhouse: search: %w", err)
	}
	return out, nil
}

// searchByFilter performs a filter-only scan without vector computation.
// 仅按过滤条件扫描，不进行向量计算。
func (vs *VectorStore) searchByFilter(
	ctx context.Context,
	q *vectorstore.SearchQuery,
) (*vectorstore.SearchResult, error) {
	// Return no results when Filter mode has no constraints to avoid a full scan.
	// 纯过滤模式无约束时返回空结果，避免全表扫描。
	if q.Filter == nil ||
		(len(q.Filter.IDs) == 0 && len(q.Filter.Metadata) == 0 && q.Filter.FilterCondition == nil) {
		return &vectorstore.SearchResult{Results: nil}, nil
	}
	where, err := vs.buildWherePredicate(q.Filter)
	if err != nil {
		return nil, err
	}
	// No effective constraint: avoid a full scan.
	// 无有效约束，避免全表扫描。
	if where.empty() {
		return &vectorstore.SearchResult{Results: nil}, nil
	}
	whereSQL, whereArgs := where.whereClause()
	sql := fmt.Sprintf("%s%s LIMIT ?", vs.buildSelectSQL(), whereSQL)
	args := append(whereArgs, vs.limitOrDefault(q.Limit))

	rows, err := vs.client.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: filter search: %w", err)
	}
	defer rows.Close()
	var out []*vectorstore.ScoredDocument
	for rows.Next() {
		r, err := vs.scanRow(rows, nil)
		if err != nil {
			return nil, err
		}
		if r == nil {
			continue
		}
		doc, _, err := vs.rowToDoc(r)
		if err != nil {
			return nil, err
		}
		out = append(out, &vectorstore.ScoredDocument{Document: doc, Score: 0})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("clickhouse: filter search: %w", err)
	}
	return &vectorstore.SearchResult{Results: out}, nil
}

// searchByKeyword performs a substring keyword match on the content column.
// ClickHouse has no built-in BM25 here, so a case-insensitive substring match is
// used. Results carry no meaningful similarity score.
// 在内容列中忽略大小写匹配子串；此处未使用 BM25，结果没有实际相似度分数。
func (vs *VectorStore) searchByKeyword(
	ctx context.Context,
	q *vectorstore.SearchQuery,
) (*vectorstore.SearchResult, error) {
	if q.Query == "" {
		return nil, errors.New("clickhouse: keyword is required for keyword search")
	}
	where, err := vs.buildWherePredicate(q.Filter)
	if err != nil {
		return nil, err
	}
	combined := vs.keywordPredicate(q.Query).and(where)
	whereSQL, whereArgs := combined.whereClause()
	sql := fmt.Sprintf("%s%s LIMIT ?", vs.buildSelectSQL(), whereSQL)
	args := append(whereArgs, vs.limitOrDefault(q.Limit))

	rows, err := vs.client.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: keyword search: %w", err)
	}
	defer rows.Close()
	var out []*vectorstore.ScoredDocument
	for rows.Next() {
		r, err := vs.scanRow(rows, nil)
		if err != nil {
			return nil, err
		}
		if r == nil {
			continue
		}
		doc, _, err := vs.rowToDoc(r)
		if err != nil {
			return nil, err
		}
		out = append(out, &vectorstore.ScoredDocument{Document: doc, Score: 0})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("clickhouse: keyword search: %w", err)
	}
	return &vectorstore.SearchResult{Results: out}, nil
}

// searchByHybrid combines a keyword prefilter with vector ranking: the content
// must contain the query text, and the remaining candidates are ranked by vector
// similarity.
// 先要求内容包含查询文本，再按向量相似度对候选排序。
func (vs *VectorStore) searchByHybrid(
	ctx context.Context,
	q *vectorstore.SearchQuery,
) (*vectorstore.SearchResult, error) {
	if q.Query == "" {
		return nil, errors.New("clickhouse: query is required for hybrid search")
	}
	if len(q.Vector) != vs.option.vectorDimension {
		return nil, fmt.Errorf("%w: want=%d got=%d",
			errVectorDimMismatch, vs.option.vectorDimension, len(q.Vector))
	}
	where, err := vs.buildWherePredicate(q.Filter)
	if err != nil {
		return nil, err
	}
	combined := vs.keywordPredicate(q.Query).and(where)
	whereSQL, whereArgs := combined.whereClause()
	distanceExpr := fmt.Sprintf("%s(%s, ?)", vs.option.metric.distanceFunction(), vs.option.embeddingFieldName)
	cols := append(append([]string{}, vs.selectColumns()...), distanceExpr+" AS _distance")
	sql := fmt.Sprintf("SELECT %s FROM %s FINAL%s ORDER BY _distance %s LIMIT ?",
		strings.Join(cols, ", "), vs.option.tableName, whereSQL, vs.option.metric.orderByDirection())
	args := append([]any{q.Vector}, whereArgs...)
	args = append(args, vs.limitOrDefault(q.Limit))

	docs, err := vs.queryScored(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return &vectorstore.SearchResult{Results: applyMinScore(docs, q.MinScore)}, nil
}

// applyMinScore retains documents whose score is at least minScore.
// Non-positive thresholds disable filtering.
// 只保留达到最低分的文档，非正阈值禁用过滤。
func applyMinScore(docs []*vectorstore.ScoredDocument, minScore float64) []*vectorstore.ScoredDocument {
	if minScore <= 0 {
		return docs
	}
	// A fresh slice is allocated instead of reusing docs[:0], which would
	// overwrite the caller's backing array.
	// 分配新切片，避免复用原切片覆盖调用方的底层数组。
	out := make([]*vectorstore.ScoredDocument, 0, len(docs))
	for _, d := range docs {
		if d.Score >= minScore {
			out = append(out, d)
		}
	}
	return out
}
