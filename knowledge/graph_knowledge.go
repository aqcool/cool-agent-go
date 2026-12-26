package knowledge

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/graph"
)

// GraphKnowledge is a knowledge base with graph-native query capabilities.
// GraphKnowledge 表示支持图原生查询的知识库。
type GraphKnowledge interface {
	Knowledge
	Traverse(ctx context.Context, query *graph.TraverseQuery) (*graph.TraverseResult, error)
	FindPaths(ctx context.Context, query *graph.PathQuery) (*graph.PathResult, error)
}
