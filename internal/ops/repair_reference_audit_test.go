package ops

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/response"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	auditadapter "goodkind.io/tack/internal/audit"
	"goodkind.io/tack/testenv"
	"goodkind.io/tack/testenv/opsoutbox"
)

// repairAuditOutbox opens the TiDB outbox and returns a fresh org id.
// Cleanup deletes that org's outbox rows.
func repairAuditOutbox(t *testing.T) (*sql.DB, *auditadapter.TiDBOutbox, uuid.UUID) {
	t.Helper()
	pool := tidbtest.Engine.TiDBPool(t, tidbtest.Engine.TiDB(t))
	outbox := auditadapter.NewTiDBOutbox(pool)
	orgID := uuid.Must(uuid.NewV7())
	t.Cleanup(func() {
		_, err := pool.ExecContext(
			context.Background(),
			`DELETE FROM audit.pending_events WHERE JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.context.org_id')) = ?`,
			orgID.String(),
		)
		if err != nil {
			t.Errorf("delete outbox rows for org %s during cleanup: %v", orgID, err)
		}
	})

	return pool, outbox, orgID
}

// repairAuditRecordedEvents returns the outbox events that belong to orgID.
func repairAuditRecordedEvents(
	t *testing.T,
	pool *sql.DB,
	orgID uuid.UUID,
) []audit.Event {
	t.Helper()

	return opsoutbox.Events(
		t,
		pool,
		opsoutbox.Filter{
			Path:  []string{"context", "org_id"},
			Value: orgID.String(),
		},
	)
}

func repairAuditTestReport(orgID uuid.UUID) RepairReferenceReport {
	nodeID := uuid.MustParse("019dc5ed-eac1-7ab4-b86b-cebc6ce06de8")

	return RepairReferenceReport{
		Renumbered: []ReferenceRename{
			{OrgID: orgID, NodeID: nodeID, From: "APP-10", To: "APP-18"},
		},
		Counters: []ReferenceCounterSeed{
			{OrgID: orgID, Key: "APP-", Value: 17},
		},
		Keys: []ReferenceKeyWrite{
			{
				OrgID:        orgID,
				NodeID:       nodeID,
				NodeType:     "issue",
				TemplateName: "reference",
				Encoded:      "APP-18",
			},
		},
	}
}

func repairAuditTestPrincipal() audit.OperatorPrincipal {
	return audit.OperatorPrincipal{
		ID:    uuid.MustParse("019ff315-bc5d-7a56-b12a-1a35f280c4dd"),
		Email: "operator@example.com",
		Name:  "Operator User",
	}
}

func repairAuditExtra(t *testing.T, event audit.Event) referenceRepairExtra {
	t.Helper()
	var extra referenceRepairExtra
	if err := json.Unmarshal(event.Extra, &extra); err != nil {
		t.Fatalf("decode extra %s: %v", event.Extra, err)
	}

	return extra
}

// repairAuditEventOfClass returns the one recorded event for a repair class.
func repairAuditEventOfClass(t *testing.T, events []audit.Event, class string) audit.Event {
	t.Helper()
	var found audit.Event
	matches := 0

	for _, event := range events {
		if repairAuditExtra(t, event).Class == class {
			found = event
			matches++
		}
	}

	if matches != 1 {
		t.Fatalf("events for class %q = %d, want 1", class, matches)
	}

	return found
}

// TestReferenceRepairRecordsEveryChangeItApplied checks that each rename,
// counter seed, and key claim produces a detailed audit event (TACK-448).
func TestReferenceRepairRecordsEveryChangeItApplied(t *testing.T) {
	pool, outbox, orgID := repairAuditOutbox(t)
	occurredAt := time.Date(2026, time.August, 16, 21, 0, 0, 0, time.UTC)

	err := recordReferenceRepair(
		context.Background(),
		outbox,
		repairAuditTestPrincipal(),
		repairAuditTestReport(orgID),
		occurredAt,
	)
	if err != nil {
		t.Fatalf("record repair: %v", err)
	}

	events := repairAuditRecordedEvents(t, pool, orgID)
	if len(events) != 3 {
		t.Fatalf("events = %d, want one per rename, counter seed, and key", len(events))
	}

	rename := repairAuditEventOfClass(t, events, "reference renames")
	if rename.Verb != string(audit.VerbNodeReferenceRename) {
		t.Fatalf("rename verb = %q, want %q", rename.Verb, audit.VerbNodeReferenceRename)
	}

	if rename.Entity.Type != "node" || rename.Entity.Identifier != "APP-18" {
		t.Fatalf("rename entity = %+v, want the renamed node with reference APP-18", rename.Entity)
	}

	renameExtra := repairAuditExtra(t, rename)
	if renameExtra.From != "APP-10" || renameExtra.To != "APP-18" {
		t.Fatalf("rename extra = %+v, want APP-10 to APP-18", renameExtra)
	}

	counter := repairAuditEventOfClass(t, events, "counter seeds")
	if counter.Entity.Type != "sequence_counter" || counter.Entity.Identifier != "APP-" {
		t.Fatalf("counter entity = %+v, want the seeded counter", counter.Entity)
	}

	if got := repairAuditExtra(t, counter); got.CounterValue != 17 {
		t.Fatalf("counter extra = %+v, want the seeded value 17", got)
	}

	key := repairAuditEventOfClass(t, events, "reference keys")
	if key.Entity.Type != "node" || key.Entity.NodeType != "issue" ||
		key.Entity.Identifier != "APP-18" {
		t.Fatalf("key entity = %+v, want the node the key was claimed for", key.Entity)
	}

	if got := repairAuditExtra(t, key); got.TemplateName != "reference" {
		t.Fatalf("key extra = %+v, want the template that rendered it", got)
	}

	for _, event := range events {
		if event.Outcome != audit.OutcomeOK {
			t.Fatalf("%s outcome = %q, want ok", event.Verb, event.Outcome)
		}

		if !event.OccurredAt.Equal(occurredAt) {
			t.Fatalf(
				"%s occurred at %s, want the run time %s",
				event.Verb,
				event.OccurredAt,
				occurredAt,
			)
		}
	}
}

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
