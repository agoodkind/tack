package integration_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	auditadapter "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	auditconsumer "goodkind.io/tack/audit-consumer"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/testenv"
)

//go:embed testdata/runtime_audit_dead_letter.sql
var runtimeAuditDeadLetterQuery string

const (
	// runtimeAuditDeadline is the maximum time each test waits for the
	// consumer.
	runtimeAuditDeadline = 90 * time.Second
	// largeValueBytes sets the approximate size of each synthetic description to 80 KiB.
	largeValueBytes = 80 * 1024
)

// runtimeAuditStack contains a running audit consumer, its Kafka producer,
// ledger reader, and administrator database pool on one Kafka topic.
type runtimeAuditStack struct {
	topic    string
	admin    *sql.DB
	reader   *tidbaudit.Reader
	recorder *auditadapter.KafkaRecorder
}

// startRuntimeAuditStack starts the real audit consumer on a new Kafka
// topic against the test TiDB ledger and broker.
func startRuntimeAuditStack(t *testing.T) runtimeAuditStack {
	t.Helper()
	ctx := t.Context()
	adminDSN := tidbtest.Engine.TiDB(t)
	brokers := testenv.Kafka(t)
	admin := tidbtest.Engine.TiDBPool(t, adminDSN)
	topic := "audit.runtime-test-" + uuid.NewString()[:8]
	consumer, err := auditconsumer.NewTiDBConsumer(
		ctx,
		auditadapter.ConsumerConfig{
			Brokers: []string{
				brokers,
			},
			Topic:        topic,
			GroupID:      "tack-runtime-audit-" + uuid.NewString()[:8],
			BatchSize:    32,
			PollInterval: 100 * time.Millisecond,
		},
		admin,
	)
	if err != nil {
		t.Fatalf("start the audit consumer: %v", err)
	}

	consumer.Start(ctx)
	t.Cleanup(func() { _ = consumer.Close() })
	readerPool := tidbtest.Engine.TiDBPool(t, adminDSN)
	reader, err := tidbaudit.NewTiDBReader(ctx, readerPool)
	if err != nil {
		t.Fatalf("open the audit reader: %v", err)
	}

	t.Cleanup(reader.Close)
	recorder, err := auditadapter.NewKafkaRecorder(auditadapter.KafkaConfig{
		Brokers: []string{
			brokers,
		},
		Topic:          topic,
		ClientID:       "tack-runtime-audit-test",
		ProduceTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("open the audit producer: %v", err)
	}

	t.Cleanup(func() { _ = recorder.Close() })

	return runtimeAuditStack{topic: topic, admin: admin, reader: reader, recorder: recorder}
}

func (stack runtimeAuditStack) record(t *testing.T, events ...audit.Event) {
	t.Helper()

	for _, event := range events {
		if err := stack.recorder.Record(t.Context(), event); err != nil {
			t.Fatalf("record audit event %s: %v", event.EventID, err)
		}
	}
}

// waitForRow reads one event through the ledger reader until the consumer
// stores it.
func (stack runtimeAuditStack) waitForRow(t *testing.T, eventID uuid.UUID) audit.Row {
	t.Helper()
	deadline := clock.Now().Add(runtimeAuditDeadline)

	for {
		row, err := stack.reader.GetByID(t.Context(), eventID)
		if err == nil {
			return *row
		}

		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("read audit event %s: %v", eventID, err)
		}

		if clock.Now().After(deadline) {
			t.Fatalf(
				"ledger reader did not return audit event %s within %s",
				eventID,
				runtimeAuditDeadline,
			)
		}

		time.Sleep(200 * time.Millisecond)
	}
}

// waitForDeadLetters waits until the consumer stores the requested number
// of dead-letter rows for the topic. It returns their error texts.
func (stack runtimeAuditStack) waitForDeadLetters(t *testing.T, want int) []string {
	t.Helper()
	deadline := clock.Now().Add(runtimeAuditDeadline)

	for {
		rows, err := stack.admin.QueryContext(t.Context(), runtimeAuditDeadLetterQuery, stack.topic)
		if err != nil {
			t.Fatalf("read dead letters for %s: %v", stack.topic, err)
		}

		var errorTexts []string

		for rows.Next() {
			var text string
			if scanErr := rows.Scan(&text); scanErr != nil {
				_ = rows.Close()
				t.Fatalf("scan dead letters for %s: %v", stack.topic, scanErr)
			}

			errorTexts = append(errorTexts, text)
		}

		if iterErr := rows.Err(); iterErr != nil {
			_ = rows.Close()
			t.Fatalf("iterate dead letters for %s: %v", stack.topic, iterErr)
		}

		_ = rows.Close()

		if len(errorTexts) == want {
			return errorTexts
		}

		if len(errorTexts) > want || clock.Now().After(deadline) {
			t.Fatalf("dead letters for %s = %d, want %d", stack.topic, len(errorTexts), want)
		}

		time.Sleep(200 * time.Millisecond)
	}
}

// exportAndVerify exports one org time window to a signed bundle and
// returns the offline verification result.
func (stack runtimeAuditStack) exportAndVerify(
	t *testing.T,
	orgID uuid.UUID,
	oldest time.Time,
	latest time.Time,
) error {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("signing key: %v", err)
	}

	dir := t.TempDir()
	filter := audit.QueryFilter{
		OrgID:     orgID,
		Oldest:    oldest,
		Latest:    latest,
		Action:    "",
		ActorID:   uuid.Nil,
		EntityID:  uuid.Nil,
		RequestID: "",
		TraceID:   "",
		Limit:     0,
	}
	if _, err := audit.Export(
		t.Context(),
		stack.reader,
		private,
		audit.KeyIdentifier(public),
		filter,
		dir,
	); err != nil {
		t.Fatalf("export org %s: %v", orgID, err)
	}

	report, err := audit.VerifyBundle(dir, public)
	if err != nil {
		t.Fatalf("verify the bundle for org %s: %v", orgID, err)
	}

	if report.RowsScanned == 0 {
		t.Fatalf("export for org %s did not write any rows", orgID)
	}

	return report.Err()
}

