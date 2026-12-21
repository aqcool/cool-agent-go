package knowledge

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/graph"
)

// GraphKnowledge is a knowledge base with graph-native query capabilities.
type GraphKnowledge interface {
	Knowledge
	Traverse(ctx context.Context, query *graph.TraverseQuery) (*graph.TraverseResult, error)
	FindPaths(ctx context.Context, query *graph.PathQuery) (*graph.PathResult, error)
}
