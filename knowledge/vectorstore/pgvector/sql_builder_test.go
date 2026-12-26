package pgvector

import (
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpdateBuilder tests the update builder functionality without database
// 在不连接数据库的情况下测试更新构建器。
func TestUpdateBuilder(t *testing.T) {
	tests := []struct {
		name             string                  `desc:"测试用例名称"`
		docID            string                  `desc:"文档标识"`
		fields           map[string]any          `desc:"字段列表"`
		expectedContains []string                `desc:"预期包含的内容"`
		expectedLen      int                     `desc:"预期长度"`
		validateArg      func(*testing.T, []any) `desc:"参数校验函数"`
	}{
		{
			name:   "basic_update",
			docID:  "doc1",
			fields: map[string]any{"name": "Updated Name", "content": "Updated Content"},
			expectedContains: []string{
				"UPDATE documents SET",
				"updated_at = $2",
				"WHERE id = $1",
				"name =",
				"content =",
			},
			expectedLen: 4,
			validateArg: func(t *testing.T, args []any) {
				assert.Equal(t, "doc1", args[0])
				// args[1] is timestamp
				// args[2] and args[3] are the two field values in unspecified order
				// 第二个参数为时间戳，后两个为顺序不固定的字段值。
				assert.Contains(t, args, "Updated Name")
				assert.Contains(t, args, "Updated Content")
			},
		},
		{
			name:   "single_field_update",
			docID:  "doc2",
			fields: map[string]any{"name": "New Name"},
			expectedContains: []string{
				"UPDATE documents SET",
				"updated_at = $2",
				"name = $3",
				"WHERE id = $1",
			},
			expectedLen: 3,
			validateArg: func(t *testing.T, args []any) {
				assert.Equal(t, "doc2", args[0])
				assert.Equal(t, "New Name", args[2])
			},
		},
		{
			name:   "no_additional_fields",
			docID:  "doc3",
			fields: map[string]any{},
			expectedContains: []string{
				"UPDATE documents SET",
				"updated_at = $2",
				"WHERE id = $1",
			},
			expectedLen: 2,
			validateArg: func(t *testing.T, args []any) {
				assert.Equal(t, "doc3", args[0])
			},
		},
		{
			name:   "vector_update",
			docID:  "doc4",
			fields: map[string]any{"embedding": pgvector.NewVector([]float32{0.1, 0.2, 0.3})},
			expectedContains: []string{
				"UPDATE documents SET",
				"updated_at = $2",
				"embedding = $3",
				"WHERE id = $1",
			},
			expectedLen: 3,
			validateArg: func(t *testing.T, args []any) {
				assert.Equal(t, "doc4", args[0])
			},
		},
		{
			name:   "metadata_update",
			docID:  "doc5",
			fields: map[string]any{"metadata": `{"key": "value"}`},
			expectedContains: []string{
				"UPDATE documents SET",
				"updated_at = $2",
				"metadata = $3",
				"WHERE id = $1",
			},
			expectedLen: 3,
			validateArg: func(t *testing.T, args []any) {
				assert.Equal(t, "doc5", args[0])
				assert.Equal(t, `{"key": "value"}`, args[2])
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ub := newUpdateBuilder(defaultOptions, tt.docID)

			// Verify initial state
			// 验证初始状态。
			assert.Equal(t, tt.docID, ub.args[0])

			// Add fields
			// 添加字段。
			for field, value := range tt.fields {
				ub.addField(field, value)
			}

			sql, args := ub.build()

			// Verify SQL structure contains all expected parts
			// 验证 SQL 结构包含所有预期部分。
			for _, expected := range tt.expectedContains {
				assert.Contains(t, sql, expected, "SQL should contain: %s", expected)
			}
			assert.Len(t, args, tt.expectedLen)

			// Validate args
			// 校验参数。
			if tt.validateArg != nil {
				tt.validateArg(t, args)
			}
		})
	}
}

// TestQueryBuilders tests all query builder types with a unified approach
// 用统一方式测试各种查询构建器。
func TestQueryBuilders(t *testing.T) {
	tests := []struct {
		name             string                 `desc:"测试用例名称"`
		builderType      vectorstore.SearchMode `desc:"构造器类型"`
		vectorWeight     float64                `desc:"向量检索权重"`
		textWeight       float64                `desc:"文本检索权重"`
		setupFunc        func(*queryBuilder)    `desc:"初始化函数"`
		expectedContains []string               `desc:"预期包含的内容"`
		expectedOrder    string                 `desc:"预期顺序"`
		minArgs          int                    `desc:"最少参数数目"`
	}{
		// Vector Query Tests
		// 向量查询测试。
		{
			name:        "vector_basic",
			builderType: vectorstore.SearchModeVector,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
			},
			expectedContains: []string{"SELECT", "vector_score as score", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          1,
		},
		{
			name:        "vector_with_id_filter",
			builderType: vectorstore.SearchModeVector,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
				qb.addIDFilter([]string{"doc1", "doc2"})
			},
			expectedContains: []string{"WHERE", "id IN", "$2, $3", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          3,
		},
		{
			name:        "vector_with_score_filter",
			builderType: vectorstore.SearchModeVector,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
				qb.addScoreFilter(0.5)
			},
			expectedContains: []string{"WHERE", "(1.0 - (embedding <=> $1) / 2.0) >= 0.500000", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          1,
		},
		{
			name:        "vector_with_metadata_filter",
			builderType: vectorstore.SearchModeVector,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
				qb.addMetadataFilter(map[string]any{"category": "AI"})
			},
			expectedContains: []string{"WHERE", "metadata @>", "::jsonb", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          2,
		},

		// Keyword Query Tests
		// 关键词查询测试。
		{
			name:        "keyword_basic",
			builderType: vectorstore.SearchModeKeyword,
			setupFunc: func(qb *queryBuilder) {
				qb.addKeywordSearchConditions("machine learning", 0.0)
			},
			expectedContains: []string{"SELECT", "to_tsvector", "ts_rank", "text_score as score", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          1,
		},
		{
			name:        "keyword_with_min_score",
			builderType: vectorstore.SearchModeKeyword,
			setupFunc: func(qb *queryBuilder) {
				qb.addKeywordSearchConditions("machine learning", 0.1)
			},
			expectedContains: []string{"WHERE", "ts_rank", ">= $", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          2,
		},
		{
			name:        "keyword_with_id_filter",
			builderType: vectorstore.SearchModeKeyword,
			setupFunc: func(qb *queryBuilder) {
				qb.addKeywordSearchConditions("test", 0.0)
				qb.addIDFilter([]string{"doc1", "doc3"})
			},
			expectedContains: []string{"WHERE", "id IN", "FROM (", ") subq"},
			expectedOrder:    "",
			minArgs:          3,
		},

		// Hybrid Query Tests
		// 混合查询测试。
		{
			name:         "hybrid_with_text",
			builderType:  vectorstore.SearchModeHybrid,
			vectorWeight: 0.7,
			textWeight:   0.3,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
				qb.addHybridFtsCondition("machine learning")
			},
			expectedContains: []string{"0.700", "0.300", "ts_rank", "/ (COALESCE(ts_rank", "ORDER BY", "DESC"},
			expectedOrder:    "",
			minArgs:          2,
		},
		{
			name:         "hybrid_vector_only",
			builderType:  vectorstore.SearchModeHybrid,
			vectorWeight: 1.0,
			textWeight:   0.0,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
			},
			expectedContains: []string{"1.000", "as score", "ORDER BY", "DESC"},
			expectedOrder:    "",
			minArgs:          1,
		},
		{
			name:         "hybrid_with_score_filter",
			builderType:  vectorstore.SearchModeHybrid,
			vectorWeight: 0.6,
			textWeight:   0.4,
			setupFunc: func(qb *queryBuilder) {
				qb.addVectorArg(pgvector.NewVector([]float32{0.1, 0.2, 0.3}))
				qb.addHybridFtsCondition("test")
				qb.addScoreFilter(0.5)
			},
			expectedContains: []string{"WHERE", ">= 0.500", "ORDER BY", "DESC"},
			expectedOrder:    "",
			minArgs:          2,
		},

		// Filter Query Tests
		// 过滤查询测试。
		{
			name:        "filter_with_ids",
			builderType: vectorstore.SearchModeFilter,
			setupFunc: func(qb *queryBuilder) {
				qb.addIDFilter([]string{"doc1", "doc2", "doc3"})
			},
			expectedContains: []string{"SELECT", "1.0 as score", "WHERE", "id IN"},
			expectedOrder:    "ORDER BY created_at DESC",
			minArgs:          3,
		},
		{
			name:        "filter_with_metadata",
			builderType: vectorstore.SearchModeFilter,
			setupFunc: func(qb *queryBuilder) {
				qb.addMetadataFilter(map[string]any{"category": "AI"})
			},
			expectedContains: []string{"1.0 as score", "metadata @>", "::jsonb"},
			expectedOrder:    "ORDER BY created_at DESC",
			minArgs:          1,
		},
		{
			name:        "filter_with_both",
			builderType: vectorstore.SearchModeFilter,
			setupFunc: func(qb *queryBuilder) {
				qb.addIDFilter([]string{"doc1", "doc2"})
				qb.addMetadataFilter(map[string]any{"category": "AI"})
			},
			expectedContains: []string{"id IN", "metadata @>"},
			expectedOrder:    "ORDER BY created_at DESC",
			minArgs:          3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create appropriate builder based on type
			// 按类型创建相应构建器。
			var qb *queryBuilder
			switch tt.builderType {
			case vectorstore.SearchModeVector:
				qb = newVectorQueryBuilder(defaultOptions)
			case vectorstore.SearchModeKeyword:
				qb = newKeywordQueryBuilder(defaultOptions)
			case vectorstore.SearchModeHybrid:
				qb = newHybridQueryBuilder(defaultOptions, tt.vectorWeight, tt.textWeight)
				assert.Equal(t, tt.vectorWeight, qb.vectorWeight)
				assert.Equal(t, tt.textWeight, qb.textWeight)
			case vectorstore.SearchModeFilter:
				qb = newFilterQueryBuilder(defaultOptions)
			}

			// Verify builder configuration
			// 验证构建器配置。
			assert.Equal(t, tt.builderType, qb.searchMode)
			if tt.expectedOrder != "" {
				assert.Equal(t, tt.expectedOrder, qb.orderClause)
			}

			// Setup and build query
			// 配置并构建查询。
			tt.setupFunc(qb)
			sql, args := qb.build(10)

			// Verify SQL structure
			// 验证 SQL 结构。
			for _, expected := range tt.expectedContains {
				assert.Contains(t, sql, expected, "SQL should contain: %s", expected)
			}

			// Verify arguments
			// 验证参数。
			assert.GreaterOrEqual(t, len(args), tt.minArgs)
		})
	}
}