// completeEvent returns a format 2 event with the fields every class
// shares.
func completeEvent(
	orgID uuid.UUID,
	actor audit.Actor,
	target audit.Target,
	class audit.OperationClass,
	phase audit.Phase,
	outcome audit.Outcome,
) audit.Event {
	now := clock.Now().UTC()

	return audit.Event{
		Verb:    "runtime.audit.test",
		EventID: uuid.Must(uuid.NewV7()),
		Actor:   actor,
		Entity: audit.Entity{
			Type:       target.Kind,
			NodeType:   target.NodeType,
			ID:         target.ID,
			Identifier: "",
			Name:       "",
		},
		Context: audit.EventContext{
			OrgID:              orgID,
			WorkspaceID:        uuid.Nil,
			ScopeID:            uuid.Nil,
			ParentID:           uuid.Nil,
			RequestID:          "",
			TraceID:            "",
			Source:             audit.SourceMCP,
			Tool:               "",
			RPC:                "",
			Reason:             "",
			AuditFormatVersion: audit.AuditFormatComplete,
			OperationClass:     class,
			Phase:              phase,
			OperationID:        uuid.Must(uuid.NewV7()),
			ParentOperationID:  uuid.Must(uuid.NewV7()),
			StartedAt:          now.Add(-time.Second),
			CompletedAt:        now,
			Target:             &target,
			Read:               nil,
		},
		Delta:          nil,
		Outcome:        outcome,
		Error:          nil,
		IdempotencyKey: "",
		OccurredAt:     now,
		Extra:          nil,
	}
}

// userActor returns an authenticated user actor without personal data.
func userActor() audit.Actor {
	return audit.Actor{
		Type:          audit.ActorUser,
		ID:            uuid.Must(uuid.NewV7()),
		Email:         "",
		Name:          "",
		SessionID:     "",
		IP:            "",
		UserAgent:     "",
		RequestID:     "",
		APITokenLabel: "",
	}
}

// largeChangeEvent returns a synthetic format 2 change event with old and new
// description values of about largeValueBytes bytes each.
func largeChangeEvent(orgID uuid.UUID) audit.Event {
	target := audit.Target{
		Kind:         audit.TargetKindNode,
		NodeType:     "issue",
		Reference:    "SYN-LARGE",
		Name:         "Synthetic large issue",
		URI:          "",
		RelationType: "",
		ID:           uuid.Must(uuid.NewV7()),
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
	event := completeEvent(
		orgID,
		userActor(),
		target,
		audit.OperationDatabaseChange,
		audit.PhaseChange,
		audit.OutcomeCompleted,
	)
	before, _ := json.Marshal(map[string]string{
		"description": strings.Repeat(
			"old synthetic line\n",
			largeValueBytes/len("old synthetic line\n"),
		),
	})
	after, _ := json.Marshal(map[string]string{
		"description": strings.Repeat(
			"new synthetic line\n",
			largeValueBytes/len("new synthetic line\n"),
		),
	})
	event.Delta = &audit.Delta{Before: before, After: after, Changed: []string{"description"}}

	return event
}

// eventsOfOperation filters events matching operationID as OperationID or ParentOperationID.
func eventsOfOperation(events []audit.Event, operationID uuid.UUID) []audit.Event {
	var selected []audit.Event

	for _, event := range events {
		if event.Context.OperationID == operationID ||
			event.Context.ParentOperationID == operationID {
			selected = append(selected, event)
		}
	}

	return selected
}

// tidbRoleName maps legacy role names to TiDB role names from 004_roles.sql.
func tidbRoleName(role string) string {
	switch role {
	case "app_auth", "tack_app":
		return "tack_app"
	case "audit_operator", "tack_audit_operator":
		return "tack_audit_operator"
	case "audit_publisher", "tack_audit_publisher":
		return "tack_audit_publisher"
	case "audit_writer", "tack_audit_writer":
		return "tack_audit_writer"
	case "audit_reader", "tack_audit_reader":
		return "tack_audit_reader"
	case "audit_redactor", "tack_audit_redactor":
		return "tack_audit_redactor"
	default:
		return role
	}
}

// roleLoginDSN creates a disposable TiDB user granted baseRole and returns its
// MySQL connection string. Cleanup drops the user when the test finishes.
func roleLoginDSN(t *testing.T, admin *sql.DB, adminDSN, baseRole string) string {
	t.Helper()
	tidbRole := tidbRoleName(baseRole)
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("create the role secret: %v", err)
	}

	login := "tack_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	password := hex.EncodeToString(secret)
	identity := fmt.Sprintf("'%s'@'%%'", login)
	ctx := t.Context()

	if _, err := admin.ExecContext(
		ctx,
		fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, password),
	); err != nil {
		t.Fatalf("create %s: %v", login, err)
	}

	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.WithoutCancel(ctx), "DROP USER IF EXISTS "+identity)
	})

	for _, stmt := range []string{
		fmt.Sprintf("GRANT '%s' TO %s", tidbRole, identity),
		fmt.Sprintf("SET DEFAULT ROLE '%s' TO %s", tidbRole, identity),
	} {
		if _, err := admin.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("grant %s to %s: %v", tidbRole, login, err)
		}
	}

	parsed, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse the TiDB admin DSN: %v", err)
	}

	parsed.User = login
	parsed.Passwd = password

	return parsed.FormatDSN()
}
