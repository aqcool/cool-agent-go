package store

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
	// Locator 由解析层提供并校验，Store 原样保存。
	Locator Locator `json:"locator" desc:"分块在原始资料中的位置"`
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

// PageSpan 记录页码及该页对应的布局块。
type PageSpan struct {
	// Page 页码从 1 开始。
	Page int `json:"page" desc:"文档页码"`
	// BlockIDs 指向当前布局文件中该页的布局块。
	BlockIDs []string `json:"block_ids,omitempty" desc:"页内布局块ID列表"`
}

// Locator 记录分块在原始资料中的位置。时间和字节区间均为左闭右开。
type Locator struct {
	// Pages 一个分块可以横跨多页。
	Pages []PageSpan `json:"pages,omitempty" desc:"分块所跨页面及对应布局块"`
	// StartMS 与 EndMS 成对提供。指向 0 表示从媒体开头开始，nil 表示未设置。
	StartMS *int64 `json:"start_ms,omitempty" desc:"媒体起始时间（毫秒）"`
	// EndMS 结束时间不包含在片段内。
	EndMS *int64 `json:"end_ms,omitempty" desc:"媒体结束时间（毫秒）"`
	// StartByte 与 EndByte 成对提供，按 UTF-8 编码后的字节数计算。
	StartByte *int64 `json:"start_byte,omitempty" desc:"正文起始字节偏移"`
	// EndByte 指向区间结束后的第一个字节。
	EndByte *int64 `json:"end_byte,omitempty" desc:"正文结束字节偏移"`
}