// TestBuildSelectClause tests the dynamic SELECT clause building
// 测试动态构建 SELECT 子句。
func TestBuildSelectClause(t *testing.T) {
	tests := []struct {
		name                string                 `desc:"测试用例名称"`
		mode                vectorstore.SearchMode `desc:"运行模式"`
		vectorWeight        float64                `desc:"向量检索权重"`
		textWeight          float64                `desc:"文本检索权重"`
		textQueryPos        int                    `desc:"文本查询参数位置"`
		expectedContains    []string               `desc:"预期包含的内容"`
		expectedNotContains []string               `desc:"预期不包含的内容"`
	}{
		{
			name:             "vector_mode",
			mode:             vectorstore.SearchModeVector,
			expectedContains: []string{"(1.0 - (embedding <=> $1) / 2.0) as score"},
		},
		{
			name:             "keyword_mode_with_text",
			mode:             vectorstore.SearchModeKeyword,
			textQueryPos:     1,
			expectedContains: []string{"ts_rank", "as score"},
		},
		{
			name:             "keyword_mode_without_text",
			mode:             vectorstore.SearchModeKeyword,
			textQueryPos:     0,
			expectedContains: []string{"0.0 as score"},
		},
		{
			name:             "hybrid_mode_with_text",
			mode:             vectorstore.SearchModeHybrid,
			vectorWeight:     0.6,
			textWeight:       0.4,
			textQueryPos:     2,
			expectedContains: []string{"0.600", "0.400", "as score", "ts_rank", "/ (COALESCE(ts_rank"},
		},
		{
			name:                "hybrid_mode_without_text",
			mode:                vectorstore.SearchModeHybrid,
			vectorWeight:        0.8,
			textWeight:          0.2,
			textQueryPos:        0,
			expectedContains:    []string{"0.800", "as score"},
			expectedNotContains: []string{"ts_rank"},
		},
		{
			name:             "filter_mode",
			mode:             vectorstore.SearchModeFilter,
			expectedContains: []string{"1.0 as score"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var qb *queryBuilder
			switch tt.mode {
			case vectorstore.SearchModeVector:
				qb = newVectorQueryBuilder(defaultOptions)
			case vectorstore.SearchModeKeyword:
				qb = newKeywordQueryBuilder(defaultOptions)
			case vectorstore.SearchModeHybrid:
				qb = newHybridQueryBuilder(defaultOptions, tt.vectorWeight, tt.textWeight)
			case vectorstore.SearchModeFilter:
				qb = newFilterQueryBuilder(defaultOptions)
			}

			qb.textQueryPos = tt.textQueryPos
			selectClause := qb.buildSelectClause()

			// Check expected contains
			// 检查应包含的内容。
			for _, expected := range tt.expectedContains {
				assert.Contains(t, selectClause, expected)
			}

			// Check expected not contains
			// 检查不应包含的内容。
			for _, notExpected := range tt.expectedNotContains {
				assert.NotContains(t, selectClause, notExpected)
			}
		})
	}
}

