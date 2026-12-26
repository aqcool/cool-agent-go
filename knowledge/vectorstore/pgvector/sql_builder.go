package pgvector

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/pgvector/pgvector-go"
)

// Common field list for SELECT clauses.
// 查询子句共用的字段列表。
var commonFieldsStr = "*"

// queryFilterBuilder is an interface for building query filters safely.
// 定义安全构建查询过滤器的接口。
type queryFilterBuilder interface {
	// addIDFilter adds ID filter to the query.
	// 向查询添加标识过滤条件。
	addIDFilter(ids []string)
	// addMetadataFilter adds metadata filter to the query.
	// 向查询添加元数据过滤条件。
	addMetadataFilter(metadata map[string]any)
	// addFilterCondition adds a custom filter condition to the query.
	// 向查询添加自定义过滤条件。
	addFilterCondition(*condConvertResult)
}

type baseSQLBuilder struct {
	bindsMetadataKey bool     `desc:"是否绑定元数据键"`
	o                options  `desc:"配置选项"`
	conditions       []string `desc:"条件列表"`
	args             []any    `desc:"调用参数"`
	argIndex         int      `desc:"参数序号"`
}

func (b *baseSQLBuilder) addFilterCondition(cond *condConvertResult) {
	if cond == nil || cond.cond == "" {
		return
	}

	b.bindsMetadataKey = b.bindsMetadataKey || cond.bindsMetadataKey
	argNum := len(cond.args)
	indexes := make([]any, argNum)
	for i := 0; i < argNum; i++ {
		indexes[i] = b.argIndex
		b.argIndex++
	}
	c := fmt.Sprintf(cond.cond, indexes...)
	if len(b.conditions) > 1 {
		c = fmt.Sprintf("(%s)", c)
	}
	b.conditions = append(b.conditions, c)
	b.args = append(b.args, cond.args...)
}

// addIDFilter adds ID filter to the query.
// 向查询添加标识过滤条件。
func (b *baseSQLBuilder) addIDFilter(ids []string) {
	if len(ids) == 0 {
		return
	}

	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", b.argIndex)
		b.args = append(b.args, id)
		b.argIndex++
	}

	condition := fmt.Sprintf("%s IN (%s)", b.o.idFieldName, strings.Join(placeholders, ", "))
	b.conditions = append(b.conditions, condition)
}

// addMetadataFilter uses @> operator for more efficient JSONB queries.
// This method is more performant when you have GIN index on metadata column.
// 使用包含运算符提高 JSONB 查询效率，元数据列有 GIN 索引时效果更佳。
func (b *baseSQLBuilder) addMetadataFilter(metadata map[string]any) {
	if len(metadata) == 0 {
		return
	}

	// Use @> operator for containment check, more efficient with GIN index.
	// Cast the parameter to JSONB to ensure proper type matching.
	// 用包含运算符利用 GIN 索引，将参数转为 JSONB 以保证类型匹配。
	condition := fmt.Sprintf("%s @> $%d::jsonb", b.o.metadataFieldName, b.argIndex)
	b.conditions = append(b.conditions, condition)

	// Convert map to JSON string for @> operator.
	// 将映射转成 JSON 字符串供包含运算符使用。
	metadataJSON := mapToJSON(metadata)
	b.args = append(b.args, metadataJSON)
	b.argIndex++
}

// Use SearchMode from vectorstore package.
// 使用向量存储包的搜索模式类型。

// updateBuilder builds UPDATE SQL statements safely.
// 安全构建更新语句。
type updateBuilder struct {
	*baseSQLBuilder `desc:"基础查询构造器"`
	setParts        []string `desc:"更新赋值子句片段"`
}

func newUpdateBuilder(o options, id string) *updateBuilder {
	return &updateBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:        o,
			args:     []any{id, time.Now().Unix()},
			argIndex: 3,
		},
		setParts: []string{o.updatedAtFieldName + " = $2"},
	}
}

func (ub *updateBuilder) addField(field string, value any) {
	ub.setParts = append(ub.setParts, fmt.Sprintf("%s = $%d", field, ub.argIndex))
	ub.args = append(ub.args, value)
	ub.argIndex++
}

func (ub *updateBuilder) build() (string, []any) {
	sql := fmt.Sprintf(`UPDATE %s SET %s WHERE %s = $1`, ub.o.table, strings.Join(ub.setParts, ", "), ub.o.idFieldName)
	return sql, ub.args
}

