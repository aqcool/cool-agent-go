//go:build !darwin

package sandbox

import (
	"context"
	"testing"
	"time"
)

func TestNonDarwinDenialDiagnosticsStubs(t *testing.T) {
	rt := NewRuntime(WithWorkspaceRoot(t.TempDir()))
	if err := rt.ensureDenialMonitor(context.Background()); err != nil {
		t.Fatalf("ensureDenialMonitor: %v", err)
	}
	caps := rt.DiagnosticsCapability()
	if caps != (DiagnosticsCapability{}) {
		t.Fatalf("diagnosticsCapabilityForPlatform = %#v, want zero value", caps)
	}
	run := rt.newSandboxDenialRun(WorkspaceWriteProfile())
	if run != (sandboxDenialRun{}) {
		t.Fatalf("newSandboxDenialRun = %#v, want zero value", run)
	}
	if got := rt.sandboxDenialRunForCollecting(WorkspaceWriteProfile()); got != (sandboxDenialRun{}) {
		t.Fatalf("sandboxDenialRunForCollecting = %#v, want zero value", got)
	}
	if rt.sandboxDenialCollectingReady() {
		t.Fatalf("sandboxDenialCollectingReady = true, want false")
	}
	denials, truncated := rt.collectSandboxDenials(
		context.Background(), sandboxDenialRun{runTag: "tag"}, "/bin/cat", time.Millisecond,
	)
	if denials != nil || truncated {
		t.Fatalf("collectSandboxDenials = (%#v, %v), want nil/false", denials, truncated)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	rt.setDenialFilter(DenialFilter{
		Ignore: []DenialIgnoreRule{{
			Operations: []string{"file-read-data"},
		}},
	})
}
