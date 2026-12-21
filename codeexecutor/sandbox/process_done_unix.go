//go:build !windows

package sandbox

import (
	"errors"
	"syscall"
)

func isProcessDoneError(err error) bool {
	return errors.Is(err, syscall.ESRCH)
}
