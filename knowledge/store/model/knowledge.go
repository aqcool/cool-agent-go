// Package model 定义各关系型存储适配器共用的 GORM 表映射和 JSON 序列化规则。
// 列的物理类型、索引和约束由各数据库的迁移脚本管理。
package model

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Knowledge 对应知识库表。字段定义和处理配置由库内知识共享。
type Knowledge struct {
	ID             int64                `gorm:"column:id;primaryKey;autoIncrement:false;comment:知识库ID" desc:"知识库ID"`
	TenantID       int64                `gorm:"column:tenant_id;not null;comment:租户ID" desc:"租户ID"`
	Name           string               `gorm:"column:name;not null;comment:知识库名称" desc:"知识库名称"`
	Type           string               `gorm:"column:type;not null;comment:知识库类型" desc:"知识库类型"`
	Status         string               `gorm:"column:status;not null;default:enabled;comment:知识库状态" desc:"知识库状态"`
	GraphEnabled   bool                 `gorm:"column:graph_enabled;not null;default:false;comment:是否启用知识图谱" desc:"是否启用知识图谱"`
	MetadataSchema store.MetadataSchema `gorm:"column:metadata_schema;serializer:knowledge_json;not null;comment:知识元数据字段定义" desc:"知识元数据字段定义"`
	Processing     map[string]any       `gorm:"column:processing;serializer:knowledge_json;not null;comment:内容处理配置" desc:"内容处理配置"`
	Models         map[string]string    `gorm:"column:models;serializer:json;not null;comment:模型用途与模型引用的映射" desc:"模型用途与模型引用的映射"`
	CreatedAt      time.Time            `gorm:"column:created_at;not null;autoCreateTime;comment:创建时间" desc:"创建时间"`
	UpdatedAt      time.Time            `gorm:"column:updated_at;not null;autoUpdateTime;comment:更新时间" desc:"更新时间"`
	DeletedAt      gorm.DeletedAt       `gorm:"column:deleted_at;comment:软删除时间" desc:"软删除时间"`
}

// TableName 指定知识库表名。
func (Knowledge) TableName() string { return "knowledge" }

// 仅动态字段使用专用序列化器，保留大整数精度，不覆盖 GORM 内置的 json 序列化器。
type knowledgeJSON struct {
	schema.JSONSerializer `desc:"GORM 标准 JSON 写入逻辑"`
}

func init() { schema.RegisterSerializer("knowledge_json", knowledgeJSON{}) }

// Scan 将动态数值读为 json.Number，避免编辑元数据时丢失整数精度。
func (j knowledgeJSON) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, value any) error {
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return j.JSONSerializer.Scan(ctx, field, dst, value)
	}
	decoded := reflect.New(field.FieldType)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(decoded.Interface()); err != nil {
		return err
	}
	field.ReflectValueOf(ctx, dst).Set(decoded.Elem())
	return nil
}
