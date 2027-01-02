package store

import "github.com/aqcool/cool-agent-go/knowledge/location"

// ChunkTypeParent marks context stored for child hits and excluded from search.
const ChunkTypeParent = "parent"

// ChunkSpec 描述待写入的分块。父子关系通过同一条知识内的序号表达。
type ChunkSpec struct {
	// Index 同一条知识内从 0 开始连续编号。
	Index int `json:"index" desc:"分块序号"`
	// ParentIndex 引用同一条知识内序号更小的分块。
	ParentIndex *int `json:"parent_index" desc:"父分块序号"`
	// Type 表示分块用途，例如正文、父分块、表格或图片区域。
	Type string `json:"type" desc:"分块类型"`
	// Content 用于向读者展示正文。
	Content string `json:"content" desc:"分块正文"`
	// Locations records the source block, page, spatial, temporal, and byte positions.
	Locations []location.Span `json:"locations,omitempty" desc:"分块在原始资料中的位置"`
	// Metadata 只存章节等分块属性，知识过滤使用 Item.Metadata。
	Metadata Metadata `json:"metadata" desc:"分块自身的元数据"`
	// Status 默认启用，停用后仍可预览，检索时跳过该分块。
	Status string `json:"status" desc:"分块状态"`
}

// Chunk 表示知识的当前分块。
type Chunk struct {
	Scope `desc:"知识库作用域"`
	// ID 每次全量替换时重新分配。
	ID int64 `json:"id" desc:"分块ID"`
	// ItemID 标识当前知识库中的所属知识。
	ItemID    int64 `json:"item_id" desc:"所属知识ID"`
	ChunkSpec `desc:"分块内容与定位信息"`
}

// ChunkHit pairs a visible chunk with its backend-specific relevance score.
type ChunkHit struct {
	Chunk
	Score float64
}

// ChunkQuery filters stored chunk previews within one item.
type ChunkQuery struct {
	// ItemID identifies the item in the authorized scope.
	ItemID int64 `json:"item_id" desc:"所属知识ID"`
	// ParentID selects direct children of the chunk. Zero selects all chunks.
	ParentID int64 `json:"parent_id,omitempty" desc:"父分块ID"`
	// RootOnly selects chunks without a parent. It cannot be combined with ParentID.
	RootOnly bool `json:"root_only,omitempty" desc:"仅返回无父分块的分块"`
	// Page uses the same index cursor as ListChunks. Clear the cursor when the query changes.
	Page Page `json:"page" desc:"分页参数"`
}
