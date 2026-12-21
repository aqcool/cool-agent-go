package processor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/agent"
)

func TestCodeExecutorForInvocation_NilInvocation(t *testing.T) {
	require.Nil(t, codeExecutorForInvocation(nil))
}

func TestCodeExecutorForInvocation_NoAgentExecutor(t *testing.T) {
	require.Nil(t, codeExecutorForInvocation(&agent.Invocation{}))
}
