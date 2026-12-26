// Package elasticsearch provides Elasticsearch-based vector storage implementation.
// 提供基于 Elasticsearch 的向量存储。
package elasticsearch

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/elastic/go-elasticsearch/v9/typedapi/esdsl"
	"github.com/elastic/go-elasticsearch/v9/typedapi/types"
	"github.com/elastic/go-elasticsearch/v9/typedapi/types/enums/textquerytype"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
)

const (
	// scriptParamQueryVector is the name of the script parameter for the query vector.
	// 查询向量在脚本中的参数名。
	scriptParamQueryVector = "query_vector"
)

// buildVectorSearchQuery builds a vector similarity search query.
// 构建向量相似度查询。
func (vs *VectorStore) buildVectorSearchQuery(query *vectorstore.SearchQuery) (*types.SearchRequestBody, error) {
	if len(query.Vector) == 0 {
		return nil, fmt.Errorf("elasticsearch query vector cannot be empty for %s", query.Query)
	}

	if len(query.Vector) != vs.option.vectorDimension {
		return nil, fmt.Errorf("elasticsearch query vector dimension %d does not match expected dimension %d", len(query.Vector), vs.option.vectorDimension)
	}
	// Marshal query vector to a valid JSON array for script params.
	// 将查询向量编码成有效 JSON 数组作为脚本参数。
	vectorJSON, err := json.Marshal(query.Vector)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch failed to marshal query vector: %w", err)
	}

	// Build script source dynamically to support custom embedding field.
	// 动态构建脚本源码以支持自定义向量字段。
	embeddingField := vs.option.embeddingFieldName
	scriptSource := fmt.Sprintf("if (doc['%s'].size() > 0) { cosineSimilarity(params.query_vector, '%s') + 1.0 } else { 0.0 }", embeddingField, embeddingField)

	// Create script for cosine similarity using esdsl.
	// 使用 esdsl 创建余弦相似度脚本。
	script := esdsl.NewScript().
		Source(esdsl.NewScriptSource().String(scriptSource)).
		AddParam(scriptParamQueryVector, json.RawMessage(vectorJSON))

	// Create match_all query using esdsl.
	// 使用 esdsl 创建全匹配查询。
	matchAllQuery := esdsl.NewMatchAllQuery()

	// Create script_score query using esdsl.
	// 使用 esdsl 创建脚本评分查询。
	scriptScoreQuery := esdsl.NewScriptScoreQuery(matchAllQuery, script)

	// Build the complete search request using official SearchRequestBody.
	// 使用官方搜索请求体构建完整请求。
	searchBody := esdsl.NewSearchRequestBody().
		Query(scriptScoreQuery).
		Size(vs.getMaxResult(query.Limit))

	// Add filters if specified.
	// 按需添加过滤器。
	filterQuery, err := vs.buildFilterQuery(query.Filter)
	if err != nil {
		return nil, err
	}
	if filterQuery != nil {
		searchBody.PostFilter(filterQuery)
	}

	return searchBody.SearchRequestBodyCaster(), nil
}

func (vs *VectorStore) buildFilterSearchQuery(query *vectorstore.SearchQuery) (*types.SearchRequestBody, error) {
	filterQuery, err := vs.buildFilterQuery(query.Filter)
	if err != nil {
		return nil, err
	}
	if filterQuery == nil {
		return nil, errors.New("elasticsearch filter query is nil")
	}

	// Build the complete search request using official SearchRequestBody.
	// 使用官方搜索请求体构建完整请求。
	searchBody := esdsl.NewSearchRequestBody().
		Query(filterQuery.QueryCaster()).
		Size(vs.getMaxResult(query.Limit))

	return searchBody.SearchRequestBodyCaster(), nil
}

// buildKeywordSearchQuery builds a keyword-based search query.
// 构建关键词查询。
func (vs *VectorStore) buildKeywordSearchQuery(query *vectorstore.SearchQuery) (*types.SearchRequestBody, error) {
	contentField := vs.option.contentFieldName

	// Create multi_match query using esdsl.
	// 使用 esdsl 创建多字段匹配查询。
	nameField := vs.option.nameFieldName
	multiMatchQuery := esdsl.NewMultiMatchQuery(query.Query).
		Fields(fmt.Sprintf("%s^2", contentField), fmt.Sprintf("%s^1.5", nameField)).
		Type(textquerytype.Bestfields)

	// Build the complete search request using official SearchRequestBody.
	// 使用官方搜索请求体构建完整请求。
	searchBody := esdsl.NewSearchRequestBody().
		Query(multiMatchQuery).
		Size(vs.getMaxResult(query.Limit))

	// Add filters if specified.
	// 按需添加过滤器。
	filterQuery, err := vs.buildFilterQuery(query.Filter)
	if err != nil {
		return nil, err
	}
	if filterQuery != nil {
		searchBody.PostFilter(filterQuery)
	}

	return searchBody.SearchRequestBodyCaster(), nil
}

