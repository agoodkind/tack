package integration

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/audit"
)

func requirePreparationAudit(t *testing.T, pool *sql.DB) {
	t.Helper()
	rows, err := pool.QueryContext(
		t.Context(),
		"SELECT event_id, event FROM audit.pending_events WHERE JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.verb')) = ? ORDER BY created_at, event_id LIMIT 100",
		string(audit.VerbOpsDatagenSearch),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	operations := make(map[uuid.UUID]bool)
	eventIDs := make(map[uuid.UUID]bool)
	for rows.Next() {
		var rowEventID uuid.UUID
		var body []byte
		if scanErr := rows.Scan(&rowEventID, &body); scanErr != nil {
			t.Fatal(scanErr)
		}

		var event audit.Event
		if unmarshalErr := json.Unmarshal(body, &event); unmarshalErr != nil {
			t.Fatal(unmarshalErr)
		}

		if event.Verb != string(audit.VerbOpsDatagenSearch) {
			continue
		}

		if event.Context.OrgID != audit.SystemOrgID() || event.Entity.Type != "system" || event.Entity.ID != audit.SystemOrgID() || event.Actor.ID != uuid.MustParse(
			"019dd226-440e-729a-a442-281aaf73ca30",
		) {
			t.Fatalf("preparation audit has an unexpected operator or resource: %+v", event)
		}

		if rowEventID == uuid.Nil || eventIDs[rowEventID] || rowEventID != event.EventID {
			t.Fatalf("preparation audit repeats or changes event identity %s", rowEventID)
		}

		eventIDs[rowEventID] = true

		var extra struct {
			OperationID uuid.UUID `json:"op_id"`
		}
		if err := json.Unmarshal(event.Extra, &extra); err != nil || extra.OperationID == uuid.Nil {
			t.Fatalf("preparation audit omits operation identity: %v", err)
		}

		if event.Outcome != audit.OutcomeAttempted || event.Error != nil {
			t.Fatalf(
				"preparation operation %s recorded outcome %s and error %+v",
				extra.OperationID,
				event.Outcome,
				event.Error,
			)
		}

		if operations[extra.OperationID] {
			t.Fatalf("preparation audit repeats operation %s", extra.OperationID)
		}

		operations[extra.OperationID] = true
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	if len(operations) != 6 || len(eventIDs) != 6 {
		t.Fatalf(
			"preparation audit has %d operations and %d events, want six of each",
			len(operations),
			len(eventIDs),
		)
	}
}
