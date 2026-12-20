package tidb_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/audit"
)

const accountTestOperation = "JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.context.operation_id')) = ?"

func checkAccountAuditEvents(
	t *testing.T,
	admin *sql.DB,
	operationID uuid.UUID,
	sensitive []string,
	want map[audit.Verb][2]int,
) {
	t.Helper()
	rows, err := admin.QueryContext(
		t.Context(),
		"SELECT event FROM audit.pending_events WHERE "+accountTestOperation,
		operationID.String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rows.Close() }()

	seen := make(map[audit.Verb][2]int, len(want))

	for rows.Next() {
		var raw []byte
		var event audit.Event
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}

		if err := json.Unmarshal(raw, &event); err != nil {
			t.Fatal(err)
		}

		for _, value := range sensitive {
			if bytes.Contains(raw, []byte(value)) {
				t.Errorf("queued audit event %s includes account data", event.EventID)
			}
		}

		if event.Delta == nil {
			t.Fatalf("queued audit event %s has no change", event.EventID)
		}

		verb := audit.Verb(event.Verb)
		count := seen[verb]
		if event.Delta.BeforeSHA256 != "" {
			count[0]++
		}

		if event.Delta.AfterSHA256 != "" {
			count[1]++
		}

		seen[verb] = count
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	for verb, expected := range want {
		if got := seen[verb]; got != expected {
			t.Errorf("audit hash counts for %s = %v, want %v", verb, got, expected)
		}
	}
}

func cleanAccountTest(t *testing.T, admin *sql.DB, userID, operationID uuid.UUID) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	if _, err := admin.ExecContext(
		ctx,
		"DELETE FROM audit.pending_events WHERE "+accountTestOperation,
		operationID.String(),
	); err != nil {
		t.Error(err)
	}

	if _, err := admin.ExecContext(
		ctx,
		"DELETE FROM tack.users WHERE id = ?",
		userID[:],
	); err != nil {
		t.Error(err)
	}
}
