package graph

// Direction describes graph traversal direction.
// Direction 表示图遍历的方向。
type Direction string

const (
	// DirectionOut traverses outgoing edges.
	// 沿出边遍历。
	DirectionOut Direction = "out"
	// DirectionIn traverses incoming edges.
	// 沿入边遍历。
	DirectionIn Direction = "in"
	// DirectionBoth traverses both incoming and outgoing edges.
	// 同时沿入边和出边遍历。
	DirectionBoth Direction = "both"
)

// TraverseQuery describes a graph traversal from one or more start nodes.
// TraverseQuery 描述从一个或多个起点出发的图遍历。
type TraverseQuery struct {
	StartIDs  []string  `json:"start_ids" desc:"起点节点 ID 列表"`
	Direction Direction `json:"direction,omitempty" desc:"遍历方向"`
	EdgeTypes []string  `json:"edge_types,omitempty" desc:"允许遍历的边类型"`
	MaxDepth  int       `json:"max_depth,omitempty" desc:"最大遍历深度"`
	MaxNodes  int       `json:"max_nodes,omitempty" desc:"最多返回的节点数"`
}

// TraverseResult is the result of a graph traversal.
// TraverseResult 表示图遍历结果。
type TraverseResult struct {
	Nodes     []*Node `json:"nodes" desc:"结果中的节点"`
	Edges     []*Edge `json:"edges" desc:"结果中的边"`
	Truncated bool    `json:"truncated,omitempty" desc:"结果是否被截断"`
	Message   string  `json:"message,omitempty" desc:"结果附带的说明"`
}

// PathQuery describes a path search between two graph nodes.
// PathQuery 描述两个节点之间的路径查询。
type PathQuery struct {
	FromID    string    `json:"from_id" desc:"路径起点节点 ID"`
	ToID      string    `json:"to_id" desc:"路径终点节点 ID"`
	Direction Direction `json:"direction,omitempty" desc:"遍历方向"`
	EdgeTypes []string  `json:"edge_types,omitempty" desc:"允许遍历的边类型"`
	MaxDepth  int       `json:"max_depth,omitempty" desc:"最大遍历深度"`
	MaxPaths  int       `json:"max_paths,omitempty" desc:"最多返回的路径数"`
}

// PathResult is the result of a path search.
// PathResult 表示路径查询结果。
type PathResult struct {
	Paths     []*Path `json:"paths" desc:"找到的路径"`
	Truncated bool    `json:"truncated,omitempty" desc:"结果是否被截断"`
	Message   string  `json:"message,omitempty" desc:"结果附带的说明"`
}

// Path represents a graph path.
// Path 表示图中的一条路径。
type Path struct {
	Nodes []*Node `json:"nodes" desc:"结果中的节点"`
	Edges []*Edge `json:"edges" desc:"结果中的边"`
}
