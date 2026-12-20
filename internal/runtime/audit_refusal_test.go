package runtime

import (
	"context"
	"testing"

	"goodkind.io/tack/internal/audit"
)

// TestBuildAuditRuntimeRefusesMissingOutbox checks that startup rejects
// a nil FoundationDB outbox appender instead of serving unaudited requests.
func TestBuildAuditRuntimeRefusesMissingOutbox(t *testing.T) {
	t.Parallel()

	runtimeDeps, err := buildAuditRuntime(context.Background(), nil)
	if err == nil {
		t.Fatal("startup must reject a missing FoundationDB outbox")
	}

	if runtimeDeps.Recorder != nil {
		t.Fatalf("recorder = %T, want nil", runtimeDeps.Recorder)
	}
}

// TestUnwiredRecorderRefusesInsteadOfDiscarding checks that a boundary without
// an installed recorder returns an error instead of discarding evidence.
func TestUnwiredRecorderRefusesInsteadOfDiscarding(t *testing.T) {
	t.Parallel()

	err := audit.UnwiredRecorder{}.Record(context.Background(), audit.Event{Verb: "node.read"})
	if err == nil {
		t.Fatal("an uninstalled sink must refuse, not silently discard")
	}
}
