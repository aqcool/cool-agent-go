// Package sandbox provides an OS-level sandbox code executor. Runtime supports
// both buffered RunProgram calls and full-duplex StartProcess calls; both use
// the same workspace, permission, environment, and native-backend enforcement.
package sandbox
