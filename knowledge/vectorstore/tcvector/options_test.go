package tcvector

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestAllOptions tests all configuration option functions
// 测试全部配置选项函数。
func TestAllOptions(t *testing.T) {
	opt := defaultOptions

	// Test WithURL
	// 测试服务地址选项。
	WithURL("http://test.com")(&opt)
	assert.Equal(t, "http://test.com", opt.url)

	// Test WithUsername
	// 测试用户名选项。
	WithUsername("testuser")(&opt)
	assert.Equal(t, "testuser", opt.username)

	// Test WithPassword
	// 测试密码选项。
	WithPassword("testpass")(&opt)
	assert.Equal(t, "testpass", opt.password)

	// Test WithDatabase
	// 测试数据库选项。
	WithDatabase("test_db")(&opt)
	assert.Equal(t, "test_db", opt.database)

	// Test WithCollection
	// 测试集合选项。
	WithCollection("test_col")(&opt)
	assert.Equal(t, "test_col", opt.collection)

	// Test WithIndexDimension
	// 测试索引维度选项。
	WithIndexDimension(768)(&opt)
	assert.Equal(t, uint32(768), opt.indexDimension)

	// Test WithReplicas
	// 测试副本数选项。
	WithReplicas(3)(&opt)
	assert.Equal(t, uint32(3), opt.replicas)

	// Test WithSharding
	// 测试分片数选项。
	WithSharding(5)(&opt)
	assert.Equal(t, uint32(5), opt.sharding)

	// Test WithEnableTSVector
	// 测试文本搜索向量开关。
	WithEnableTSVector(true)(&opt)
	assert.True(t, opt.enableTSVector)

	// Test WithHybridSearchWeights
	// 测试混合搜索权重选项。
	WithHybridSearchWeights(0.7, 0.3)(&opt)
	assert.Equal(t, 0.7, opt.vectorWeight)
	assert.Equal(t, 0.3, opt.textWeight)

	// Test WithLanguage
	// 测试语言选项。
	WithLanguage("zh")(&opt)
	assert.Equal(t, "zh", opt.language)

	// Test WithTCVectorInstance
	// 测试命名实例选项。
	WithTCVectorInstance("instance1")(&opt)
	assert.Equal(t, "instance1", opt.instanceName)

	// Test WithExtraOptions
	// 测试额外选项。
	WithExtraOptions("opt1", 2)(&opt)
	assert.Contains(t, opt.extraOptions, "opt1")
	assert.Contains(t, opt.extraOptions, 2)

	// Test WithFilterIndexFields
	// 测试过滤索引字段选项。
	WithFilterIndexFields([]string{"field1", "field2"})(&opt)
	assert.Contains(t, opt.filterFields, "field1")
	assert.Contains(t, opt.filterFields, "field2")

	// Test WithMaxResults
	// 测试最大结果数选项。
	WithMaxResults(100)(&opt)
	assert.Equal(t, 100, opt.maxResults)

	// Test WithIDField
	// 测试标识字段选项。
	WithIDField("custom_id")(&opt)
	assert.Equal(t, "custom_id", opt.idFieldName)

	// Test WithNameField
	// 测试名称字段选项。
	WithNameField("custom_name")(&opt)
	assert.Equal(t, "custom_name", opt.nameFieldName)

	// Test WithContentField
	// 测试内容字段选项。
	WithContentField("custom_content")(&opt)
	assert.Equal(t, "custom_content", opt.contentFieldName)

	// Test WithEmbeddingField
	// 测试向量字段选项。
	WithEmbeddingField("custom_embedding")(&opt)
	assert.Equal(t, "custom_embedding", opt.embeddingFieldName)

	// Test WithMetadataField
	// 测试元数据字段选项。
	WithMetadataField("custom_metadata")(&opt)
	assert.Equal(t, "custom_metadata", opt.metadataFieldName)

	// Test WithCreatedAtField
	// 测试创建时间字段选项。
	WithCreatedAtField("custom_created")(&opt)
	assert.Equal(t, "custom_created", opt.createdAtFieldName)

	// Test WithUpdatedAtField
	// 测试更新时间字段选项。
	WithUpdatedAtField("custom_updated")(&opt)
	assert.Equal(t, "custom_updated", opt.updatedAtFieldName)

	// Test WithSparseVectorField
	// 测试稀疏向量字段选项。
	WithSparseVectorField("custom_sparse")(&opt)
	assert.Equal(t, "custom_sparse", opt.sparseVectorFieldName)

	// Test WithTCSparseEncoder
	// 测试稀疏编码器选项。
	sparseEncoder := newMockSparseEncoder()
	WithTCSparseEncoder(sparseEncoder)(&opt)
	assert.Same(t, sparseEncoder, opt.sparseEncoder)
}

// TestOptionsDefaults verifies default option values
// 验证选项默认值。
func TestOptionsDefaults(t *testing.T) {
	opt := defaultOptions

	assert.Equal(t, "cool-agent-go", opt.database)
	assert.Equal(t, "documents", opt.collection)
	assert.Equal(t, uint32(1536), opt.indexDimension)
	assert.Equal(t, 10, opt.maxResults)
	assert.Equal(t, 0.7, opt.vectorWeight)
	assert.Equal(t, 0.3, opt.textWeight)
	assert.True(t, opt.enableTSVector)
	assert.Equal(t, "vector", opt.embeddingFieldName)
	// Default has 2 filter fields
	// 默认有两个过滤字段。
	assert.Len(t, opt.filterFields, 2)
}

// TestOptionIndependence verifies options don't interfere
// 验证选项互不干扰。
func TestOptionIndependence(t *testing.T) {
	opt1 := defaultOptions
	opt2 := defaultOptions

	WithDatabase("db1")(&opt1)
	WithDatabase("db2")(&opt2)

	assert.Equal(t, "db1", opt1.database)
	assert.Equal(t, "db2", opt2.database)
	assert.NotEqual(t, opt1.database, opt2.database)
}
