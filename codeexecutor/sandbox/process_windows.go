//go:build windows

package sandbox

import "os/exec"

func setupProcess(cmd *exec.Cmd) {}

func killProcessGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

func cleanupProcessTree(*exec.Cmd) {}