type metadataUpdate struct {
	// argument index for field name (used in ARRAY[$n])
	// 字段名参数序号，用于数组路径。
	fieldArgIndex int `desc:"字段参数序号"`
	// argument index for value (jsonb)
	// JSONB 值的参数序号。
	valueArgIndex int `desc:"取值参数序号"`
}

// updateByFilterBuilder builds UPDATE SQL statements with filter conditions.
// 构建带过滤条件的更新语句。
type updateByFilterBuilder struct {
	*baseSQLBuilder `desc:"基础查询构造器"`
	setParts        []string         `desc:"更新赋值子句片段"`
	metadataUpdates []metadataUpdate `desc:"元数据更新项"`
}

// newUpdateByFilterBuilder creates a builder for UPDATE operations with filters.
// 创建按条件更新的语句构建器。
func newUpdateByFilterBuilder(o options) *updateByFilterBuilder {
	return &updateByFilterBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:          o,
			conditions: []string{"1=1"},
			args:       []any{time.Now().Unix()},
			argIndex:   2,
		},
		setParts:        []string{o.updatedAtFieldName + " = $1"},
		metadataUpdates: make([]metadataUpdate, 0),
	}
}

// addField adds a field to update.
// 添加待更新字段。
func (ub *updateByFilterBuilder) addField(field string, value any) {
	ub.setParts = append(ub.setParts, fmt.Sprintf("%s = $%d", field, ub.argIndex))
	ub.args = append(ub.args, value)
	ub.argIndex++
}

// addMetadataField updates a specific metadata field using jsonb_set.
// field should be the metadata key (without "metadata." prefix).
// Uses SQL ARRAY constructor with parameterized field name to prevent injection.
// 用 jsonb_set 更新指定元数据键，键名不带 metadata. 前缀；通过 SQL 数组构造器绑定键名以防注入。
func (ub *updateByFilterBuilder) addMetadataField(field string, value any) error {
	// Convert value to JSON string for jsonb_set
	// 将值转为 JSON 字符串供更新函数使用。
	jsonValue, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal metadata value for field %q: %w", field, err)
	}

	// Store metadata update with parameterized field name and value
	// Uses ARRAY[$n]::text[] in SQL to construct the path, avoiding driver-specific array types
	// 保存参数化的字段名和值，使用 SQL 文本数组构建路径，避免依赖特定驱动的数组类型。
	fieldArgIndex := ub.argIndex
	// plain string, SQL will wrap it in ARRAY[]
	// 普通字符串，由 SQL 包装为数组。
	ub.args = append(ub.args, field)
	ub.argIndex++

	valueArgIndex := ub.argIndex
	// value as jsonb
	// 值按 JSONB 处理。
	ub.args = append(ub.args, string(jsonValue))
	ub.argIndex++

	ub.metadataUpdates = append(ub.metadataUpdates, metadataUpdate{
		fieldArgIndex: fieldArgIndex,
		valueArgIndex: valueArgIndex,
	})

	return nil
}

// addEmbeddingField adds an embedding field to update.
// 添加待更新的向量字段。
func (ub *updateByFilterBuilder) addEmbeddingField(value []float64) {
	ub.setParts = append(ub.setParts, fmt.Sprintf("%s = $%d", ub.o.embeddingFieldName, ub.argIndex))
	// Convert float64 to float32 for pgvector
	// 将双精度转为 pgvector 所需的单精度。
	float32Vec := make([]float32, len(value))
	for i, v := range value {
		float32Vec[i] = float32(v)
	}
	ub.args = append(ub.args, pgvector.NewVector(float32Vec))
	ub.argIndex++
}

// build builds the UPDATE query with all conditions.
// 构建含全部条件的更新查询。
func (ub *updateByFilterBuilder) build() (string, []any) {
	// Combine all metadata updates into a single assignment using chained jsonb_set
	// Uses ARRAY[$n]::text[] to construct path from parameterized field name
	// This approach is driver-agnostic and prevents injection
	// 链式调用 jsonb_set 将多项元数据更新合并为一次赋值，用参数化字段名构造数组路径，兼容不同驱动并防止注入。
	if len(ub.metadataUpdates) > 0 {
		expr := fmt.Sprintf("COALESCE(%s, '{}'::jsonb)", ub.o.metadataFieldName)
		for _, update := range ub.metadataUpdates {
			expr = fmt.Sprintf("jsonb_set(%s, ARRAY[$%d]::text[], $%d::jsonb)", expr, update.fieldArgIndex, update.valueArgIndex)
		}
		ub.setParts = append(ub.setParts, fmt.Sprintf("%s = %s", ub.o.metadataFieldName, expr))
	}

	whereClause := strings.Join(ub.conditions, " AND ")
	sql := fmt.Sprintf(`UPDATE %s SET %s WHERE %s`, ub.o.table, strings.Join(ub.setParts, ", "), whereClause)
	return sql, ub.args
}

