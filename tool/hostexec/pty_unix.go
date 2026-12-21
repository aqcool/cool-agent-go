//go:build !windows

package hostexec

import (
	"errors"
	"os"
	"os/exec"

	"github.com/creack/pty"
)

func startPTY(cmd *exec.Cmd) (*os.File, func() error, error) {
	if cmd == nil {
		return nil, nil, errors.New("nil command")
	}

	preparePTYCommand(cmd)
	master, err := pty.Start(cmd)
	if err != nil {
		return nil, nil, err
	}
	return master, master.Close, nil
}
