package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/response"
)

// RequireCommandCorrelation requires each event to store the request ID and
// trace ID from the _meta object of the JSON command output.
//
// Both the actor and the event context must record the request ID.
//
//   - An actor with request ID "a" fails the check for request "b".
func RequireCommandCorrelation(t *testing.T, output string, events []audit.Event) {
	t.Helper()
	requestID, traceID := CommandCorrelation(t, output)
	if len(events) == 0 {
		t.Fatalf("command with request ID %s does not have any audit events", requestID)
	}

	for _, event := range events {
		if event.Actor.RequestID != requestID || event.Context.RequestID != requestID ||
			event.Context.TraceID != traceID {
			t.Fatalf(
				"event %s %s request IDs %q and %q and trace ID %q, want request ID %s and trace ID %s",
				event.EventID,
				event.Verb,
				event.Actor.RequestID,
				event.Context.RequestID,
				event.Context.TraceID,
				requestID,
				traceID,
			)
		}
	}
}

// CommandCorrelation returns the request ID and trace ID from the _meta object
// of the JSON command output.
//
// The test fails if either ID is empty.
//
//   - A command can report request ID "q1" and trace ID "t1".
func CommandCorrelation(t *testing.T, output string) (string, string) {
	t.Helper()
	var document response.JSONDocument
	if err := json.NewDecoder(strings.NewReader(output)).Decode(&document); err != nil {
		t.Fatalf("decode the JSON command output: %v\n%s", err, output)
	}

	if document.Meta.RequestID == "" || document.Meta.TraceID == "" {
		t.Fatalf("command _meta = %+v, want a request ID and a trace ID\n%s", document.Meta, output)
	}

	return document.Meta.RequestID, document.Meta.TraceID
}