// queryBuilder builds SQL queries safely without string concatenation.
// It supports different search modes: vector, keyword, hybrid (weighted), and filter.
// RRF hybrid search is handled separately via rrfRankQueryBuilder + Go-level fusion.
// 避免直接拼接字符串，安全构建向量、关键词、加权混合及纯过滤查询；倒数排名融合另用排名查询构建器并由 Go 合并。
type queryBuilder struct {
	// Basic query components
	// 基本查询组成部分。
	*baseSQLBuilder `desc:"基础查询构造器"`
	orderClause     string `desc:"排序子句"`
	selectClause    string `desc:"查询字段子句"`

	// Search mode specific fields
	// 各搜索模式专用字段。
	// Type of search being performed
	// 当前搜索类型。
	searchMode vectorstore.SearchMode `desc:"检索模式"`
	// Weight for vector similarity score (hybrid search)
	// 混合搜索的向量相似度权重。
	vectorWeight float64 `desc:"向量检索权重"`
	// Weight for text relevance score (hybrid search)
	// 混合搜索的文本相关性权重。
	textWeight float64 `desc:"文本检索权重"`

	// Track text query position for scoring, to avoid transfer text duplicate
	// 记录查询文本参数位置以便评分时复用，避免重复传输。
	textQueryPos int `desc:"文本查询参数位置"`
}

func newQueryBuilder(o options) *queryBuilder {
	return &queryBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:          o,
			conditions: []string{"1=1"},
			args:       make([]any, 0),
			argIndex:   1,
		},
		selectClause: fmt.Sprintf("%s, 0.0 as vector_score, 0.0 as text_score, 0.0 as score", commonFieldsStr),
	}
}

// newVectorQueryBuilder creates a builder for pure vector similarity search.
// 创建纯向量相似度查询构建器。
func newVectorQueryBuilder(o options) *queryBuilder {
	return newQueryBuilderWithMode(o, vectorstore.SearchModeVector, 0, 0)
}

// newKeywordQueryBuilder creates a builder for full-text search.
// 创建全文检索构建器。
func newKeywordQueryBuilder(o options) *queryBuilder {
	return newQueryBuilderWithMode(o, vectorstore.SearchModeKeyword, 0, 0)
}

// newHybridQueryBuilder creates a builder for hybrid search (vector + text).
// 创建向量和文本混合查询构建器。
func newHybridQueryBuilder(o options, vectorWeight, textWeight float64) *queryBuilder {
	return newQueryBuilderWithMode(o, vectorstore.SearchModeHybrid, vectorWeight, textWeight)
}

// newFilterQueryBuilder creates a builder for filter-only search.
// 创建纯过滤查询构建器。
func newFilterQueryBuilder(o options) *queryBuilder {
	return newQueryBuilderWithMode(o, vectorstore.SearchModeFilter, 0, 0)
}

// deleteSQLBuilder builds DELETE SQL statements safely with comprehensive filter support
// 安全构建支持多种过滤条件的删除语句。
type deleteSQLBuilder struct {
	*baseSQLBuilder `desc:"基础查询构造器"`
}

// newDeleteSQLBuilder creates a builder for DELETE operations
// 创建删除语句构建器。
func newDeleteSQLBuilder(o options) *deleteSQLBuilder {
	return &deleteSQLBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:          o,
			conditions: []string{"1=1"},
			args:       make([]any, 0),
			argIndex:   1,
		},
	}
}

// build builds the DELETE query with all conditions
// 构建包含全部条件的删除查询。
func (dsb *deleteSQLBuilder) build() (string, []any) {
	whereClause := strings.Join(dsb.conditions, " AND ")
	sql := fmt.Sprintf("DELETE FROM %s WHERE %s", dsb.o.table, whereClause)
	return sql, dsb.args
}

