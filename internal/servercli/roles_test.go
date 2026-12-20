package servercli

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"goodkind.io/tack/internal/audit"
)

type recordingOutbox struct {
	events []audit.Event
}

func (o *recordingOutbox) WriteOutbox(_ context.Context, event audit.Event) error {
	o.events = append(o.events, event)

	return nil
}

// auditLoginRoleDSN creates a temporary TiDB login that inherits exactly one
// audit base role and returns a DSN for that login.
func auditLoginRoleDSN(t *testing.T, admin *sql.DB, adminDSN, base string) string {
	t.Helper()
	ctx := context.Background()
	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatalf("role suffix: %v", err)
	}

	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("role secret: %v", err)
	}

	login := fmt.Sprintf("tack_test_%s_%s", base, hex.EncodeToString(suffix))
	encodedSecret := hex.EncodeToString(secret)
	identity := fmt.Sprintf("'%s'@'%%'", login)
	if _, err := admin.ExecContext(
		ctx,
		fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, encodedSecret),
	); err != nil {
		t.Fatalf("create %s: %v", login, err)
	}

	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP USER IF EXISTS "+identity) })

	for _, stmt := range []string{
		fmt.Sprintf("GRANT '%s' TO %s", base, identity),
		fmt.Sprintf("SET DEFAULT ROLE '%s' TO %s", base, identity),
	} {
		if _, err := admin.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("grant %s to %s: %v", base, login, err)
		}
	}

	parsed, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse the admin DSN: %v", err)
	}

	parsed.User = login
	parsed.Passwd = encodedSecret

	return parsed.FormatDSN()
}

// recordActorEvent writes an audit event and associated PII row directly into
// TiDB for read and redaction command tests, returning the event ID.
func recordActorEvent(
	t *testing.T,
	admin *sql.DB,
	orgID uuid.UUID,
	actorID uuid.UUID,
	seq int64,
) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	eventID := uuid.Must(uuid.NewV7())
	piiRef := uuid.Must(uuid.NewV7())
	entityID := uuid.Must(uuid.NewV7())
	eventTime := time.Now().UTC().Truncate(time.Microsecond)
	rowHash := make([]byte, 32)
	rowHash[0] = byte(seq)
	contextJSON := fmt.Sprintf(`{"org_id":%q,"source":"mcp"}`, orgID.String())
	piiPayload := []byte(
		`{"actor":{"email":"redaction-subject@example.com","name":"Redaction Subject"}}`,
	)

	if _, err := admin.ExecContext(
		ctx,
		`INSERT INTO audit.pii (pii_ref, payload, redacted, subject_id, org_id) VALUES (?, ?, FALSE, ?, ?)`,
		piiRef[:],
		piiPayload,
		actorID[:],
		orgID[:],
	); err != nil {
		t.Fatalf("insert audit.pii: %v", err)
	}

	if _, err := admin.ExecContext(
		ctx,
		`INSERT INTO audit.events (
			org_id, shard, event_time, event_id, seq, actor_id, actor_kind,
			action, entity_kind, entity_id, context, delta, pii_ref,
			prev_hash, row_hash, idempotency_key, outcome, hash_version
		) VALUES (?, 0, ?, ?, ?, ?, 1, ?, 'node', ?, ?, '{}', ?, ?, ?, ?, ?, 3)`,
		orgID[:],
		eventTime,
		eventID[:],
		seq,
		actorID[:],
		string(audit.VerbNodeRead),
		entityID[:],
		[]byte(contextJSON),
		piiRef[:],
		[]byte{},
		rowHash,
		eventID.String(),
		string(audit.OutcomeOK),
	); err != nil {
		t.Fatalf("insert audit.events: %v", err)
	}

	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DELETE FROM audit.pii WHERE pii_ref = ?`, piiRef[:])
		_, _ = admin.ExecContext(ctx, `DELETE FROM audit.events WHERE event_id = ?`, eventID[:])
	})

	return eventID
}

// unredactedCount counts the given events' personal information rows that still
// store an unredacted payload.
func unredactedCount(t *testing.T, admin *sql.DB, eventIDs ...uuid.UUID) int {
	t.Helper()
	if len(eventIDs) == 0 {
		return 0
	}

	placeholders := strings.Repeat("?,", len(eventIDs)-1) + "?"
	args := make([]any, 0, len(eventIDs))

	for _, id := range eventIDs {
		args = append(args, id[:])
	}

	var count int
	err := admin.QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM audit.pii
		 WHERE redacted = FALSE
		   AND pii_ref IN (SELECT pii_ref FROM audit.events WHERE event_id IN (`+placeholders+`))`,
		args...,
	).Scan(
		&count,
	)
	if err != nil {
		t.Fatalf("count unredacted: %v", err)
	}

	return count
}

// decodeCommandOutput decodes JSON after skipping the trace, operator, and plan
// lines that precede the command result.
func decodeCommandOutput[T auditGetResult | auditQueryResult | auditRedactActorResult](
	t *testing.T,
	output string,
	into *T,
) {
	t.Helper()
	start := strings.Index(output, "{")
	if start < 0 {
		t.Fatalf("command output does not contain a JSON body:\n%s", output)
	}

	if err := json.Unmarshal([]byte(output[start:]), into); err != nil {
		t.Fatalf("decode command output: %v\n%s", err, output)
	}
}
