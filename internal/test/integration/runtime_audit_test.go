package integration_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	auditadapter "goodkind.io/tack/internal/audit"
)

// TestRuntimeAuditTargetRoundTrip checks format 2 relationship changes,
// read evidence, unauthenticated refusals, and partially completed external
// operations against their ledger rows. It delivers a read event with
// 300 targets through EncodeEvent, the YugabyteDB outbox, and the relay;
// the other events use the Kafka recorder. It checks permanent manifest
// parts, verifies exports for both organizations, and requires verification
// to reject missing, reordered, or altered manifest parts and an altered
// relationship target or delta of the exported change event.
func TestRuntimeAuditTargetRoundTrip(t *testing.T) {
	stack := startRuntimeAuditStack(t)
	oldest := clock.Now().UTC().Add(-time.Minute)
	orgID := uuid.Must(uuid.NewV7())

	relationship := audit.Target{
		Kind:         audit.TargetKindRelationship,
		NodeType:     "",
		Reference:    "",
		Name:         "",
		URI:          "",
		RelationType: "parent",
		ID:           uuid.Must(uuid.NewV7()),
		SourceID:     uuid.Must(uuid.NewV7()),
		TargetID:     uuid.Must(uuid.NewV7()),
	}
	change := completeEvent(
		orgID,
		userActor(),
		relationship,
		audit.OperationDatabaseChange,
		audit.PhaseChange,
		audit.OutcomeCompleted,
	)
	change.Delta = &audit.Delta{
		Before:  json.RawMessage(`{"target_id":"` + uuid.Must(uuid.NewV7()).String() + `"}`),
		After:   json.RawMessage(`{"target_id":"` + relationship.TargetID.String() + `"}`),
		Changed: []string{"target_id"},
	}

	node := audit.Target{
		Kind:         audit.TargetKindNode,
		NodeType:     "issue",
		Reference:    "SYN-1",
		Name:         "Synthetic issue",
		URI:          "",
		RelationType: "",
		ID:           uuid.Must(uuid.NewV7()),
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
	read := completeEvent(
		orgID,
		userActor(),
		node,
		audit.OperationRead,
		audit.PhaseRead,
		audit.OutcomeCompleted,
	)
	payloadDigest := sha256.Sum256([]byte(`{"id":"` + node.ID.String() + `"}`))
	readTargets := syntheticReadTargets(node)
	manifestDigest, manifestParts, err := audit.ReadManifestDigest(readTargets)
	if err != nil {
		t.Fatalf("compute the read manifest digest: %v", err)
	}

	read.Context.Read = &audit.ReadEvidence{
		Count:          readTargetCount,
		PayloadSHA256:  hex.EncodeToString(payloadDigest[:]),
		PayloadFormat:  "application/json",
		ManifestSHA256: manifestDigest,
		ManifestParts:  manifestParts,
	}

	route := audit.Target{
		Kind:         audit.TargetKindResource,
		NodeType:     "",
		Reference:    "",
		Name:         "",
		URI:          "/mcp",
		RelationType: "",
		ID:           uuid.Nil,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
	anonymous := audit.Actor{
		Type:          audit.ActorUnauthenticated,
		ID:            uuid.Nil,
		Email:         "",
		Name:          "",
		SessionID:     "",
		IP:            "",
		UserAgent:     "",
		RequestID:     "",
		APITokenLabel: "",
	}
	refusal := completeEvent(
		audit.SystemOrgID(),
		anonymous,
		route,
		audit.OperationRead,
		audit.PhaseRead,
		audit.OutcomeRefused,
	)
	refusal.Error = &audit.EventError{
		Code:    "authentication_required",
		Message: "request omitted a bearer token",
	}

	backup := syntheticExternalTarget()
	partial := completeEvent(
		orgID,
		userActor(),
		backup,
		audit.OperationExternal,
		audit.PhaseResult,
		audit.OutcomePartiallyCompleted,
	)
	partial.Error = &audit.EventError{Code: "upload_failed", Message: "synthetic upload failure"}
	partial.Context.CommittedSteps = []string{"snapshot", "manifest"}

	stack.record(t, change, refusal, partial)
	stack.deliverEncoded(t, read, readTargets)

	for _, sent := range []audit.Event{change, read, refusal, partial} {
		row := stack.waitForRow(t, sent.EventID)
		requireRuntimeAuditRow(t, sent, row)
	}

	stack.requireStoredManifest(t, stack.waitForRow(t, read.EventID))
	latest := clock.Now().UTC().Add(time.Minute)
	if err := stack.exportAndVerify(t, orgID, oldest, latest); err != nil {
		t.Fatalf("export of format 2 events failed verification: %v", err)
	}

	stack.requireExportTamperRejected(t, orgID, oldest, latest, read.EventID, change.EventID)
	if err := stack.exportAndVerify(t, audit.SystemOrgID(), oldest, latest); err != nil {
		t.Fatalf("export of the unauthenticated refusal failed verification: %v", err)
	}
}

// requireRuntimeAuditRow fails the test when a stored row differs from the
// sent event.
func requireRuntimeAuditRow(t *testing.T, sent audit.Event, row audit.Row) {
	t.Helper()
	if !reflect.DeepEqual(row.Context.Target, sent.Context.Target) {
		t.Fatalf(
			"event %s target = %+v, want %+v",
			sent.EventID,
			row.Context.Target,
			sent.Context.Target,
		)
	}

	if !reflect.DeepEqual(row.Context.Read, sent.Context.Read) {
		t.Fatalf(
			"event %s read evidence = %+v, want %+v",
			sent.EventID,
			row.Context.Read,
			sent.Context.Read,
		)
	}

	if row.Outcome != sent.Outcome || row.Context.Phase != sent.Context.Phase ||
		row.Context.OperationClass != sent.Context.OperationClass {
		t.Fatalf(
			"event %s outcome, phase, class = %s, %s, %s",
			sent.EventID,
			row.Outcome,
			row.Context.Phase,
			row.Context.OperationClass,
		)
	}

	if row.Context.OperationID != sent.Context.OperationID ||
		row.Context.ParentOperationID != sent.Context.ParentOperationID {
		t.Fatalf(
			"event %s operation ids = %s, %s",
			sent.EventID,
			row.Context.OperationID,
			row.Context.ParentOperationID,
		)
	}

	if row.EntityKind != sent.Context.Target.Kind || row.EntityID != sent.Context.Target.ID ||
		row.ActorID != sent.Actor.ID {
		t.Fatalf(
			"event %s columns = %s %s actor %s",
			sent.EventID,
			row.EntityKind,
			row.EntityID,
			row.ActorID,
		)
	}

	if !reflect.DeepEqual(row.Error, sent.Error) {
		t.Fatalf("event %s error = %+v, want %+v", sent.EventID, row.Error, sent.Error)
	}

	if !reflect.DeepEqual(row.Context.CommittedSteps, sent.Context.CommittedSteps) {
		t.Fatalf(
			"event %s committed steps = %v, want %v",
			sent.EventID,
			row.Context.CommittedSteps,
			sent.Context.CommittedSteps,
		)
	}

	requireSameDelta(t, sent, row)
}

// requireSameDelta compares old and new values by their decoded JSON
// because the database reformats stored JSON.
func requireSameDelta(t *testing.T, sent audit.Event, row audit.Row) {
	t.Helper()
	if sent.Delta == nil || row.Delta == nil {
		if sent.Delta != row.Delta {
			t.Fatalf("event %s delta = %+v, want %+v", sent.EventID, row.Delta, sent.Delta)
		}

		return
	}

	for _, pair := range [][2]json.RawMessage{
		{sent.Delta.Before, row.Delta.Before},
		{sent.Delta.After, row.Delta.After},
	} {
		var want, got map[string]string
		if err := json.Unmarshal(pair[0], &want); err != nil {
			t.Fatalf("decode sent delta: %v", err)
		}

		if err := json.Unmarshal(pair[1], &got); err != nil {
			t.Fatalf("decode stored delta: %v", err)
		}

		if !reflect.DeepEqual(got, want) {
			t.Fatalf("event %s delta value = %v, want %v", sent.EventID, got, want)
		}
	}

	if !reflect.DeepEqual(row.Delta.Changed, sent.Delta.Changed) {
		t.Fatalf(
			"event %s changed fields = %v, want %v",
			sent.EventID,
			row.Delta.Changed,
			sent.Delta.Changed,
		)
	}
}

// TestRuntimeAuditMissingOutcomeRejected writes a format 2 event without an
// outcome and a partially completed format 2 event without committed steps
// to the YugabyteDB outbox. The real relay publishes both events to Kafka and
// the real consumer processes them. Reader.ListDeadLetters must return one
// row per event with the event's payload and its rejection reason, and the
// ledger must not store either event.
func TestRuntimeAuditMissingOutcomeRejected(t *testing.T) {
	stack := startRuntimeAuditStack(t)
	node := audit.Target{
		Kind:         audit.TargetKindNode,
		NodeType:     "issue",
		Reference:    "",
		Name:         "",
		URI:          "",
		RelationType: "",
		ID:           uuid.Must(uuid.NewV7()),
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
	missingOutcome := completeEvent(
		uuid.Must(uuid.NewV7()),
		userActor(),
		node,
		audit.OperationRead,
		audit.PhaseRead,
		"",
	)
	missingSteps := completeEvent(
		uuid.Must(uuid.NewV7()),
		userActor(),
		syntheticExternalTarget(),
		audit.OperationExternal,
		audit.PhaseResult,
		audit.OutcomePartiallyCompleted,
	)
	missingSteps.Error = &audit.EventError{
		Code:    "upload_failed",
		Message: "synthetic upload failure",
	}

	sent := map[uuid.UUID]audit.Event{
		missingOutcome.EventID: missingOutcome,
		missingSteps.EventID:   missingSteps,
	}
	for _, event := range sent {
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("encode event %s: %v", event.EventID, err)
		}

		if _, err := stack.admin.ExecContext(
			t.Context(),
			"INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (?, ?, ?)",
			auditadapter.TiDBOutboxGroup(event.Context.OrgID, 0),
			event.EventID[:],
			raw,
		); err != nil {
			t.Fatalf("write event %s to the outbox: %v", event.EventID, err)
		}
	}

	startOutboxRelay(t, stack)

	rejections := map[uuid.UUID]string{
		missingOutcome.EventID: "outcome required",
		missingSteps.EventID:   "committed step",
	}
	letters := stack.waitForEventDeadLetters(
		t,
		[]uuid.UUID{missingOutcome.EventID, missingSteps.EventID},
	)

	for eventID, reason := range rejections {
		letter := letters[eventID]
		if !strings.Contains(letter.Error, "audit event "+eventID.String()+": ") ||
			!strings.Contains(letter.Error, reason) {
			t.Fatalf(
				"dead letter error of event %s = %q, want a rejection for %q",
				eventID,
				letter.Error,
				reason,
			)
		}

		requireDeadLetterPayload(t, letter, sent[eventID])
		if _, err := stack.reader.GetByID(t.Context(), eventID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("ledger read of rejected event %s = %v, want no row", eventID, err)
		}
	}
}

// syntheticExternalTarget returns an external target with a unique
// synthetic backup reference.
func syntheticExternalTarget() audit.Target {
	return audit.Target{
		Kind:         audit.TargetKindExternal,
		NodeType:     "",
		Reference:    "backup/synthetic-" + uuid.NewString()[:8],
		Name:         "",
		URI:          "",
		RelationType: "",
		ID:           uuid.Nil,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
}