// newQueryBuilderWithMode creates a query builder with specific search mode and weights.
// Note: RRF hybrid search does not use queryBuilder; it uses rrfRankQueryBuilder instead.
// 按指定模式及权重创建构建器，倒数排名融合使用独立的排名查询构建器。
func newQueryBuilderWithMode(o options, mode vectorstore.SearchMode, vectorWeight, textWeight float64) *queryBuilder {
	qb := newQueryBuilder(o)
	qb.searchMode = mode
	qb.vectorWeight = vectorWeight
	qb.textWeight = textWeight

	// Set mode-specific configurations.
	// 设置模式专用配置。
	switch mode {
	case vectorstore.SearchModeVector:
		qb.orderClause = fmt.Sprintf("ORDER BY %s <=> $1", o.embeddingFieldName)
	case vectorstore.SearchModeKeyword:
		qb.orderClause = fmt.Sprintf("ORDER BY score DESC, %s DESC", o.createdAtFieldName)
	case vectorstore.SearchModeHybrid:
		qb.orderClause = "ORDER BY (vector_score * " + fmt.Sprintf("%.3f", vectorWeight) + " + text_score * " + fmt.Sprintf("%.3f", textWeight) + ") DESC"
	case vectorstore.SearchModeFilter:
		qb.addSelectClause("0.0 as vector_score, 0.0 as text_score, 1.0 as score")
		qb.orderClause = fmt.Sprintf("ORDER BY %s DESC", o.createdAtFieldName)
	}

	return qb
}

// addKeywordSearchConditions adds both full-text search matching and optional score filtering conditions.
// 添加全文匹配及可选的分数过滤条件。
func (qb *queryBuilder) addKeywordSearchConditions(query string, minScore float64) {
	qb.textQueryPos = qb.argIndex

	// Add full-text search condition.
	// 添加全文检索条件。
	qb.addFtsCondition(query)

	// Add score filter if needed.
	// 按需添加分数过滤。
	if minScore > 0 {
		scoreExpr := qb.getKeywordScoreExpr()
		scoreCondition := fmt.Sprintf("%s >= $%d", scoreExpr, qb.argIndex)
		qb.conditions = append(qb.conditions, scoreCondition)
		qb.args = append(qb.args, minScore)
		qb.argIndex++
	}
}

// addHybridFtsCondition sets up text query for hybrid search scoring.
// 设置混合搜索评分所用的查询文本。
func (qb *queryBuilder) addHybridFtsCondition(query string) {
	qb.textQueryPos = qb.argIndex
	qb.args = append(qb.args, query)
	qb.argIndex++
}

// addVectorArg adds vector argument to the query.
// 向查询添加向量参数。
func (qb *queryBuilder) addVectorArg(vector pgvector.Vector) {
	qb.args = append(qb.args, vector)
	qb.argIndex++
}

// addSelectClause is a helper method to add the select clause with score calculation.
// 添加包含评分计算的查询字段子句。
func (qb *queryBuilder) addSelectClause(scoreExpression string) {
	qb.selectClause = fmt.Sprintf("%s, %s", commonFieldsStr, scoreExpression)
}

// addScoreFilter adds score filter to the query.
// Note: RRF mode handles score filtering in Go code after fusion, not here.
// 添加分数过滤条件，倒数排名融合模式不在此处过滤。
func (qb *queryBuilder) addScoreFilter(minScore float64) {
	var scoreExpr string
	switch qb.searchMode {
	case vectorstore.SearchModeVector:
		scoreExpr = qb.getVectorScoreExpr()
	case vectorstore.SearchModeHybrid:
		scoreExpr = qb.getHybridScoreExpr()
	default:
		scoreExpr = qb.getVectorScoreExpr()
	}

	condition := fmt.Sprintf("%s >= %f", scoreExpr, minScore)
	qb.conditions = append(qb.conditions, condition)
}

// addFtsCondition is a helper to add full-text search conditions.
// 添加全文搜索条件。
func (qb *queryBuilder) addFtsCondition(query string) {
	condition := fmt.Sprintf("to_tsvector('%s', %s) @@ %s('%s', $%d)",
		qb.o.language, qb.o.contentFieldName,
		qb.o.sparseQueryFunc, qb.o.language, qb.argIndex)
	qb.conditions = append(qb.conditions, condition)
	qb.args = append(qb.args, query)
	qb.argIndex++
}

