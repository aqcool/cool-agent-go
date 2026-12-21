//go:build linux

package hostexec

import (
	"os/exec"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApplyParentDeathSignal(t *testing.T) {
	applyParentDeathSignal(nil)

	attr := &syscall.SysProcAttr{}
	applyParentDeathSignal(attr)
	require.Equal(t, syscall.SIGTERM, attr.Pdeathsig)
}

func TestPrepareCommandsParentDeathSignal(t *testing.T) {
	pipeCmd := &exec.Cmd{}
	preparePipeCommand(pipeCmd, keepStdin)
	require.NotNil(t, pipeCmd.SysProcAttr)
	require.Equal(t, syscall.SIGTERM, pipeCmd.SysProcAttr.Pdeathsig)

	ptyCmd := &exec.Cmd{}
	preparePTYCommand(ptyCmd)
	require.NotNil(t, ptyCmd.SysProcAttr)
	require.Equal(t, syscall.SIGTERM, ptyCmd.SysProcAttr.Pdeathsig)
}
