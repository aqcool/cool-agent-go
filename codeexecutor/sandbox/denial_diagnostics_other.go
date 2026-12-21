//go:build !darwin

package sandbox

import (
	"context"
	"time"
)

func (r *Runtime) initDenialDiagnosticsState() {}

func (r *Runtime) setDenialFilter(filter DenialFilter) {
	_ = r
	_ = filter
}

func (r *Runtime) diagnosticsCapabilityForPlatform() DiagnosticsCapability {
	return DiagnosticsCapability{}
}

func (r *Runtime) newSandboxDenialRun(
	profile PermissionProfile,
) sandboxDenialRun {
	_ = r
	_ = profile
	return sandboxDenialRun{}
}

func (r *Runtime) ensureDenialMonitor(ctx context.Context) error {
	_ = r
	_ = ctx
	return nil
}

func (r *Runtime) collectSandboxDenials(
	ctx context.Context,
	run sandboxDenialRun,
	cmd string,
	settleTimeout time.Duration,
) ([]Denial, bool) {
	_ = r
	_ = ctx
	_ = run
	_ = cmd
	_ = settleTimeout
	return nil, false
}

func (r *Runtime) sandboxDenialRunForCollecting(
	profile PermissionProfile,
) sandboxDenialRun {
	_ = r
	_ = profile
	return sandboxDenialRun{}
}

func (r *Runtime) sandboxDenialCollectingReady() bool {
	return false
}

func (r *Runtime) closeDenialDiagnostics() error {
	return nil
}
