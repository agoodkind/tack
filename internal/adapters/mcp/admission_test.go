package mcp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	mcpadapter "goodkind.io/tack/internal/adapters/mcp"
	"goodkind.io/tack/internal/audit"
)

func TestMetadataOnlyAdmissionPrecedesHTTPRead(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{name: "stored", err: nil, status: http.StatusNotFound},
		{
			name:   "write fails",
			err:    errors.New("outbox unavailable"),
			status: http.StatusServiceUnavailable,
		},
	} {
		t.Run(
			test.name,
			func(t *testing.T) {
				outbox := &admissionSink{events: nil, err: test.err}
				recorder := mcpadapter.NewRequestRecorder(audit.NewAdmissionOutbox(outbox))
				request := httptest.NewRequest(http.MethodGet, "/private-customer-name", nil)
				response := httptest.NewRecorder()
				recorder.UnknownRoute().ServeHTTP(response, request)
				if response.Code != test.status {
					t.Fatalf("response status = %d, want %d", response.Code, test.status)
				}

				if len(outbox.events) != 1 {
					t.Fatalf("received %d attempts, want one", len(outbox.events))
				}

				event := outbox.events[0]
				if event.Context.RequestPath != "" || event.Context.Phase != audit.PhaseAttempt ||
					event.Outcome != audit.OutcomeAttempted || event.Context.Target == nil ||
					event.Context.Target.URI != "/" || event.OccurredAt.IsZero() {
					t.Fatalf("unexpected access event: %+v", event)
				}
			},
		)
	}
}

type admissionSink struct {
	events []audit.Event
	err    error
}

func (sink *admissionSink) WriteOutboxBatch(_ context.Context, events []audit.Event) error {
	sink.events = append(sink.events, events...)

	return sink.err
}
