package ops

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestFailedRepairRecordsWhatItAppliedBeforeFailing checks audit recording
// after a partial failure (TACK-452). Each rename commits separately in FDB.
// A rerun cannot recover renamed nodes from the duplicate plan.
func TestFailedRepairRecordsWhatItAppliedBeforeFailing(t *testing.T) {
	pool, outbox, orgID := repairAuditOutbox(t)
	report := partialRepairReport(orgID)
	runErr := errors.New("write renumbered node: transaction too old")

	returned := repairRecordOutcome(
		context.Background(),
		report,
		runErr,
		true,
		func(recordCtx context.Context) error {
			return recordReferenceRepair(
				recordCtx,
				outbox,
				repairAuditTestPrincipal(),
				report,
				time.Date(2026, time.August, 31, 1, 0, 0, 0, time.UTC),
			)
		},
	)

	if returned == nil || !errors.Is(returned, runErr) {
		t.Fatalf("returned = %v, want the run's own failure for operator action", returned)
	}

	events := repairAuditRecordedEvents(t, pool, orgID)
	if len(events) != 1 {
		t.Fatalf(
			"recorded events = %d, want the one rename committed before the failure",
			len(events),
		)
	}

	rename := repairAuditExtra(t, events[0])
	if rename.From != "APP-10" || rename.To != "APP-18" {
		t.Fatalf("recorded rename = %s to %s, want APP-10 to APP-18", rename.From, rename.To)
	}
}

// TestRepairDryRunSkipsMutationRecordsAfterFailure checks that a failed dry run does not write
// mutation events for changes it did not apply.
func TestRepairDryRunSkipsMutationRecordsAfterFailure(t *testing.T) {
	pool, outbox, orgID := repairAuditOutbox(t)
	report := partialRepairReport(orgID)

	returned := repairRecordOutcome(
		context.Background(),
		report,
		errors.New("list nodes: unavailable"),
		false,
		func(recordCtx context.Context) error {
			return recordReferenceRepair(
				recordCtx,
				outbox,
				repairAuditTestPrincipal(),
				report,
				time.Date(2026, time.August, 31, 1, 0, 0, 0, time.UTC),
			)
		},
	)
	if returned == nil {
		t.Fatal("a failed dry run must still return its error")
	}

	if events := repairAuditRecordedEvents(t, pool, orgID); len(events) != 0 {
		t.Fatalf("recorded events = %d, want zero after a dry run", len(events))
	}
}

// TestRepairRecordOutcomePreservesExecutionAndRecordingErrors requires the result to preserve both the
// run failure and the recording failure. Operators need the run failure to
// diagnose execution and the recording failure to identify unrecorded changes.
func TestRepairRecordOutcomePreservesExecutionAndRecordingErrors(t *testing.T) {
	runErr := errors.New("allocate replacement value: transaction too old")
	recordErr := errors.New("outbox unavailable")

	returned := repairRecordOutcome(
		context.Background(),
		partialRepairReport(uuid.Nil),
		runErr,
		true,
		func(context.Context) error {
			return recordErr
		},
	)

	if !errors.Is(returned, runErr) {
		t.Fatalf("returned = %v, want the run failure preserved", returned)
	}

	if !errors.Is(returned, recordErr) {
		t.Fatalf(
			"returned = %v, want the recording failure preserved: unrecorded changes exist in the store",
			returned,
		)
	}
}

// TestRepairRecordingIgnoresCommandCancellation checks that mandatory audit writes use
// a context independent of command cancellation after an interruption or timeout.
func TestRepairRecordingIgnoresCommandCancellation(t *testing.T) {
	pool, outbox, orgID := repairAuditOutbox(t)
	report := partialRepairReport(orgID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	returned := repairRecordOutcome(
		ctx,
		report,
		context.Canceled,
		true,
		func(recordCtx context.Context) error {
			if recordCtx.Err() != nil {
				return recordCtx.Err()
			}

			return recordReferenceRepair(
				recordCtx,
				outbox,
				repairAuditTestPrincipal(),
				report,
				time.Date(2026, time.August, 31, 1, 0, 0, 0, time.UTC),
			)
		},
	)

	if !errors.Is(returned, context.Canceled) {
		t.Fatalf("returned = %v, want the run's cancellation", returned)
	}

	if events := repairAuditRecordedEvents(t, pool, orgID); len(events) != 1 {
		t.Fatalf(
			"recorded events = %d, want the applied rename recorded despite the canceled run",
			len(events),
		)
	}
}

// TestRepairRecordingErrorPreventsSuccess checks that a recording failure
// prevents reporting success even after the repair succeeds.
func TestRepairRecordingErrorPreventsSuccess(t *testing.T) {
	recordErr := errors.New("outbox unavailable")

	returned := repairRecordOutcome(
		context.Background(),
		partialRepairReport(uuid.Nil),
		nil,
		true,
		func(context.Context) error {
			return recordErr
		},
	)

	if !errors.Is(returned, recordErr) {
		t.Fatalf("returned = %v, want the recording failure", returned)
	}
}
