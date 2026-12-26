package store

import "time"

const (
	// KnowledgeTypeGeneral 通用知识库
	KnowledgeTypeGeneral = "general"
	// KnowledgeTypeFAQ 问答知识库。
	KnowledgeTypeFAQ = "faq"
	// KnowledgeTypeWiki  Wiki 知识库。
	KnowledgeTypeWiki = "wiki"
)

// KnowledgeSpec 定义知识库的可编辑配置。
type KnowledgeSpec struct {
	Name           string            `json:"name" desc:"知识库名称"`
	Type           string            `json:"type" desc:"知识库类型"`
	GraphEnabled   bool              `json:"graph_enabled" desc:"是否启用知识图谱"`
	MetadataSchema MetadataSchema    `json:"metadata_schema" desc:"知识元数据字段定义"`
	Processing     map[string]any    `json:"processing" desc:"内容处理配置"`
	Models         map[string]string `json:"models" desc:"模型用途与模型引用的映射"`
}

// Knowledge 保存库内知识共用的配置和启停状态。
type Knowledge struct {
	Scope         `desc:"知识库作用域"`
	KnowledgeSpec `desc:"知识库配置"`
	Status        string    `json:"status" desc:"知识库状态"`
	CreatedAt     time.Time `json:"created_at" desc:"创建时间"`
	UpdatedAt     time.Time `json:"updated_at" desc:"更新时间"`
}
