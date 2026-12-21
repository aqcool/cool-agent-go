package function

import (
	"testing"

	"github.com/aqcool/cool-agent-go/tool"
	"github.com/stretchr/testify/require"
)

func TestNormalizeJSONArgs_NilSchemaLeavesEmptyArgs(t *testing.T) {
	require.Nil(t, normalizeJSONArgs(nil, nil))
	require.Empty(t, normalizeJSONArgs([]byte{}, nil))
}

func TestSchemaAcceptsEmptyObject(t *testing.T) {
	require.False(t, schemaAcceptsEmptyObject(nil))
	require.True(t, schemaAcceptsEmptyObject(&tool.Schema{}))
	require.False(t, schemaAcceptsEmptyObject(&tool.Schema{
		Required: []string{"name"},
	}))
}
