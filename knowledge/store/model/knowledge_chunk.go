package model

import (
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// KnowledgeChunk 对应分块表。每条知识只保留当前分块。
type KnowledgeChunk struct {
	ID          int64           `gorm:"column:id;primaryKey;autoIncrement:false;comment:分块ID" desc:"分块ID"`
	TenantID    int64           `gorm:"column:tenant_id;not null;comment:租户ID" desc:"租户ID"`
	KnowledgeID int64           `gorm:"column:knowledge_id;not null;comment:知识库ID" desc:"知识库ID"`
	ItemID      int64           `gorm:"column:item_id;not null;comment:所属知识ID" desc:"所属知识ID"`
	Index       int             `gorm:"column:index;not null;comment:分块序号" desc:"分块序号"`
	ParentIndex *int            `gorm:"column:parent_index;comment:父分块序号" desc:"父分块序号"`
	Type        string          `gorm:"column:type;not null;comment:分块类型" desc:"分块类型"`
	Content     string          `gorm:"column:content;not null;comment:分块正文" desc:"分块正文"`
	Locations   []location.Span `gorm:"column:locations;serializer:json;not null;comment:分块在原始资料中的位置" desc:"分块在原始资料中的位置"`
	Metadata    store.Metadata  `gorm:"column:metadata;serializer:knowledge_json;not null;comment:分块自身的元数据" desc:"分块自身的元数据"`
	Status      string          `gorm:"column:status;not null;default:enabled;comment:分块状态" desc:"分块状态"`
}

// TableName 指定知识分块表名。
func (KnowledgeChunk) TableName() string { return "knowledge_chunk" }