// build constructs the final SQL query based on the search mode.
// 根据搜索模式构建最终 SQL。
func (qb *queryBuilder) build(limit int) (string, []any) {
	whereClause := strings.Join(qb.conditions, " AND ")

	// Use subquery for vector/keyword/hybrid search to avoid duplicate calculations
	// 向量、关键词和混合搜索使用子查询避免重复计算。
	switch qb.searchMode {
	case vectorstore.SearchModeVector:
		return qb.buildVectorQueryWithSubquery(whereClause, limit)
	case vectorstore.SearchModeKeyword:
		return qb.buildKeywordQueryWithSubquery(whereClause, limit)
	case vectorstore.SearchModeHybrid:
		return qb.buildHybridQueryWithSubquery(whereClause, limit)
	default:
		// Filter search or other modes use direct query
		// 过滤搜索等其他模式直接查询。
		finalSelectClause := qb.buildSelectClause()
		sql := fmt.Sprintf(`
			SELECT %s
			FROM %s
			WHERE %s
			%s
			LIMIT %d`, finalSelectClause, qb.o.table, whereClause, qb.orderClause, limit)
		return sql, qb.args
	}
}

// buildSelectClause generates the appropriate SELECT clause based on search mode.
// 根据搜索模式生成相应的 SELECT 子句。
func (qb *queryBuilder) buildSelectClause() string {
	switch qb.searchMode {
	case vectorstore.SearchModeVector:
		return qb.buildVectorSelectClause()
	case vectorstore.SearchModeHybrid:
		return qb.buildHybridSelectClause()
	case vectorstore.SearchModeKeyword:
		return qb.buildKeywordSelectClause()
	default:
		return qb.selectClause
	}
}

// buildVectorSelectClause generates SELECT clause for vector search.
// 生成向量搜索的 SELECT 子句。
func (qb *queryBuilder) buildVectorSelectClause() string {
	vExpr := qb.getVectorScoreExpr()
	return fmt.Sprintf("%s, %s as vector_score, 0.0 as text_score, %s as score", commonFieldsStr, vExpr, vExpr)
}

// buildVectorQueryWithSubquery generates vector search query using subquery.
// Inner query calculates vector_score once, applies ORDER BY and LIMIT for performance.
// Outer query reuses the computed score to avoid duplicate calculations.
// 使用子查询构建向量搜索，内层只计算一次向量分并排序限量，外层复用分数。
func (qb *queryBuilder) buildVectorQueryWithSubquery(whereClause string, limit int) (string, []any) {
	vExpr := qb.getVectorScoreExpr()

	// Use vector index operator for efficient ordering, then expose vector_score for outer query
	// 用向量索引运算符高效排序，并向外层查询提供向量分。
	sql := fmt.Sprintf(`
		SELECT *, vector_score as score
		FROM (
			SELECT %s, %s as vector_score, 0.0 as text_score
			FROM %s
			WHERE %s
			ORDER BY %s <=> $1
			LIMIT %d
		) subq`, commonFieldsStr, vExpr, qb.o.table, whereClause, qb.o.embeddingFieldName, limit)

	return sql, qb.args
}

// buildHybridQueryWithSubquery generates hybrid search query using weighted fusion.
// 生成采用加权融合的混合搜索子查询。
func (qb *queryBuilder) buildHybridQueryWithSubquery(whereClause string, limit int) (string, []any) {
	return qb.buildHybridWeightedQuery(whereClause, limit)
}

// buildHybridWeightedQuery generates hybrid search query using weighted score fusion.
// Inner query calculates vector_score and text_score once, then orders by hybrid score.
// Outer query reuses the computed scores to avoid duplicate calculations.
// 内层只计算一次向量分和文本分并按加权混合分排序，外层复用已算分数。
func (qb *queryBuilder) buildHybridWeightedQuery(whereClause string, limit int) (string, []any) {
	vExpr := qb.getVectorScoreExpr()

	tExpr := "0.0"
	if qb.textQueryPos > 0 {
		rankExpr := fmt.Sprintf("COALESCE(%s(to_tsvector('%s', %s), %s('%s', $%d)), 0)",
			qb.o.sparseRankFunc, qb.o.language, qb.o.contentFieldName,
			qb.o.sparseQueryFunc, qb.o.language, qb.textQueryPos)
		tExpr = fmt.Sprintf("(%s / (%s + %.4f))", rankExpr, rankExpr, qb.o.sparseNormConstant)
	}

	hybridScoreExpr := fmt.Sprintf("(%s * %.3f + %s * %.3f)", vExpr, qb.vectorWeight, tExpr, qb.textWeight)

	sql := fmt.Sprintf(`
		SELECT *, (vector_score * %.3f + text_score * %.3f) as score
		FROM (
			SELECT %s, %s as vector_score, %s as text_score
			FROM %s
			WHERE %s
			ORDER BY %s DESC
			LIMIT %d
		) subq`, qb.vectorWeight, qb.textWeight, commonFieldsStr, vExpr, tExpr, qb.o.table, whereClause, hybridScoreExpr, limit)

	return sql, qb.args
}