// TestQueryBuilderEdgeCases tests edge cases and empty filter handling
// 测试查询构建器的边界情况及空过滤器处理。
func TestQueryBuilderEdgeCases(t *testing.T) {
	tests := []struct {
		name                string         `desc:"测试用例名称"`
		idFilter            []string       `desc:"标识过滤条件"`
		metadataFilter      map[string]any `desc:"元数据过滤条件"`
		expectedContains    []string       `desc:"预期包含的内容"`
		expectedNotContains []string       `desc:"预期不包含的内容"`
	}{
		{
			name:                "empty_filters",
			idFilter:            []string{},
			metadataFilter:      map[string]any{},
			expectedNotContains: []string{"id IN", "metadata @>"},
		},
		{
			name:                "empty_id_filter_only",
			idFilter:            []string{},
			metadataFilter:      map[string]any{"test": "value"},
			expectedContains:    []string{"metadata @>"},
			expectedNotContains: []string{"id IN"},
		},
		{
			name:                "empty_metadata_filter_only",
			idFilter:            []string{"doc1"},
			metadataFilter:      map[string]any{},
			expectedContains:    []string{"id IN"},
			expectedNotContains: []string{"metadata @>"},
		},
		{
			name:             "both_filters_present",
			idFilter:         []string{"doc1", "doc2"},
			metadataFilter:   map[string]any{"test": "value", "score": 95},
			expectedContains: []string{"id IN", "metadata @>"},
		},
		{
			name:                "nil_metadata_filter",
			idFilter:            []string{"doc1"},
			metadataFilter:      nil,
			expectedContains:    []string{"id IN"},
			expectedNotContains: []string{"metadata @>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			qb := newVectorQueryBuilder(defaultOptions)

			// Add filters
			// 添加过滤条件。
			qb.addIDFilter(tt.idFilter)
			qb.addMetadataFilter(tt.metadataFilter)

			sql, _ := qb.build(10)

			// Check expected contains
			// 检查应包含的内容。
			for _, expected := range tt.expectedContains {
				assert.Contains(t, sql, expected)
			}

			// Check expected not contains
			// 检查不应包含的内容。
			for _, notExpected := range tt.expectedNotContains {
				assert.NotContains(t, sql, notExpected)
			}
		})
	}
}

