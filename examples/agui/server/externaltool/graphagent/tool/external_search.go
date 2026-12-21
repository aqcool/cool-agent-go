package tool

import (
	"context"
	"errors"

	agenttool "github.com/aqcool/cool-agent-go/tool"
	"github.com/aqcool/cool-agent-go/tool/function"
)

// ExternalSearchName is the caller-executed external search tool name.
const ExternalSearchName = "external_search"

func newExternalSearchTool() agenttool.Tool {
	return function.NewFunctionTool(
		externalSearchNotImplemented,
		function.WithName(ExternalSearchName),
		function.WithDescription("Search an external system for information."),
	)
}

func externalSearchNotImplemented(context.Context, externalSearchArgs) (externalSearchResult, error) {
	return externalSearchResult{}, errors.New("external_search is executed by the caller")
}

type externalSearchArgs struct {
	Query string `json:"query" description:"The search query."`
}

type externalSearchResult struct {
	Result string `json:"result" description:"The tool result content."`
}
