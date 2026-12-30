package integration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	auditadapter "goodkind.io/tack/adapters/kafka"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
)

// produceAuditEvents records count read events through the production
// Kafka recorder and closes it, which flushes every record.
func produceAuditEvents(t *testing.T, cfg *config.Config, count int) {
	t.Helper()
	recorder, err := auditadapter.NewKafkaRecorder(auditadapter.KafkaConfig{
		Brokers:        auditadapter.SplitBrokers(cfg.AuditKafkaBrokers),
		Topic:          cfg.AuditKafkaTopic,
		ClientID:       "tack-offsets-test",
		ProduceTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("open the audit producer: %v", err)
	}

	orgID := uuid.Must(uuid.NewV7())

	for range count {
		event := audit.Event{
			Verb:    string(audit.VerbNodeRead),
			EventID: uuid.Must(uuid.NewV7()),
			Actor: audit.Actor{
				Type:          audit.ActorUser,
				ID:            uuid.Must(uuid.NewV7()),
				Email:         "",
				Name:          "",
				SessionID:     "",
				IP:            "",
				UserAgent:     "",
				RequestID:     "",
				APITokenLabel: "",
			},
			Entity: audit.Entity{
				Type:       "node",
				NodeType:   "",
				ID:         uuid.Must(uuid.NewV7()),
				Identifier: "",
				Name:       "",
			},
			Context: audit.EventContext{
				OrgID:       orgID,
				WorkspaceID: uuid.Nil,
				ScopeID:     uuid.Nil,
				ParentID:    uuid.Nil,
				RequestID:   "",
				TraceID:     "",
				Source:      audit.SourceMCP,
				Tool:        "tack_get_issue",
				RPC:         "",
				Reason:      "",
			},
			Delta:          nil,
			Outcome:        audit.OutcomeOK,
			Error:          nil,
			IdempotencyKey: "",
			OccurredAt:     clock.Now().UTC(),
			Extra:          nil,
		}
		if err := recorder.Record(t.Context(), event); err != nil {
			t.Fatalf("record an audit event: %v", err)
		}
	}

	if err := recorder.CloseContext(t.Context()); err != nil {
		t.Fatalf("flush the audit producer: %v", err)
	}
}

// readerLoginDSN creates a disposable TiDB user granted tack_audit_reader and
// returns the admin DSN rewritten to connect as that user.
func readerLoginDSN(t *testing.T, admin *sql.DB, adminDSN string) string {
	t.Helper()
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("role secret: %v", err)
	}

	login := "tack_test_offsets_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
		fmt.Sprintf("GRANT 'tack_audit_reader' TO %s", identity),
		fmt.Sprintf("SET DEFAULT ROLE 'tack_audit_reader' TO %s", identity),
	} {
		if _, err := admin.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("grant tack_audit_reader to %s: %v", login, err)
		}
	}

	parsed, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse the admin DSN: %v", err)
	}

	parsed.User = login
	parsed.Passwd = password

	return parsed.FormatDSN()
}