// TestMetadataQueryBuilder tests metadata query builder without database
// 不连接数据库测试元数据查询构建器。
func TestMetadataQueryBuilder(t *testing.T) {
	tests := []struct {
		name             string                      `desc:"测试用例名称"`
		setupFunc        func(*metadataQueryBuilder) `desc:"初始化函数"`
		limit            int                         `desc:"数量上限"`
		offset           int                         `desc:"偏移量"`
		expectedContains []string                    `desc:"预期包含的内容"`
		expectedArgs     int                         `desc:"预期参数"`
	}{
		{
			name:      "basic_query",
			setupFunc: func(mqb *metadataQueryBuilder) {},
			limit:     10,
			offset:    0,
			expectedContains: []string{
				"SELECT *",
				"0.0 as vector_score",
				"0.0 as text_score",
				"0.0 as score",
				"FROM documents",
				"WHERE 1=1",
				"ORDER BY created_at, id",
				"LIMIT $1 OFFSET $2",
			},
			expectedArgs: 2,
		},
		{
			name: "custom_order_fields",
			setupFunc: func(mqb *metadataQueryBuilder) {
				mqb.o.createdAtFieldName = "inserted_at"
				mqb.o.idFieldName = "document_key"
			},
			limit:  256,
			offset: 256,
			expectedContains: []string{
				"ORDER BY inserted_at, document_key",
				"LIMIT $1 OFFSET $2",
			},
			expectedArgs: 2,
		},
		{
			name: "with_id_filter",
			setupFunc: func(mqb *metadataQueryBuilder) {
				mqb.addIDFilter([]string{"id1", "id2", "id3"})
			},
			limit:  10,
			offset: 0,
			expectedContains: []string{
				"id IN ($1, $2, $3)",
			},
			// id1, id2, id3, limit, offset
			// 三个标识、数量限制及偏移量。
			expectedArgs: 5,
		},
		{
			name: "with_metadata_filter",
			setupFunc: func(mqb *metadataQueryBuilder) {
				mqb.addMetadataFilter(map[string]any{"category": "test", "status": "active"})
			},
			limit:  10,
			offset: 0,
			expectedContains: []string{
				"metadata @> $1::jsonb",
			},
			// metadata, limit, offset
			// 元数据、数量限制及偏移量。
			expectedArgs: 3,
		},
		{
			name: "with_both_filters",
			setupFunc: func(mqb *metadataQueryBuilder) {
				mqb.addIDFilter([]string{"id1", "id2"})
				mqb.addMetadataFilter(map[string]any{"category": "test"})
			},
			limit:  5,
			offset: 10,
			expectedContains: []string{
				"id IN ($1, $2)",
				"metadata @> $3::jsonb",
			},
			// id1, id2, metadata, limit, offset
			// 两个标识、元数据、数量限制及偏移量。
			expectedArgs: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mqb := newMetadataQueryBuilder(defaultOptions)
			tt.setupFunc(mqb)

			sql, args := mqb.buildWithPagination(tt.limit, tt.offset)

			// Verify SQL structure
			// 验证 SQL 结构。
			for _, expected := range tt.expectedContains {
				assert.Contains(t, sql, expected)
			}

			// Verify arguments
			// 验证参数。
			assert.Len(t, args, tt.expectedArgs)
			assert.Equal(t, tt.limit, args[len(args)-2])
			assert.Equal(t, tt.offset, args[len(args)-1])
		})
	}
}

