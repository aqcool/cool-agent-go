//go:build windows

package acp

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func processExitCheckSupported() bool {
	return false
}

func processHasExited(*os.Process) bool {
	return false
}

func TestProcessExitCheckUnsupported(t *testing.T) {
	require.False(t, processExitCheckSupported())
}
