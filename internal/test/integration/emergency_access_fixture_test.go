package integration

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditadapter "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	auditconsumer "goodkind.io/tack/audit-consumer"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/testenv"
)

const (
	// attributionDeadline bounds the wait for the relay and the consumer to
	// project the recorded events into audit.events.
	attributionDeadline = 90 * time.Second
	// attributionPollInterval is how often the relay and the consumer poll.
	attributionPollInterval = 100 * time.Millisecond
)

// breakGlassMailTests lists the tests that deliver to the Mailpit server.
var breakGlassMailTests = []string{
	"TestOpsDBSQLRecordsAgentAttribution",
	"TestOpsDBSQLRefusesSessionWithoutService",
	"TestRuntimeAuditCoverage",
}

// attributionExtra is the part of an operator event's extra payload these
// tests read: the choke-point op id or the break-glass attempt id, the agent
// session, and the accountable operator.
type attributionExtra struct {
	OpID       uuid.UUID            `json:"op_id"`
	AttemptID  uuid.UUID            `json:"attempt_id"`
	SessionID  string               `json:"session_id"`
	OnBehalfOf *audit.ActProvenance `json:"on_behalf_of"`
}

// ledgerEvent is one audit.events row.
type ledgerEvent struct {
	EventID   string
	ActorKind int16
	ActorID   uuid.UUID
	Extra     string
}

// accountableOperatorID derives the operator ID of email through the git
// config identity source, the derivation an operator's own commands record.
func accountableOperatorID(t *testing.T, email string) uuid.UUID {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(path, []byte("[user]\n\temail = "+email+"\n"), 0o600); err != nil {
		t.Fatalf("write the git config: %v", err)
	}

	t.Setenv("GIT_CONFIG_GLOBAL", path)
	principal, err := cli.GitConfigOperatorSource{}.Resolve(t.Context())
	if err != nil {
		t.Fatalf("derive the operator ID of %s: %v", email, err)
	}

	return principal.ID
}

// runOpsDBSQL runs the audited command tree with args, the real SQL outbox,
// and the identity source the server's root command uses.
func runOpsDBSQL(
	t *testing.T,
	cfg *config.Config,
	pool *sql.DB,
	args ...string,
) (string, error) {
	t.Helper()
	factory := cli.System(cfg)
	var output bytes.Buffer
	factory.Out = &output
	factory.SetAuditOutbox(tidbaudit.NewTiDBOutbox(pool))
	root := searchCommandRoot(factory)
	root.SetContext(testenv.CommandContext(t))
	root.SetArgs(args)
	err := root.Execute()

	return output.String(), err
}

// ledgerNow reads the ledger's clock, which stamps audit.pending_events rows.
func ledgerNow(t *testing.T, pool *sql.DB) time.Time {
	t.Helper()
	var now time.Time
	if err := pool.QueryRowContext(t.Context(), `SELECT UTC_TIMESTAMP(6)`).Scan(&now); err != nil {
		t.Fatalf("read the ledger clock: %v", err)
	}

	return now
}

// decodeAttributionExtra decodes an event's extra payload.
func decodeAttributionExtra(t *testing.T, raw []byte) attributionExtra {
	t.Helper()
	var extra attributionExtra
	if err := json.Unmarshal(raw, &extra); err != nil {
		t.Fatalf("decode extra %s: %v", raw, err)
	}

	return extra
}

// startAuditPipeline runs the real audit consumer and the real relay over the
// operator outbox against a topic of this test's own. Both stop when the test
// ends.
func startAuditPipeline(t *testing.T, brokers, ledgerDSN string, pool *sql.DB) {
	t.Helper()
	topic := "audit.attribution-test-" + uuid.NewString()[:8]
	consumerPool := tidbtest.Engine.TiDBPool(t, ledgerDSN)
	consumer, err := auditconsumer.NewTiDBConsumer(
		t.Context(),
		auditadapter.ConsumerConfig{
			Brokers: []string{
				brokers,
			},
			Topic:        topic,
			GroupID:      "tack-attribution-test-" + uuid.NewString()[:8],
			BatchSize:    32,
			PollInterval: attributionPollInterval,
		},
		consumerPool,
	)
	if err != nil {
		t.Fatalf("start the audit consumer: %v", err)
	}

	consumer.Start(t.Context())
	t.Cleanup(func() { _ = consumer.Close() })
	recorder, err := auditadapter.NewKafkaRecorder(auditadapter.KafkaConfig{
		Brokers:        auditadapter.SplitBrokers(brokers),
		Topic:          topic,
		ClientID:       "tack-attribution-test",
		ProduceTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("open the relay producer: %v", err)
	}

	relay, err := tidbaudit.NewTiDBRelay(
		t.Context(),
		audit.RelayConfig{
			Recorder:     recorder,
			FoundationDB: nil,
			PollInterval: attributionPollInterval,
			BatchSize:    64,
		},
		pool,
	)
	if err != nil {
		t.Fatalf("start the relay: %v", err)
	}

	relay.Start(t.Context())
	t.Cleanup(func() { _ = relay.Close() })
}

// waitForLedgerEvents polls audit.events until every event ID is projected,
// and fails with the rows it observed when the deadline passes first.
func waitForLedgerEvents(t *testing.T, pool *sql.DB, eventIDs []string) []ledgerEvent {
	t.Helper()
	placeholders := make([]string, 0, len(eventIDs))

	args := make([]any, 0, len(eventIDs))
	for _, rawID := range eventIDs {
		parsed := uuid.MustParse(rawID)
		placeholders = append(placeholders, "?")
		args = append(args, parsed[:])
	}

	query := "SELECT event_id, actor_kind, actor_id, extra FROM audit.events WHERE event_id IN (" +
		strings.Join(placeholders, ", ") + ")"
	var observed []ledgerEvent
	var lastErr error
	projected := waitFor(
		t,
		attributionDeadline,
		func() bool {
			rows, err := pool.QueryContext(t.Context(), query, args...)
			if err != nil {
				lastErr = err

				return false
			}

			defer func() { _ = rows.Close() }()

			var batch []ledgerEvent

			for rows.Next() {
				var eventID uuid.UUID
				var actorKind int16
				var actorID uuid.UUID
				var extra []byte
				if scanErr := rows.Scan(&eventID, &actorKind, &actorID, &extra); scanErr != nil {
					lastErr = scanErr

					return false
				}

				batch = append(
					batch,
					ledgerEvent{
						EventID:   eventID.String(),
						ActorKind: actorKind,
						ActorID:   actorID,
						Extra:     string(extra),
					},
				)
			}

			if iterErr := rows.Err(); iterErr != nil {
				lastErr = iterErr

				return false
			}

			observed = batch
			lastErr = nil

			return len(observed) == len(eventIDs)
		},
	)
	if !projected {
		t.Fatalf(
			"audit.events contains %d of %d events after %s (last error %v): %+v",
			len(observed),
			len(eventIDs),
			attributionDeadline,
			lastErr,
			observed,
		)
	}

	return observed
}