// TestCountQueryBuilder tests count query builder without database
// 不连接数据库测试计数查询构建器。
func TestCountQueryBuilder(t *testing.T) {
	tests := []struct {
		name         string                   `desc:"测试用例名称"`
		setupFunc    func(*countQueryBuilder) `desc:"初始化函数"`
		expectedSQL  string                   `desc:"预期的 SQL 语句"`
		expectedArgs int                      `desc:"预期参数"`
	}{
		{
			name:         "basic_count",
			setupFunc:    func(cqb *countQueryBuilder) {},
			expectedSQL:  "SELECT COUNT(*) FROM documents WHERE 1=1",
			expectedArgs: 0,
		},
		{
			name: "count_with_metadata_filter",
			setupFunc: func(cqb *countQueryBuilder) {
				cqb.addMetadataFilter(map[string]any{"category": "science", "status": "published"})
			},
			expectedSQL:  "SELECT COUNT(*) FROM documents WHERE 1=1 AND metadata @> $1::jsonb",
			expectedArgs: 1,
		},
		{
			name: "count_with_empty_filter",
			setupFunc: func(cqb *countQueryBuilder) {
				cqb.addMetadataFilter(map[string]any{})
			},
			expectedSQL:  "SELECT COUNT(*) FROM documents WHERE 1=1",
			expectedArgs: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cqb := newCountQueryBuilder(defaultOptions)
			tt.setupFunc(cqb)

			sql, args := cqb.build()

			assert.Equal(t, tt.expectedSQL, sql)
			assert.Len(t, args, tt.expectedArgs)
		})
	}
}

// TestDeleteSQLBuilder tests delete SQL builder without database
// 不连接数据库测试删除语句构建器。
func TestDeleteSQLBuilder(t *testing.T) {
	tests := []struct {
		name         string                  `desc:"测试用例名称"`
		setupFunc    func(*deleteSQLBuilder) `desc:"初始化函数"`
		expectedSQL  string                  `desc:"预期的 SQL 语句"`
		expectedArgs int                     `desc:"预期参数"`
		validateArgs func(*testing.T, []any) `desc:"参数校验函数"`
	}{
		{
			name:         "basic_delete",
			setupFunc:    func(dsb *deleteSQLBuilder) {},
			expectedSQL:  "DELETE FROM documents WHERE 1=1",
			expectedArgs: 0,
		},
		{
			name: "delete_with_id_filter",
			setupFunc: func(dsb *deleteSQLBuilder) {
				dsb.addIDFilter([]string{"doc1", "doc2", "doc3"})
			},
			expectedSQL:  "DELETE FROM documents WHERE 1=1 AND id IN ($1, $2, $3)",
			expectedArgs: 3,
			validateArgs: func(t *testing.T, args []any) {
				assert.Equal(t, []any{"doc1", "doc2", "doc3"}, args)
			},
		},
		{
			name: "delete_with_metadata_filter",
			setupFunc: func(dsb *deleteSQLBuilder) {
				dsb.addMetadataFilter(map[string]any{"category": "test", "status": "deleted"})
			},
			expectedSQL:  "DELETE FROM documents WHERE 1=1 AND metadata @> $1::jsonb",
			expectedArgs: 1,
		},
		{
			name: "delete_with_both_filters",
			setupFunc: func(dsb *deleteSQLBuilder) {
				dsb.addIDFilter([]string{"doc1", "doc2"})
				dsb.addMetadataFilter(map[string]any{"category": "test"})
			},
			expectedSQL:  "DELETE FROM documents WHERE 1=1 AND id IN ($1, $2) AND metadata @> $3::jsonb",
			expectedArgs: 3,
			validateArgs: func(t *testing.T, args []any) {
				assert.Equal(t, "doc1", args[0])
				assert.Equal(t, "doc2", args[1])
				assert.Contains(t, args[2], "category")
			},
		},
		{
			name: "delete_with_empty_filters",
			setupFunc: func(dsb *deleteSQLBuilder) {
				dsb.addIDFilter([]string{})
				dsb.addMetadataFilter(map[string]any{})
			},
			expectedSQL:  "DELETE FROM documents WHERE 1=1",
			expectedArgs: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsb := newDeleteSQLBuilder(defaultOptions)
			tt.setupFunc(dsb)

			sql, args := dsb.build()

			assert.Equal(t, tt.expectedSQL, sql)
			assert.Len(t, args, tt.expectedArgs)

			if tt.validateArgs != nil {
				tt.validateArgs(t, args)
			}
		})
	}
}

