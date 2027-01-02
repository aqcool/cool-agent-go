// Package store 定义知识库的持久化接口。调用方先校验权限，存储层再按租户和知识库限制读写范围。
package store

import (
	"context"
	"errors"
)

// Store 组合知识库管理、知识读写和分块管理能力。
type Store interface {
	// KnowledgeBases 管理租户下的知识库。
	KnowledgeBases
	// Items 管理库内知识。
	Items
	// Chunks 支持分块全量替换、单独启停、预览和检索回读。
	Chunks
}

// KnowledgeBases 管理指定租户下的知识库。
type KnowledgeBases interface {
	// CreateKnowledge 在指定租户下创建知识库，默认启用。
	CreateKnowledge(ctx context.Context, tenantID int64, spec KnowledgeSpec) (*Knowledge, error)
	// GetKnowledge 包含已停用的库，已删除的库返回 ErrNotFound。
	GetKnowledge(ctx context.Context, scope Scope) (*Knowledge, error)
	// ListKnowledge 按知识库 ID 升序分页列出指定租户的知识库。
	ListKnowledge(ctx context.Context, tenantID int64, page Page) (Result[Knowledge], error)
	// UpdateKnowledge 校验并保存新配置，调用方负责字段变更策略和已有数据的处理。
	UpdateKnowledge(ctx context.Context, scope Scope, spec KnowledgeSpec) (*Knowledge, error)
	// SetKnowledgeStatus 设置知识库状态，只接受 StatusEnabled 或 StatusDisabled，其他值返回 ErrInvalid。
	SetKnowledgeStatus(ctx context.Context, scope Scope, status string) (*Knowledge, error)
	// DeleteKnowledge 软删除知识库，库内知识和分块随即不可见，外部文件另行清理。
	DeleteKnowledge(ctx context.Context, scope Scope) error
}

// Items 管理知识的内容、元数据和处理状态。
type Items interface {
	// CreateItem 创建一条知识并应用元数据默认值。
	CreateItem(ctx context.Context, scope Scope, in NewItem) (*Item, error)
	// GetItem 按 ID 读取未删除的知识，包括待处理和停用的知识。
	GetItem(ctx context.Context, scope Scope, id int64) (*Item, error)
	// GetItems 按 ID 首次出现的顺序批量返回知识，跳过不存在或无权访问的记录。
	GetItems(ctx context.Context, scope Scope, ids []int64) ([]Item, error)
	// ListItems 分页返回知识摘要，无需加载资源地址或分块。
	ListItems(ctx context.Context, scope Scope, q ItemQuery) (Result[ItemSummary], error)
	// UpdateItem replaces editable content, preserving metadata, status, processing state and an omitted parser key.
	UpdateItem(ctx context.Context, scope Scope, id int64, spec ItemSpec) (*Item, error)
	// PatchMetadata 只校验本次修改的字段，未提交的值原样保留。空补丁直接返回当前知识。
	PatchMetadata(ctx context.Context, scope Scope, id int64, patch MetadataPatch) (*Item, error)
	// SetItemStatus 只接受 StatusEnabled 或 StatusDisabled，其他值返回 ErrInvalid。启停不改变处理状态。
	SetItemStatus(ctx context.Context, scope Scope, id int64, status string) (*Item, error)
	// SetItemProcessStatus 只接受 ProcessStatusPending 或 ProcessStatusFailed，其他值返回 ErrInvalid。
	// 只有 ReplaceChunks 能在替换分块的事务中将知识设为 ProcessStatusReady。
	SetItemProcessStatus(ctx context.Context, scope Scope, id int64, processStatus string) (*Item, error)
	// DeleteItem 软删除指定知识，保留对象引用供后续清理。
	DeleteItem(ctx context.Context, scope Scope, id int64) error
}

// Chunks 按知识管理当前分块。
type Chunks interface {
	// ReplaceChunks 在同一事务内替换全部分块和解析产物地址，标记为就绪并保留启停状态。
	// 分块不能为空，按输入顺序返回新 ID。artifacts 为 nil 或空映射时清空产物地址。
	ReplaceChunks(ctx context.Context, scope Scope, itemID int64, chunks []ChunkSpec, artifacts map[string]string) ([]Chunk, error)
	// SetChunkStatus 按分块 ID 单独启停，只接受 StatusEnabled 或 StatusDisabled，其他值返回 ErrInvalid。
	SetChunkStatus(ctx context.Context, scope Scope, id int64, status string) (*Chunk, error)
	// ListChunks 按序号预览全部现有分块，不受启停和处理状态限制。替换后需重新分页。
	ListChunks(ctx context.Context, scope Scope, itemID int64, page Page) (Result[Chunk], error)
	// GetChunks 按 ID 首次出现的顺序回读分块，要求知识库、知识、分块均已启用且知识已就绪。
	GetChunks(ctx context.Context, scope Scope, ids []int64) ([]Chunk, error)
}