// rrfRankQueryBuilder builds simple rank queries for RRF sub-searches.
// Each sub-search returns only (id, rank) pairs, which are then fused in Go code.
// 为倒数排名融合构建子查询，各自仅返回标识和名次，再由 Go 融合。
type rrfRankQueryBuilder struct {
	*baseSQLBuilder `desc:"基础查询构造器"`
}

func newRRFRankQueryBuilder(o options) *rrfRankQueryBuilder {
	return &rrfRankQueryBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:          o,
			conditions: []string{"1=1"},
			args:       make([]any, 0),
			argIndex:   1,
		},
	}
}

// buildVectorRankQuery builds a query that returns (id, rank) ordered by vector distance.
// 构建按向量距离排序并返回标识和名次的查询。
func (rb *rrfRankQueryBuilder) buildVectorRankQuery(limit int) (string, []any) {
	whereClause := strings.Join(rb.conditions, " AND ")
	sql := fmt.Sprintf(`SELECT %s, ROW_NUMBER() OVER (ORDER BY %s <=> $1) as rank
		FROM %s WHERE %s LIMIT %d`,
		rb.o.idFieldName, rb.o.embeddingFieldName, rb.o.table, whereClause, limit)
	return sql, rb.args
}

// buildTextRankQuery builds a query that returns (id, rank) ordered by text relevance.
// textQueryPos is the parameter position for the text query argument.
// 构建按文本相关性排序并返回标识和名次的查询，文本位置表示查询参数序号。
func (rb *rrfRankQueryBuilder) buildTextRankQuery(textQueryPos int, limit int) (string, []any) {
	ftsCondition := fmt.Sprintf("to_tsvector('%s', %s) @@ %s('%s', $%d)",
		rb.o.language, rb.o.contentFieldName,
		rb.o.sparseQueryFunc, rb.o.language, textQueryPos)

	whereClause := strings.Join(rb.conditions, " AND ")
	if whereClause != "1=1" {
		whereClause = fmt.Sprintf("%s AND %s", whereClause, ftsCondition)
	} else {
		whereClause = ftsCondition
	}

	rankExpr := fmt.Sprintf("%s(to_tsvector('%s', %s), %s('%s', $%d))",
		rb.o.sparseRankFunc, rb.o.language, rb.o.contentFieldName,
		rb.o.sparseQueryFunc, rb.o.language, textQueryPos)

	sql := fmt.Sprintf(`SELECT %s, ROW_NUMBER() OVER (ORDER BY %s DESC) as rank
		FROM %s WHERE %s LIMIT %d`,
		rb.o.idFieldName, rankExpr, rb.o.table, whereClause, limit)
	return sql, rb.args
}

// buildFetchByIDsQuery builds a query that fetches full documents by IDs with score placeholders.
// 构建按标识获取完整文档的查询，并预留分数字段。
func buildFetchByIDsQuery(o options, count int) string {
	placeholders := make([]string, count)
	for i := 0; i < count; i++ {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}
	return fmt.Sprintf(`SELECT %s, 0.0 as vector_score, 0.0 as text_score, 0.0 as score
		FROM %s WHERE %s IN (%s)`,
		commonFieldsStr, o.table, o.idFieldName, strings.Join(placeholders, ", "))
}

// buildHybridSelectClause generates SELECT clause for hybrid search.
// 生成混合搜索的 SELECT 子句。
func (qb *queryBuilder) buildHybridSelectClause() string {
	vExpr := qb.getVectorScoreExpr()

	tExpr := "0.0"
	if qb.textQueryPos > 0 {
		rankExpr := fmt.Sprintf("COALESCE(%s(to_tsvector('%s', %s), %s('%s', $%d)), 0)",
			qb.o.sparseRankFunc, qb.o.language, qb.o.contentFieldName,
			qb.o.sparseQueryFunc, qb.o.language, qb.textQueryPos)
		tExpr = fmt.Sprintf("(%s / (%s + %.4f))", rankExpr, rankExpr, qb.o.sparseNormConstant)
	}

	hybridScoreExpr := fmt.Sprintf("(%s * %.3f + %s * %.3f)", vExpr, qb.vectorWeight, tExpr, qb.textWeight)

	return fmt.Sprintf("%s, %s as vector_score, %s as text_score, %s as score",
		commonFieldsStr, vExpr, tExpr, hybridScoreExpr)
}