// TestBuildUpsertSQL tests the upsert SQL generation
// 测试插入或更新语句生成。
func TestBuildUpsertSQL(t *testing.T) {
	o := defaultOptions
	o.table = "test_table"

	expected := `
		INSERT INTO test_table (id, name, content, embedding, metadata, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			content = EXCLUDED.content,
			embedding = EXCLUDED.embedding,
			metadata = EXCLUDED.metadata,
			updated_at = EXCLUDED.updated_at`

	upsertSQL := buildUpsertSQL(o)
	assert.Equal(t, expected, upsertSQL)
}

// TestQueryBuilderFilterCondition tests filter condition handling
// 测试查询构建器处理过滤条件。
func TestQueryBuilderFilterCondition(t *testing.T) {
	tests := []struct {
		name             string             `desc:"测试用例名称"`
		condition        *condConvertResult `desc:"筛选条件"`
		expectedContains []string           `desc:"预期包含的内容"`
	}{
		{
			name: "simple_condition",
			condition: &condConvertResult{
				cond: "age > 18",
				args: []any{},
			},
			expectedContains: []string{"WHERE", "age > 18"},
		},
		{
			name: "condition_with_args",
			condition: &condConvertResult{
				cond: "name = $1 AND age > $2",
				args: []any{"John", 18},
			},
			expectedContains: []string{"WHERE", "name = $1", "age > $2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			qb := newVectorQueryBuilder(defaultOptions)
			qb.addFilterCondition(tt.condition)

			sql, _ := qb.build(10)

			for _, expected := range tt.expectedContains {
				assert.Contains(t, sql, expected)
			}
		})
	}
}

// TestQueryBuilderMultipleFilters tests combining multiple filters
// 测试组合多个过滤器。
func TestQueryBuilderMultipleFilters(t *testing.T) {
	qb := newVectorQueryBuilder(defaultOptions)

	// Add vector
	// 添加向量。
	vector := pgvector.NewVector([]float32{0.1, 0.2, 0.3})
	qb.addVectorArg(vector)

	// Add ID filter
	// 添加标识过滤器。
	qb.addIDFilter([]string{"doc1", "doc2"})

	// Add metadata filter
	// 添加元数据过滤器。
	qb.addMetadataFilter(map[string]any{"category": "AI", "score": 95})

	// Add score filter
	// 添加分数过滤器。
	qb.addScoreFilter(0.8)

	// Add filter condition
	// 添加过滤条件。
	qb.addFilterCondition(&condConvertResult{
		cond: "created_at > $5",
		args: []any{},
	})

	sql, args := qb.build(10)

	// Verify all filters are present
	// 验证所有过滤条件均存在。
	require.Contains(t, sql, "id IN")
	require.Contains(t, sql, "metadata @>")
	require.Contains(t, sql, ">= 0.800")
	require.Contains(t, sql, "created_at > $")

	// Verify we have multiple arguments
	// 验证包含多个参数。
	assert.GreaterOrEqual(t, len(args), 4, "Should have at least vector + 2 ids + metadata + limit")
}

