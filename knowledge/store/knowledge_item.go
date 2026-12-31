package store

import (
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
)

const (
	// ProcessStatusPending 待处理。
	ProcessStatusPending = "pending"
	// ProcessStatusReady 已就绪
	ProcessStatusReady = "ready"
	// ProcessStatusFailed 处理失败。
	ProcessStatusFailed = "failed"
)

// ItemSpec 定义知识的可编辑内容，原件地址和内容类型由业务端校验。
type ItemSpec struct {
	// ContentType 由业务端提供原始资源的 MIME 类型，例如 application/pdf。
	ContentType string `json:"content_type" desc:"原始资源内容类型"`
	// Title 由调用方提供，命名规则由业务端决定。
	Title string `json:"title" desc:"知识标题"`
	// URI 原样保存原始资源地址，格式校验和访问授权由宿主负责。
	URI string `json:"uri" desc:"原始资源地址"`
	// ContentHash 由调用方计算，用于检测内容变化。不同知识可以具有相同的哈希值。
	ContentHash string `json:"content_hash" desc:"原始内容哈希值"`
	// ParserKey selects the parser for reprocessing. An empty key on update preserves the stored key.
	ParserKey string `json:"parser_key,omitempty" desc:"解析器标识"`
}

// NewItem 包含创建知识所需的资源信息和初始元数据。
type NewItem struct {
	ItemSpec `desc:"待创建的知识内容"`
	// Metadata 先为缺失字段应用默认值，再校验完整元数据。
	Metadata Metadata `json:"metadata" desc:"知识初始元数据"`
}

// Item 保存知识当前内容、元数据和当前解析产物地址。
type Item struct {
	Scope `desc:"知识库作用域"`
	// ID 编辑内容或重建分块时保持不变。
	ID       int64 `json:"id" desc:"知识ID"`
	ItemSpec `desc:"知识内容"`
	// Metadata 保存该条知识完整的动态字段值。
	Metadata Metadata `json:"metadata" desc:"知识动态元数据"`
	// Artifacts 按产物类型保存地址，类型和地址由调用方校验。
	Artifacts map[string]string `json:"artifacts" desc:"解析产物地址"`
	// Status 控制知识启停，默认启用。
	Status string `json:"status" desc:"知识启停状态"`
	// ProcessStatus 表示处理状态。仅启用且已就绪的知识可参与检索。
	ProcessStatus string    `json:"process_status" desc:"知识处理状态"`
	CreatedAt     time.Time `json:"created_at" desc:"创建时间"`
	UpdatedAt     time.Time `json:"updated_at" desc:"更新时间"`
}

// ItemQuery 组合知识属性和动态元数据条件，各条件在当前库范围内取交集。
type ItemQuery struct {
	// ContentType 非空时精确匹配原始资源的 MIME 类型。
	ContentType   string `json:"content_type" desc:"内容类型筛选条件"`
	Status        string `json:"status" desc:"知识启停状态筛选条件"`
	ProcessStatus string `json:"process_status" desc:"知识处理状态筛选条件"`
	// Filter 只能引用当前库中允许过滤的字段。
	Filter *searchfilter.UniversalFilterCondition `json:"filter" desc:"动态元数据过滤条件"`
	// SortBy 默认使用 id，支持 updated_at 或允许排序的 metadata.<key>。
	SortBy string `json:"sort_by" desc:"排序字段"`
	// Desc 同时调整排序字段和 ID 的顺序，缺失值始终排在最后。
	Desc bool `json:"desc" desc:"是否按降序排列"`
	Page Page `json:"page" desc:"分页参数"`
}

// ItemSummary 用于知识列表，省略原始资源地址、产物引用和分块。
type ItemSummary struct {
	ID            int64     `json:"id" desc:"知识ID"`
	Title         string    `json:"title" desc:"知识标题"`
	ContentType   string    `json:"content_type" desc:"原始资源内容类型"`
	Status        string    `json:"status" desc:"知识启停状态"`
	ProcessStatus string    `json:"process_status" desc:"知识处理状态"`
	Metadata      Metadata  `json:"metadata" desc:"知识动态元数据"`
	UpdatedAt     time.Time `json:"updated_at" desc:"更新时间"`
}