// buildHybridSearchQuery builds a hybrid search query combining vector and keyword search.
// 构建结合向量和关键词的混合查询。
func (vs *VectorStore) buildHybridSearchQuery(query *vectorstore.SearchQuery) (*types.SearchRequestBody, error) {
	if len(query.Vector) == 0 {
		return nil, fmt.Errorf("elasticsearch query vector cannot be empty for %s", query.Query)
	}

	if len(query.Vector) != vs.option.vectorDimension {
		return nil, fmt.Errorf("elasticsearch query vector dimension %d does not match expected dimension %d", len(query.Vector), vs.option.vectorDimension)
	}
	// Marshal query vector to a valid JSON array for script params.
	// 将查询向量编码成有效 JSON 数组作为脚本参数。
	vectorJSON, err := json.Marshal(query.Vector)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch failed to marshal query vector: %w", err)
	}

	// Build script with custom embedding field.
	// 使用自定义向量字段构建脚本。
	embeddingField := vs.option.embeddingFieldName
	scriptSource := fmt.Sprintf("if (doc['%s'].size() > 0) { cosineSimilarity(params.query_vector, '%s') + 1.0 } else { 0.0 }", embeddingField, embeddingField)
	script := esdsl.NewScript().
		Source(esdsl.NewScriptSource().String(scriptSource)).
		AddParam(scriptParamQueryVector, json.RawMessage(vectorJSON))

	// Create match_all query for script_score.
	// 为脚本评分创建全匹配查询。
	matchAllQuery := esdsl.NewMatchAllQuery()

	// Create script_score query.
	// 创建脚本评分查询。
	scriptScoreQuery := esdsl.NewScriptScoreQuery(matchAllQuery, script)

	contentField := vs.option.contentFieldName
	nameField := vs.option.nameFieldName
	multiMatchQuery := esdsl.NewMultiMatchQuery(query.Query).
		Fields(fmt.Sprintf("%s^2", contentField), fmt.Sprintf("%s^1.5", nameField)).
		Type(textquerytype.Bestfields)

	// Combine queries using bool query.
	// 使用布尔查询组合多个查询。
	boolQuery := esdsl.NewBoolQuery().
		Should(scriptScoreQuery, multiMatchQuery).
		MinimumShouldMatch(esdsl.NewMinimumShouldMatch().Int(1))

	// Build the complete search request using official SearchRequestBody.
	// 使用官方搜索请求体构建完整请求。
	searchBody := esdsl.NewSearchRequestBody().
		Query(boolQuery).
		Size(vs.getMaxResult(query.Limit))

	// Add filters if specified.
	// 按需添加过滤器。
	filterQuery, err := vs.buildFilterQuery(query.Filter)
	if err != nil {
		return nil, err
	}
	if filterQuery != nil {
		searchBody.PostFilter(filterQuery)
	}

	return searchBody.SearchRequestBodyCaster(), nil
}

// buildFilterQuery builds a filter query for search results.
// 构建搜索结果过滤查询。
func (vs *VectorStore) buildFilterQuery(filter *vectorstore.SearchFilter) (types.QueryVariant, error) {
	if filter == nil {
		return nil, nil
	}
	var filters []*searchfilter.UniversalFilterCondition
	if filter.FilterCondition != nil {
		filters = append(filters, filter.FilterCondition)
	}

	// Filter by document IDs.
	// 按文档标识过滤。
	if len(filter.IDs) > 0 {
		filters = append(filters, &searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorIn,
			Field:    vs.option.idFieldName,
			Value:    filter.IDs,
		})
	}

	// Filter by metadata.
	// 按元数据过滤。
	for key, value := range filter.Metadata {
		filters = append(filters, &searchfilter.UniversalFilterCondition{
			Operator: searchfilter.OperatorEqual,
			Field:    fmt.Sprintf("%s.%s", vs.option.metadataFieldName, key),
			Value:    value,
		})
	}

	if len(filters) == 0 {
		return nil, nil
	}

	filterQuery, err := vs.filterConverter.Convert(&searchfilter.UniversalFilterCondition{
		Operator: searchfilter.OperatorAnd,
		Value:    filters,
	})
	if err != nil {
		log.Warnf("elasticsearch build filter query failed: %v", err)
		return nil, err
	}
	return filterQuery, nil
}

func (vs *VectorStore) getMaxResult(maxResults int) int {
	if maxResults <= 0 {
		return vs.option.maxResults
	}
	return maxResults
}
