package barrier

import (
	"testing"

	"github.com/aqcool/cool-agent-go/agent"
	"github.com/stretchr/testify/require"
)

func TestEnableAndClone(t *testing.T) {
	inv := agent.NewInvocation()
	require.False(t, Enabled(inv))

	Enable(inv)
	require.True(t, Enabled(inv))

	clone := inv.Clone()
	require.True(t, Enabled(clone))
}

func TestEnableNilInvocation(t *testing.T) {
	Enable(nil)
	require.False(t, Enabled(nil))
}
