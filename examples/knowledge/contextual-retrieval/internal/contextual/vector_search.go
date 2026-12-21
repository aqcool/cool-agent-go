package contextual

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

type vectorOnlyKnowledge struct {
	knowledge.Knowledge
}

// VectorOnly returns a Knowledge wrapper that uses dense vector search without
// mutating the caller's request.
func VectorOnly(inner knowledge.Knowledge) knowledge.Knowledge {
	return vectorOnlyKnowledge{Knowledge: inner}
}

func (k vectorOnlyKnowledge) Search(
	ctx context.Context,
	request *knowledge.SearchRequest,
) (*knowledge.SearchResult, error) {
	if request == nil {
		return k.Knowledge.Search(ctx, nil)
	}
	requestCopy := *request
	requestCopy.SearchMode = vectorstore.SearchModeVector
	return k.Knowledge.Search(ctx, &requestCopy)
}
