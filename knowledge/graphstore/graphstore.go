// Package graphstore defines storage interfaces for graph-enabled knowledge.
// graphstore 包定义图知识库的存储接口。
package graphstore

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/graph"
)

// EvidencePruner removes source nodes and then unsupported relations and entities.
// IDs must belong to the graph's authorized scope. PruneEvidence returns only
// relation and entity IDs safe to drop from the seed index, including those
// already removed by a previous attempt.
type EvidencePruner interface {
	PruneEvidence(ctx context.Context, sources, relations, entities []string) ([]string, error)
}

// Store defines graph storage operations.
// Store 定义图数据存储操作。
type Store interface {
	// AddNodes inserts or updates graph nodes.
	// AddNodes 插入或更新图节点。
	AddNodes(ctx context.Context, nodes []*graph.Node) error

	// AddEdges inserts or updates graph edges.
	// AddEdges 插入或更新图的边。
	AddEdges(ctx context.Context, edges []*graph.Edge) error

	// Traverse runs graph traversal from one or more start nodes.
	// Traverse 从一个或多个起点遍历图。
	Traverse(ctx context.Context, query *graph.TraverseQuery) (*graph.TraverseResult, error)

	// FindPaths finds paths between two graph nodes.
	// FindPaths 查找两个图节点之间的路径。
	FindPaths(ctx context.Context, query *graph.PathQuery) (*graph.PathResult, error)

	// Close releases any resources held by the store (e.g. database connections).
	// Implementations that hold no resources may return nil.
	// Close 释放存储持有的资源，例如数据库连接。不持有资源的实现可以返回 nil。
	Close() error
}
