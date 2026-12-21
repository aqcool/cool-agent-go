package tool

import agenttool "github.com/aqcool/cool-agent-go/tool"

// NewInternalTools returns the tools executed by the graph.
func NewInternalTools() map[string]agenttool.Tool {
	return map[string]agenttool.Tool{
		InternalLookupName:  newInternalLookupTool(),
		InternalProfileName: newInternalProfileTool(),
	}
}

// NewExternalTools returns the tool declarations executed by the caller.
func NewExternalTools() map[string]agenttool.Tool {
	return map[string]agenttool.Tool{
		ExternalSearchName:   newExternalSearchTool(),
		ExternalApprovalName: newExternalApprovalTool(),
	}
}
