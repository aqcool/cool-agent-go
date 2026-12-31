// Package graph defines graph-native knowledge data and query models.
// graph 包定义图知识库的数据和查询模型。
package graph

// Node represents a graph node.
// Node 表示一个图节点。
type Node struct {
	ID       string         `json:"id" desc:"节点唯一标识"`
	Name     string         `json:"name,omitempty" desc:"节点名称"`
	Content  string         `json:"content,omitempty" desc:"节点关联的文本内容"`
	Metadata map[string]any `json:"metadata,omitempty" desc:"节点附加元数据"`
}

// Edge represents a directed graph edge.
// ID is optional (omitempty): edges are uniquely identified by the
// (FromID, ToID, Type) tuple in the graph store, so a separate ID is not
// required for MERGE operations. When present it is stored as an edge property.
// Edge 表示一条有向边。图存储以起点 ID、终点 ID 和边类型唯一识别边，因此 MERGE 操作不要求额外的边 ID；若提供，ID 将作为边的属性保存。
type Edge struct {
	ID       string         `json:"id,omitempty" desc:"可选的边标识"`
	FromID   string         `json:"from_id" desc:"有向边的起点节点 ID"`
	ToID     string         `json:"to_id" desc:"有向边的终点节点 ID"`
	Type     string         `json:"type" desc:"边的类型"`
	Metadata map[string]any `json:"metadata,omitempty" desc:"边的附加元数据"`
}

// Data contains graph nodes and edges.
// Data 包含图节点和边。
type Data struct {
	Nodes []*Node `json:"nodes" desc:"图中的节点列表"`
	Edges []*Edge `json:"edges" desc:"图中的边列表"`
}

// Relation is a directed assertion extracted from a single source chunk.
type Relation struct {
	Subject   string `json:"subject"`
	Predicate string `json:"predicate"`
	Object    string `json:"object"`
}