// ChunkReader supports chunk previews without paging every item.
// Implementations return stored chunks regardless of item readiness or chunk status.
type ChunkReader interface {
	// GetChunk returns one stored chunk in the scope, including disabled chunks.
	// Deleted knowledge bases, deleted items and chunks outside the scope return ErrNotFound.
	GetChunk(ctx context.Context, scope Scope, id int64) (*Chunk, error)
	// QueryChunks returns stored chunks of one item in index order.
	// A positive ParentID selects direct children of that chunk; RootOnly selects chunks
	// without a parent. A negative ParentID or both together return ErrInvalid.
	// A missing item or parent returns ErrNotFound.
	QueryChunks(ctx context.Context, scope Scope, query ChunkQuery) (Result[Chunk], error)
}

// Cleaner supports asynchronous reclamation after soft deletion.
type Cleaner interface {
	// PurgeDeleted calls release for one deleted item or, for itemID zero, each
	// item of a deleted knowledge base. Live and missing targets are skipped.
	// Only purge an item and its chunks after release succeeds. The callback
	// must tolerate retries and concurrent deliveries.
	PurgeDeleted(ctx context.Context, scope Scope, itemID int64, release func(context.Context, Item, []Chunk) error) error
}

// ChunkSearcher searches visible chunks except context-only parents.
// Blank text and nonpositive limits return ErrInvalid.
type ChunkSearcher interface {
	// SearchChunks returns up to limit hits by descending score, then ascending chunk ID.
	SearchChunks(ctx context.Context, scope Scope, text string, limit int) ([]ChunkHit, error)
}

// Scope 限定单次操作所属的租户和知识库。租户 ID 的取值和授权由宿主决定。
type Scope struct {
	// TenantID 由宿主从已认证的身份中取得，查询条件不能修改。
	TenantID int64 `json:"tenant_id" desc:"租户ID"`
	// KnowledgeID 必须属于指定租户。
	KnowledgeID int64 `json:"knowledge_id" desc:"知识库ID"`
}

// IDGenerator 为知识库、知识和分块生成唯一的正整数主键。宿主提供的函数必须支持并发调用，返回错误时中止写入。
type IDGenerator func(context.Context) (int64, error)

const (
	// StatusEnabled 表示知识库、知识或分块已启用。
	StatusEnabled = "enabled"
	// StatusDisabled 表示知识库、知识或分块已停用。
	StatusDisabled = "disabled"
)

var (
	// ErrInvalid 表示参数或字段值不合法。
	ErrInvalid = errors.New("invalid knowledge store input")
	// ErrNotFound 表示记录不存在或不在当前访问范围内。
	ErrNotFound = errors.New("knowledge record not found")
	// ErrConflict 表示唯一键冲突、分块替换后游标失效或当前状态不允许该操作。
	ErrConflict = errors.New("knowledge store conflict")
	// ErrUnsupported 表示后端不支持请求的查询操作。
	ErrUnsupported = errors.New("unsupported knowledge store operation")
)

// Page 描述一次游标分页请求。
type Page struct {
	// Limit 为 0 时每页返回 50 条，业务上限由调用方决定。
	Limit int `json:"limit" desc:"每页记录数"`
	// Cursor 首页留空，翻页传上次的 NextCursor。调用方变更范围、筛选或排序时须清空游标。
	Cursor string `json:"cursor" desc:"分页游标"`
	// WithTotal 开启后统计应用游标之前的全部匹配记录。
	WithTotal bool `json:"with_total" desc:"是否统计匹配总数"`
}

// Result 保存一页有序记录和可选的总数。
type Result[T any] struct {
	Rows []T `json:"rows" desc:"当前页记录"`
	// NextCursor 最后一页返回空字符串。
	NextCursor string `json:"next_cursor" desc:"下一页游标"`
	// Total 未请求统计时为 nil。
	Total *int64 `json:"total" desc:"符合条件的记录总数"`
}