// buildKeywordSelectClause generates SELECT clause for keyword search.
// 生成关键词搜索的 SELECT 子句。
func (qb *queryBuilder) buildKeywordSelectClause() string {
	if qb.textQueryPos > 0 {
		tExpr := qb.getKeywordScoreExpr()
		return fmt.Sprintf("%s, 0.0 as vector_score, %s as text_score, %s as score", commonFieldsStr, tExpr, tExpr)
	}
	return fmt.Sprintf("%s, 0.0 as vector_score, 0.0 as text_score, 0.0 as score", commonFieldsStr)
}

// buildKeywordQueryWithSubquery generates keyword search query using subquery.
// Inner query calculates text_score once, applies ORDER BY and LIMIT for performance.
// Outer query reuses the computed score to avoid duplicate calculations.
// 内层只计算一次文本分并排序限量，外层复用分数以避免重复计算。
func (qb *queryBuilder) buildKeywordQueryWithSubquery(whereClause string, limit int) (string, []any) {
	if qb.textQueryPos <= 0 {
		// No text query, return simple query
		// 没有查询文本，返回简单查询。
		sql := fmt.Sprintf(`
			SELECT %s, 0.0 as vector_score, 0.0 as text_score, 0.0 as score
			FROM %s
			WHERE %s
			ORDER BY %s DESC
			LIMIT %d`, commonFieldsStr, qb.o.table, whereClause, qb.o.createdAtFieldName, limit)
		return sql, qb.args
	}

	tExpr := qb.getKeywordScoreExpr()

	sql := fmt.Sprintf(`
		SELECT *, text_score as score
		FROM (
			SELECT %s, 0.0 as vector_score, %s as text_score
			FROM %s
			WHERE %s
			ORDER BY %s DESC, %s DESC
			LIMIT %d
		) subq`, commonFieldsStr, tExpr, qb.o.table, whereClause, tExpr, qb.o.createdAtFieldName, limit)

	return sql, qb.args
}

// Helper methods to generate score expressions
// These ensure consistency between SELECT clauses and WHERE filters
// 统一生成分数表达式，使查询字段与过滤条件保持一致。

// getVectorScoreExpr returns the expression for normalized vector similarity score [0, 1].
//
// Mathematical derivation:
// - Cosine Distance d ∈ [0, 2]: d = 1 - cosine_similarity
//   - d = 0: vectors are identical
//   - d = 1: vectors are orthogonal
//   - d = 2: vectors are opposite
//
// - Cosine Similarity s = 1 - d ∈ [-1, 1]
// - Normalized Score = (s + 1) / 2 = (2 - d) / 2 = 1 - d/2 ∈ [0, 1]
//
// This normalization maps cosine distance [0, 2] to a similarity score [0, 1],
// where higher scores indicate greater similarity.
// 余弦距离 d 为 0、1、2 时分别表示同向、正交、反向；用 1−d/2 将距离归一化为 0 到 1 的相似度，越大越相似。
func (qb *queryBuilder) getVectorScoreExpr() string {
	return fmt.Sprintf("(1.0 - (%s <=> $1) / 2.0)", qb.o.embeddingFieldName)
}

// getKeywordScoreExpr returns the expression for normalized text rank score [0, 1)
// Formula: rank / (rank + c) where c is sparseNormConstant
// 用排名分除以排名分与归一化常数之和，得到大于等于 0 且小于 1 的文本分。
func (qb *queryBuilder) getKeywordScoreExpr() string {
	if qb.textQueryPos <= 0 {
		return "0.0"
	}
	rankExpr := fmt.Sprintf("%s(to_tsvector('%s', %s), %s('%s', $%d))",
		qb.o.sparseRankFunc, qb.o.language, qb.o.contentFieldName,
		qb.o.sparseQueryFunc, qb.o.language, qb.textQueryPos)

	// Use COALESCE to handle potential nulls if used in contexts where match isn't guaranteed (though usually is)
	// 无法保证匹配时使用 COALESCE 处理可能的空值。
	return fmt.Sprintf("(%s / (%s + %.4f))", rankExpr, rankExpr, qb.o.sparseNormConstant)
}

