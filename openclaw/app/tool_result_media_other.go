//go:build !linux && !darwin

package app

import "os"

const sandboxMediaOpenFlags = os.O_RDONLY

// Leave absolute links disabled on platforms without a sandbox backend.
func sandboxMediaLink(*os.Root, string) string {
	return ""
}
