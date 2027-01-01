package integration_test

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	audit "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	auditconsumer "goodkind.io/tack/audit-consumer"
	"goodkind.io/tack/testenv"
)

// auditWriterRole, auditReaderRole, and auditRedactorRole are the TiDB base
// roles for the integration test logins.
const (
	auditWriterRole   = "tack_audit_writer"
	auditReaderRole   = "tack_audit_reader"
	auditRedactorRole = "tack_audit_redactor"
)

// startWriterRoleStack starts a runtime audit stack with a tack_audit_writer
// consumer login and a tack_audit_reader ledger login.
func startWriterRoleStack(t *testing.T) runtimeAuditStack {
	t.Helper()
	ctx := t.Context()
	adminDSN := tidbtest.Engine.TiDB(t)
	brokers := testenv.Kafka(t)
	admin := tidbtest.Engine.TiDBPool(t, adminDSN)
	topic := "audit.runtime-test-" + uuid.NewString()[:8]
	writerPool := tidbtest.Engine.TiDBPool(t, roleLoginDSN(t, admin, adminDSN, auditWriterRole))
	consumer, err := auditconsumer.NewTiDBConsumer(
		ctx,
		audit.ConsumerConfig{
			Brokers: []string{
				brokers,
			},
			Topic:        topic,
			GroupID:      "tack-runtime-audit-" + uuid.NewString()[:8],
			BatchSize:    32,
			PollInterval: sqlAuditRelayInterval,
		},
		writerPool,
	)
	if err != nil {
		t.Fatalf("auditconsumer.NewTiDBConsumer as %s: error = %v, want nil", auditWriterRole, err)
	}

	consumer.Start(ctx)
	t.Cleanup(func() { _ = consumer.Close() })
	readerPool := tidbtest.Engine.TiDBPool(t, roleLoginDSN(t, admin, adminDSN, auditReaderRole))
	reader, err := tidbaudit.NewTiDBReader(ctx, readerPool)
	if err != nil {
		t.Fatalf("tidbaudit.NewTiDBReader as %s: error = %v, want nil", auditReaderRole, err)
	}

	t.Cleanup(reader.Close)
	recorder, err := audit.NewKafkaRecorder(audit.KafkaConfig{
		Brokers: []string{
			brokers,
		},
		Topic:          topic,
		ClientID:       "tack-runtime-audit-test",
		ProduceTimeout: sqlAuditProduceWait,
	})
	if err != nil {
		t.Fatalf("audit.NewKafkaRecorder error = %v, want nil", err)
	}

	t.Cleanup(func() { _ = recorder.Close() })

	return runtimeAuditStack{topic: topic, admin: admin, reader: reader, recorder: recorder}
}

// protectedRow stores one audit.pii payload and its redaction flag.
type protectedRow struct {
	Value    []byte
	Redacted bool
}

// openRedactor creates a TiDB login with the tack_audit_redactor role and opens
// an tidbaudit.Redactor and a *sql.DB with that login. It registers cleanup for
// both.
func openRedactor(t *testing.T, stack runtimeAuditStack) (*tidbaudit.Redactor, *sql.DB) {
	t.Helper()
	redactorDSN := roleLoginDSN(t, stack.admin, tidbtest.Engine.TiDB(t), auditRedactorRole)
	redactorPool := tidbtest.Engine.TiDBPool(t, redactorDSN)
	redactor, err := tidbaudit.NewTiDBRedactor(t.Context(), redactorPool)
	if err != nil {
		t.Fatalf("tidbaudit.NewTiDBRedactor as %s: error = %v, want nil", auditRedactorRole, err)
	}

	t.Cleanup(redactor.Close)
	pool := tidbtest.Engine.TiDBPool(t, redactorDSN)

	return redactor, pool
}

// protectedValues uses pool to read audit.pii payloads and redaction flags
// for refs and returns them in a map keyed by reference.
func protectedValues(
	t *testing.T,
	pool *sql.DB,
	refs []uuid.UUID,
) map[uuid.UUID]protectedRow {
	t.Helper()
	if len(refs) == 0 {
		return map[uuid.UUID]protectedRow{}
	}

	placeholders := strings.Repeat("?,", len(refs)-1) + "?"

	args := make([]any, 0, len(refs))
	for _, ref := range refs {
		args = append(args, ref[:])
	}

	rows, err := pool.QueryContext(
		t.Context(),
		"SELECT pii_ref, payload, redacted FROM audit.pii WHERE pii_ref IN ("+placeholders+")",
		args...,
	)
	if err != nil {
		t.Fatalf("pool.QueryContext of audit.pii: err = %v, want nil", err)
	}

	defer func() { _ = rows.Close() }()
	values := map[uuid.UUID]protectedRow{}

	for rows.Next() {
		var rawRef []byte
		var value protectedRow
		if err := rows.Scan(&rawRef, &value.Value, &value.Redacted); err != nil {
			t.Fatalf("rows.Scan of audit.pii row: err = %v, want nil", err)
		}

		ref, err := uuid.FromBytes(rawRef)
		if err != nil {
			t.Fatalf("uuid.FromBytes of audit.pii pii_ref: err = %v, want nil", err)
		}

		values[ref] = value
	}

	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err() after reading audit.pii = %v, want nil", err)
	}

	return values
}

// requireProtectedValues requires each reference in want to identify an
// unredacted JSON string equal to its expected value.
func requireProtectedValues(t *testing.T, pool *sql.DB, want map[uuid.UUID]string) {
	t.Helper()

	refs := make([]uuid.UUID, 0, len(want))
	for ref := range want {
		refs = append(refs, ref)
	}

	values := protectedValues(t, pool, refs)

	for ref, text := range want {
		var got string
		value, found := values[ref]
		if !found || value.Redacted || json.Unmarshal(value.Value, &got) != nil || got != text {
			t.Fatalf(
				"values[%s] = %+v, found = %t; want found = true, value.Redacted = false, and value.Value decoding to text",
				ref,
				value,
				found,
			)
		}
	}
}

// requireRedacted requires each reference in refs to identify a redacted
// audit.pii row that does not contain a payload.
func requireRedacted(t *testing.T, pool *sql.DB, refs []uuid.UUID) {
	t.Helper()

	values := protectedValues(t, pool, refs)
	for _, ref := range refs {
		value, found := values[ref]
		if !found || !value.Redacted || len(value.Value) != 0 {
			t.Fatalf(
				"values[%s] after redaction = %+v, found = %t; want found = true, value.Redacted = true, and len(value.Value) = 0",
				ref,
				value,
				found,
			)
		}
	}
}
