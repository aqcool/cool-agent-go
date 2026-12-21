//go:build windows

package sandbox

func isProcessDoneError(error) bool { return false }
