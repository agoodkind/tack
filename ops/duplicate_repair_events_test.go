package ops

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/response"
	"goodkind.io/tack/testenv"
)

// TestLiveReferenceRepairEventsExcludeReconstructionMetadata checks that live repair events
// do not include reconstruction markers, historical times, or evidence citations.
func TestLiveReferenceRepairEventsExcludeReconstructionMetadata(t *testing.T) {
	pool, outbox, orgID := repairAuditOutbox(t)
	err := recordReferenceRepair(
		context.Background(),
		outbox,
		repairAuditTestPrincipal(),
		repairAuditTestReport(orgID),
		time.Date(2026, time.August, 16, 21, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("record repair: %v", err)
	}

	for _, event := range repairAuditRecordedEvents(t, pool, orgID) {
		var fields map[string]json.RawMessage
		if unmarshalErr := json.Unmarshal(event.Extra, &fields); unmarshalErr != nil {
			t.Fatalf("decode extra: %v", unmarshalErr)
		}

		for _, absent := range []string{"reconstruction", "historical_time", "evidence"} {
			if _, present := fields[absent]; present {
				t.Fatalf(
					"%s includes reconstruction field %q on a live repair event",
					event.Verb,
					absent,
				)
			}
		}
	}
}

// TestReferenceRepairDeduplicatesRepeatedChangeRecords checks that repeated recording
// of the same changes preserves one row per change, with the first run's identity.
func TestReferenceRepairDeduplicatesRepeatedChangeRecords(t *testing.T) {
	pool, outbox, orgID := repairAuditOutbox(t)
	principal := repairAuditTestPrincipal()
	first := time.Date(2026, time.August, 16, 21, 0, 0, 0, time.UTC)
	second := first.Add(time.Hour)

	firstContext, secondContext := testenv.CommandContext(t), testenv.CommandContext(t)
	if err := recordReferenceRepair(
		firstContext,
		outbox,
		principal,
		repairAuditTestReport(orgID),
		first,
	); err != nil {
		t.Fatalf("first run: %v", err)
	}

	if err := recordReferenceRepair(
		secondContext,
		outbox,
		principal,
		repairAuditTestReport(orgID),
		second,
	); err != nil {
		t.Fatalf("second run: %v", err)
	}

	events := repairAuditRecordedEvents(t, pool, orgID)
	if len(events) != 3 {
		t.Fatalf("events = %d after two runs, want 3", len(events))
	}

	firstRun, secondRun := response.FromContext(firstContext), response.FromContext(secondContext)
	if firstRun.RequestID == secondRun.RequestID || firstRun.TraceID == secondRun.TraceID {
		t.Fatalf(
			"the two runs share request ID %s or trace ID %s, want different IDs",
			firstRun.RequestID,
			firstRun.TraceID,
		)
	}

	for _, event := range events {
		if event.Context.RequestID != firstRun.RequestID ||
			event.Context.TraceID != firstRun.TraceID {
			t.Fatalf(
				"%s request ID %q and trace ID %q, want the first run's request ID %s and trace ID %s",
				event.Verb,
				event.Context.RequestID,
				event.Context.TraceID,
				firstRun.RequestID,
				firstRun.TraceID,
			)
		}
	}
}

// TestReferenceRepairRequiresIdempotentOutbox checks refusal of a writer
// that would append duplicate events on repeated runs.
func TestReferenceRepairRequiresIdempotentOutbox(t *testing.T) {
	err := recordReferenceRepair(
		context.Background(),
		appendOnlyRepairOutbox{},
		repairAuditTestPrincipal(),
		repairAuditTestReport(uuid.Must(uuid.NewV7())),
		time.Date(2026, time.August, 16, 21, 0, 0, 0, time.UTC),
	)
	if err == nil {
		t.Fatal("recorded through an outbox that cannot write idempotently")
	}
}

// appendOnlyRepairOutbox writes events without an idempotent write method.
type appendOnlyRepairOutbox struct{}

func (appendOnlyRepairOutbox) WriteOutbox(context.Context, audit.Event) error { return nil }
