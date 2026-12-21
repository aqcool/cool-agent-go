//go:build !linux && !windows

package hostexec

import "syscall"

func applyParentDeathSignal(
	_ *syscall.SysProcAttr,
) {
}
