// Package agent provides internal helpers for working with agent invocations.
package agent

import (
	publicagent "github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/model"
)

// ResolveInvokeAgentStream resolves the effective stream setting for an agent invocation.
func ResolveInvokeAgentStream(invocation *publicagent.Invocation, genCfg *model.GenerationConfig) bool {
	if invocation != nil && invocation.RunOptions.Stream != nil {
		return *invocation.RunOptions.Stream
	}
	if genCfg != nil {
		return genCfg.Stream
	}
	return false
}
