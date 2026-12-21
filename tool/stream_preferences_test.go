package tool

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeInnerTextMode(t *testing.T) {
	require.Equal(
		t,
		InnerTextModeInclude,
		NormalizeInnerTextMode(InnerTextModeDefault),
	)
	require.Equal(
		t,
		InnerTextModeInclude,
		NormalizeInnerTextMode(InnerTextModeInclude),
	)
	require.Equal(
		t,
		InnerTextModeExclude,
		NormalizeInnerTextMode(InnerTextModeExclude),
	)
	require.Equal(
		t,
		InnerTextModeInclude,
		NormalizeInnerTextMode(InnerTextMode("unexpected")),
	)
}