// TestUpdateByFilterBuilder tests the updateByFilterBuilder functionality
// 测试按条件更新构建器。
func TestUpdateByFilterBuilder(t *testing.T) {
	t.Run("basic_field_update", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addField("name", "new_name")
		ub.addIDFilter([]string{"doc1", "doc2"})

		sql, args := ub.build()

		assert.Contains(t, sql, "UPDATE documents SET")
		assert.Contains(t, sql, "updated_at = $1")
		assert.Contains(t, sql, "name = $2")
		assert.Contains(t, sql, "WHERE")
		assert.Contains(t, sql, "id IN")
		// timestamp + name + 2 ids
		// 时间戳、名称和两个标识。
		assert.Len(t, args, 4)
	})

	t.Run("multiple_fields_update", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addField("name", "new_name")
		ub.addField("content", "new_content")
		ub.addIDFilter([]string{"doc1"})

		sql, args := ub.build()

		assert.Contains(t, sql, "name = $2")
		assert.Contains(t, sql, "content = $3")
		// timestamp + name + content + 1 id
		// 时间戳、名称、内容和一个标识。
		assert.Len(t, args, 4)
	})

	t.Run("metadata_field_update", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addMetadataField("status", "archived")
		ub.addIDFilter([]string{"doc1"})

		sql, args := ub.build()

		assert.Contains(t, sql, "jsonb_set")
		// SQL ARRAY constructor
		// SQL 数组构造器。
		assert.Contains(t, sql, "ARRAY[$2]::text[]")
		// parameterized value
		// 参数化的值。
		assert.Contains(t, sql, "$3::jsonb")
		// timestamp + field + value + 1 id
		// 时间戳、字段、值和一个标识。
		assert.Len(t, args, 4)
		// plain string field name
		// 普通字符串字段名。
		assert.Equal(t, "status", args[1])
		// JSON encoded string
		// JSON 编码的字符串。
		assert.Equal(t, `"archived"`, args[2])
	})

	t.Run("metadata_field_with_number", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addMetadataField("score", 95)
		ub.addIDFilter([]string{"doc1"})

		sql, args := ub.build()

		assert.Contains(t, sql, "jsonb_set")
		assert.Contains(t, sql, "ARRAY[$2]::text[]")
		// plain string field name
		// 普通字符串字段名。
		assert.Equal(t, "score", args[1])
		// JSON encoded number
		// JSON 编码的数字。
		assert.Equal(t, "95", args[2])
	})

	t.Run("metadata_field_with_bool", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addMetadataField("active", true)
		ub.addIDFilter([]string{"doc1"})

		sql, args := ub.build()

		assert.Contains(t, sql, "jsonb_set")
		assert.Contains(t, sql, "ARRAY[$2]::text[]")
		// plain string field name
		// 普通字符串字段名。
		assert.Equal(t, "active", args[1])
		// JSON encoded bool
		// JSON 编码的布尔值。
		assert.Equal(t, "true", args[2])
	})

	t.Run("embedding_field_update", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addEmbeddingField([]float64{0.1, 0.2, 0.3})
		ub.addIDFilter([]string{"doc1"})

		sql, args := ub.build()

		assert.Contains(t, sql, "embedding = $2")
		// timestamp + embedding + 1 id
		// 时间戳、向量和一个标识。
		assert.Len(t, args, 3)
	})

	t.Run("with_metadata_filter", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addField("name", "new_name")
		ub.addMetadataFilter(map[string]any{"category": "test"})

		sql, args := ub.build()

		assert.Contains(t, sql, "metadata @>")
		assert.Contains(t, sql, "::jsonb")
		// timestamp + name + metadata filter
		// 时间戳、名称和元数据过滤器。
		assert.Len(t, args, 3)
	})

	t.Run("combined_filters_and_updates", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addField("name", "new_name")
		ub.addMetadataField("status", "updated")
		ub.addIDFilter([]string{"doc1", "doc2"})
		ub.addMetadataFilter(map[string]any{"category": "test"})

		sql, args := ub.build()

		assert.Contains(t, sql, "UPDATE documents SET")
		assert.Contains(t, sql, "name =")
		assert.Contains(t, sql, "jsonb_set")
		assert.Contains(t, sql, "id IN")
		assert.Contains(t, sql, "metadata @>")
		// timestamp + name + path + value + 2 ids + metadata filter
		// 时间戳、名称、路径、值、两个标识和元数据过滤器。
		assert.Len(t, args, 7)
	})

	t.Run("with_filter_condition", func(t *testing.T) {
		ub := newUpdateByFilterBuilder(defaultOptions)
		ub.addField("name", "new_name")
		ub.addFilterCondition(&condConvertResult{
			cond: "created_at > $%d",
			args: []any{1000},
		})

		sql, args := ub.build()

		assert.Contains(t, sql, "created_at >")
		// timestamp + name + created_at value
		// 时间戳、名称和创建时间值。
		assert.Len(t, args, 3)
	})

	t.Run("metadata_field_with_special_chars", func(t *testing.T) {
		// With ARRAY[$n] constructor, special characters are safe
		// 使用参数化数组构造器可安全处理特殊字符。
		testCases := []struct {
			field string `desc:"字段名称"`
			desc  string `desc:"描述信息"`
		}{
			{field: "test}", desc: "closing brace"},
			{field: "test{", desc: "opening brace"},
			{field: `test"`, desc: "double quote"},
			{field: "test'", desc: "single quote"},
			{field: `test\`, desc: "backslash"},
		}

		for _, tc := range testCases {
			t.Run(tc.desc, func(t *testing.T) {
				ub := newUpdateByFilterBuilder(defaultOptions)
				err := ub.addMetadataField(tc.field, "value")
				// parameterized field handles special chars safely
				// 参数化字段可安全处理特殊字符。
				assert.NoError(t, err)

				sql, args := ub.build()
				assert.Contains(t, sql, "ARRAY[$2]::text[]")
				// field preserved as plain string
				// 字段按普通字符串保留。
				assert.Equal(t, tc.field, args[1])
			})
		}
	})
}

// TestRRFRankQueryBuilder tests the RRF rank query builder functionality
// 测试倒数排名融合的排名查询构建器。
func TestRRFRankQueryBuilder(t *testing.T) {
	vector := pgvector.NewVector([]float32{0.1, 0.2, 0.3})

	t.Run("vector_rank_query_basic", func(t *testing.T) {
		rb := newRRFRankQueryBuilder(defaultOptions)
		rb.args = append(rb.args, vector)
		rb.argIndex++

		sql, args := rb.buildVectorRankQuery(30)

		assert.Contains(t, sql, "SELECT id, ROW_NUMBER()")
		assert.Contains(t, sql, "ORDER BY embedding <=> $1")
		assert.Contains(t, sql, "LIMIT 30")
		assert.Len(t, args, 1)
	})

	t.Run("vector_rank_query_with_filter", func(t *testing.T) {
		rb := newRRFRankQueryBuilder(defaultOptions)
		rb.args = append(rb.args, vector)
		rb.argIndex++
		rb.addMetadataFilter(map[string]any{"category": "AI"})

		sql, args := rb.buildVectorRankQuery(30)

		assert.Contains(t, sql, "metadata @>")
		assert.Contains(t, sql, "LIMIT 30")
		// vector + metadata
		// 向量和元数据。
		assert.Len(t, args, 2)
	})

	t.Run("text_rank_query_basic", func(t *testing.T) {
		rb := newRRFRankQueryBuilder(defaultOptions)
		rb.args = append(rb.args, "test query")
		textQueryPos := rb.argIndex
		rb.argIndex++

		sql, args := rb.buildTextRankQuery(textQueryPos, 30)

		assert.Contains(t, sql, "SELECT id, ROW_NUMBER()")
		assert.Contains(t, sql, "to_tsvector")
		assert.Contains(t, sql, "ts_rank")
		assert.Contains(t, sql, "LIMIT 30")
		assert.Len(t, args, 1)
	})

	t.Run("text_rank_query_with_filter", func(t *testing.T) {
		rb := newRRFRankQueryBuilder(defaultOptions)
		rb.args = append(rb.args, "test query")
		textQueryPos := rb.argIndex
		rb.argIndex++
		rb.addMetadataFilter(map[string]any{"category": "AI"})

		sql, args := rb.buildTextRankQuery(textQueryPos, 30)

		assert.Contains(t, sql, "metadata @>")
		assert.Contains(t, sql, "to_tsvector")
		assert.Contains(t, sql, "LIMIT 30")
		// text query + metadata
		// 查询文本和元数据。
		assert.Len(t, args, 2)
	})

	t.Run("text_rank_query_with_id_filter", func(t *testing.T) {
		rb := newRRFRankQueryBuilder(defaultOptions)
		rb.args = append(rb.args, "test query")
		textQueryPos := rb.argIndex
		rb.argIndex++
		rb.addIDFilter([]string{"doc1", "doc2"})

		sql, args := rb.buildTextRankQuery(textQueryPos, 50)

		assert.Contains(t, sql, "id IN")
		assert.Contains(t, sql, "to_tsvector")
		assert.Contains(t, sql, "LIMIT 50")
		// text query + 2 ids
		// 查询文本和两个标识。
		assert.Len(t, args, 3)
	})

	t.Run("weighted_fusion_mode_unchanged", func(t *testing.T) {
		o := defaultOptions
		o.fusionMode = HybridFusionWeighted

		qb := newHybridQueryBuilder(o, 0.7, 0.3)
		qb.addVectorArg(vector)
		qb.addHybridFtsCondition("test query")

		sql, _ := qb.build(10)

		assert.Contains(t, sql, "vector_score * 0.700")
		assert.Contains(t, sql, "text_score * 0.300")
	})
}

// TestBuildFetchByIDsQuery tests the fetch-by-IDs query builder
// 测试按标识读取的查询构建器。
func TestBuildFetchByIDsQuery(t *testing.T) {
	t.Run("single_id", func(t *testing.T) {
		sql := buildFetchByIDsQuery(defaultOptions, 1)
		assert.Contains(t, sql, "WHERE id IN ($1)")
		assert.Contains(t, sql, "0.0 as vector_score")
		assert.Contains(t, sql, "0.0 as text_score")
		assert.Contains(t, sql, "0.0 as score")
	})

	t.Run("multiple_ids", func(t *testing.T) {
		sql := buildFetchByIDsQuery(defaultOptions, 3)
		assert.Contains(t, sql, "WHERE id IN ($1, $2, $3)")
	})

	t.Run("custom_table", func(t *testing.T) {
		o := defaultOptions
		o.table = "custom_docs"
		sql := buildFetchByIDsQuery(o, 2)
		assert.Contains(t, sql, "FROM custom_docs")
	})
}
