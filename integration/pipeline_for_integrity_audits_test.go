package integration_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"

	auditadapter "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	auditconsumer "goodkind.io/tack/audit-consumer"
	"goodkind.io/tack/audit-consumer/auditrelay"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/testenv"
)

const (
	// nodeAuditDeadline limits each wait for the relay and consumer.
	nodeAuditDeadline = 90 * time.Second
	// nodeAuditPollInterval sets the polling interval for the relay and
	// consumer.
	nodeAuditPollInterval = 100 * time.Millisecond
	// nodeAuditTransactionTimeout limits the duration of each FoundationDB
	// transaction that the test and relay run.
	nodeAuditTransactionTimeout = 10 * time.Second
)

// nodeAuditLedger provides a test audit pipeline with the production TiDB
// relay, both operator outboxes, a dedicated Kafka topic, and the TiDB audit
// consumer. Its ledger login inherits only tack_audit_reader.
type nodeAuditLedger struct {
	cfg      *config.Config
	adminDSN string
	admin    *sql.DB
	reader   *tidbaudit.Reader
}

// startNodeAuditLedger starts the TiDB audit consumer and the production relay
// from auditrelay.OpenTiDB. Both stop when the test ends.
func startNodeAuditLedger(t *testing.T) *nodeAuditLedger {
	t.Helper()
	tidbDSN := tidbtest.Engine.TiDB(t)
	t.Setenv("DATABASE_URL", tidbDSN)
	t.Setenv("FDB_CLUSTER_FILE", testenv.FoundationDB(t))
	brokers := testenv.Kafka(t)
	admin := tidbtest.Engine.TiDBPool(t, tidbDSN)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cfg.AuditReaderDSN = roleLoginDSN(t, admin, tidbDSN, "tack_audit_reader")
	cfg.AuditKafkaBrokers = brokers
	cfg.AuditKafkaTopic = "audit.node-integrity-test-" + uuid.NewString()[:8]
	consumer, err := auditconsumer.NewTiDBConsumer(
		t.Context(),
		auditadapter.ConsumerConfig{
			Brokers: []string{
				brokers,
			},
			Topic:        cfg.AuditKafkaTopic,
			GroupID:      "tack-node-integrity-test-" + uuid.NewString()[:8],
			BatchSize:    32,
			PollInterval: nodeAuditPollInterval,
		},
		admin,
	)
	if err != nil {
		t.Fatalf("start the audit consumer: %v", err)
	}

	consumer.Start(t.Context())
	t.Cleanup(func() { _ = consumer.Close() })
	opened, err := auditrelay.OpenTiDB(
		t.Context(),
		auditrelay.Config{
			Brokers:               []string{brokers},
			Topic:                 cfg.AuditKafkaTopic,
			FDBClusterFile:        testenv.FoundationDB(t),
			FDBTransactionTimeout: nodeAuditTransactionTimeout,
			PollInterval:          nodeAuditPollInterval,
			BatchSize:             64,
		},
		admin,
	)
	if err != nil {
		t.Fatalf("open the audit relay: %v", err)
	}

	opened.Relay.Start(t.Context())
	t.Cleanup(func() { _ = opened.Relay.Close() })

	readerPool := tidbtest.Engine.TiDBPool(t, cfg.AuditReaderDSN)
	reader, err := tidbaudit.NewTiDBReader(t.Context(), readerPool)
	if err != nil {
		t.Fatalf("open the ledger reader: %v", err)
	}

	t.Cleanup(reader.Close)

	return &nodeAuditLedger{cfg: cfg, adminDSN: tidbDSN, admin: admin, reader: reader}
}

// entityRows reads ledger rows for entityID through Reader.QueryPage. It polls
// until it finds at least want rows with the action verb, then returns those
// rows. The audit query command uses the same read operation.
func (l *nodeAuditLedger) entityRows(
	t *testing.T,
	orgID uuid.UUID,
	entityID uuid.UUID,
	verb audit.Verb,
	want int,
) []audit.Row {
	t.Helper()
	deadline := clock.Now().Add(nodeAuditDeadline)

	for {
		page, err := l.reader.QueryPage(
			t.Context(),
			audit.QueryFilter{
				OrgID:     orgID,
				Oldest:    clock.Now().Add(-time.Hour),
				Latest:    clock.Now().Add(time.Hour),
				Action:    string(verb),
				ActorID:   uuid.Nil,
				EntityID:  entityID,
				RequestID: "",
				TraceID:   "",
				Limit:     0,
			},
			"",
		)
		if err == nil && len(page.Rows) >= want {
			return page.Rows
		}

		if clock.Now().After(deadline) {
			t.Fatalf(
				"ledger rows of %s for %s after %s = %+v (error %v), want %d",
				verb,
				entityID,
				nodeAuditDeadline,
				page.Rows,
				err,
				want,
			)
		}

		time.Sleep(nodeAuditPollInterval)
	}
}
