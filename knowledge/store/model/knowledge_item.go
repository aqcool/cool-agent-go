package model

import (
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"gorm.io/gorm"
)

// KnowledgeItem 对应知识表。
type KnowledgeItem struct {
	ID            int64             `gorm:"column:id;primaryKey;autoIncrement:false;comment:知识ID" desc:"知识ID"`
	TenantID      int64             `gorm:"column:tenant_id;not null;comment:租户ID" desc:"租户ID"`
	KnowledgeID   int64             `gorm:"column:knowledge_id;not null;comment:知识库ID" desc:"知识库ID"`
	ContentType   string            `gorm:"column:content_type;not null;comment:原始资源内容类型" desc:"原始资源内容类型"`
	Title         string            `gorm:"column:title;not null;comment:知识标题" desc:"知识标题"`
	ContentHash   string            `gorm:"column:content_hash;not null;comment:原始内容哈希值" desc:"原始内容哈希值"`
	ParserKey     string            `gorm:"column:parser_key;not null;comment:解析器标识" desc:"解析器标识"`
	URI           string            `gorm:"column:uri;not null;comment:原始资源地址" desc:"原始资源地址"`
	Metadata      store.Metadata    `gorm:"column:metadata;serializer:knowledge_json;not null;comment:知识动态元数据" desc:"知识动态元数据"`
	Artifacts     map[string]string `gorm:"column:artifacts;serializer:json;not null;comment:解析产物地址" desc:"解析产物地址"`
	Status        string            `gorm:"column:status;not null;default:enabled;comment:知识启停状态" desc:"知识启停状态"`
	ProcessStatus string            `gorm:"column:process_status;not null;default:pending;comment:知识处理状态" desc:"知识处理状态"`
	CreatedAt     time.Time         `gorm:"column:created_at;not null;autoCreateTime;comment:创建时间" desc:"创建时间"`
	UpdatedAt     time.Time         `gorm:"column:updated_at;not null;autoUpdateTime;comment:更新时间" desc:"更新时间"`
	DeletedAt     gorm.DeletedAt    `gorm:"column:deleted_at;comment:软删除时间" desc:"软删除时间"`
}

// TableName 指定知识表名。
func (KnowledgeItem) TableName() string { return "knowledge_item" }
