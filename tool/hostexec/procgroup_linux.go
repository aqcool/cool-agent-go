//go:build linux

package hostexec

import "syscall"

func applyParentDeathSignal(
	attr *syscall.SysProcAttr,
) {
	if attr == nil {
		return
	}
	attr.Pdeathsig = syscall.SIGTERM
}