// getHybridScoreExpr returns the expression for weighted hybrid score [0, 1]
// Formula: (vector_score * wv) + (text_score * wt)
// 将向量分和文本分分别乘以权重后相加，得到 0 到 1 的混合分。
func (qb *queryBuilder) getHybridScoreExpr() string {
	vExpr := qb.getVectorScoreExpr()

	if qb.textQueryPos > 0 {
		rankExpr := fmt.Sprintf("COALESCE(%s(to_tsvector('%s', %s), %s('%s', $%d)), 0)",
			qb.o.sparseRankFunc, qb.o.language, qb.o.contentFieldName,
			qb.o.sparseQueryFunc, qb.o.language, qb.textQueryPos)
		tExpr := fmt.Sprintf("(%s / (%s + %.4f))", rankExpr, rankExpr, qb.o.sparseNormConstant)
		return fmt.Sprintf("(%s * %.3f + %s * %.3f)", vExpr, qb.vectorWeight, tExpr, qb.textWeight)
	}

	return fmt.Sprintf("(%s * %.3f)", vExpr, qb.vectorWeight)
}

// metadataQueryBuilder builds SQL queries specifically for metadata retrieval
// 专门构建元数据读取查询。
type metadataQueryBuilder struct {
	*baseSQLBuilder `desc:"基础查询构造器"`
}

// newMetadataQueryBuilder creates a builder for metadata queries
// 创建元数据查询构建器。
func newMetadataQueryBuilder(o options) *metadataQueryBuilder {
	return &metadataQueryBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:          o,
			conditions: []string{"1=1"},
			args:       make([]any, 0),
			argIndex:   1,
		},
	}
}

// buildWithPagination builds the metadata query with pagination support
// 构建支持分页的元数据查询。
func (mqb *metadataQueryBuilder) buildWithPagination(limit, offset int) (string, []any) {
	whereClause := strings.Join(mqb.conditions, " AND ")

	// Add limit and offset as parameters
	// 将数量和偏移量作为参数添加。
	limitPlaceholder := fmt.Sprintf("$%d", mqb.argIndex)
	mqb.args = append(mqb.args, limit)
	mqb.argIndex++

	offsetPlaceholder := fmt.Sprintf("$%d", mqb.argIndex)
	mqb.args = append(mqb.args, offset)

	// Break timestamp ties so successive metadata pages do not overlap or skip documents.
	// 时间戳相同时进一步确定顺序，避免相邻页重复或遗漏文档。
	sql := fmt.Sprintf(`
		SELECT *, 0.0 as vector_score, 0.0 as text_score, 0.0 as score
		FROM %s
		WHERE %s
		ORDER BY %s, %s
		LIMIT %s OFFSET %s`,
		mqb.o.table, whereClause, mqb.o.createdAtFieldName, mqb.o.idFieldName, limitPlaceholder, offsetPlaceholder)

	return sql, mqb.args
}

// countQueryBuilder builds SQL COUNT queries for document counting
// 构建统计文档数量的 SQL 查询。
type countQueryBuilder struct {
	*baseSQLBuilder `desc:"基础查询构造器"`
}

// newCountQueryBuilder creates a builder for count queries
// 创建计数查询构建器。
func newCountQueryBuilder(o options) *countQueryBuilder {
	return &countQueryBuilder{
		baseSQLBuilder: &baseSQLBuilder{
			o:          o,
			conditions: []string{"1=1"},
			args:       make([]any, 0),
			argIndex:   1,
		},
	}
}

// build builds the COUNT query
// 构建计数查询。
func (cqb *countQueryBuilder) build() (string, []any) {
	whereClause := strings.Join(cqb.conditions, " AND ")
	sql := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s", cqb.o.table, whereClause)
	return sql, cqb.args
}

func buildUpsertSQL(o options) string {
	return fmt.Sprintf(sqlUpsertDocument, o.table,
		o.idFieldName, o.nameFieldName, o.contentFieldName, o.embeddingFieldName, o.metadataFieldName, o.createdAtFieldName, o.updatedAtFieldName,
		o.idFieldName,
		o.nameFieldName, o.nameFieldName,
		o.contentFieldName, o.contentFieldName,
		o.embeddingFieldName, o.embeddingFieldName,
		o.metadataFieldName, o.metadataFieldName,
		o.updatedAtFieldName, o.updatedAtFieldName,
	)
}
