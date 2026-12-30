package audit

import (
	"testing"
)

func TestCanonicalizeCorrelationKeepsRequestIDInContext(t *testing.T) {
	ev := Event{
		Actor:   Actor{RequestID: "req-from-actor"},
		Context: EventContext{},
	}

	canonicalizeCorrelation(&ev)

	if ev.Context.RequestID != "req-from-actor" {
		t.Fatalf("context request_id = %q", ev.Context.RequestID)
	}

	if hasPII(ev.Actor) {
		t.Fatalf("actor request_id should not create audit.pii payload")
	}
}
