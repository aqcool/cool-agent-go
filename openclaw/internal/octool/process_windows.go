//go:build windows

package octool

import "os/exec"

func prepareCommandProcess(cmd *exec.Cmd) {}

func terminateCommandProcess(cmd *exec.Cmd) error {
	return forceKillCommandProcess(cmd)
}

func forceKillCommandProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

func cleanupCommandProcessGroup(cmd *exec.Cmd) error {
	return nil
}
