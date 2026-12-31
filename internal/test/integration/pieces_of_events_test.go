package integration_test

import (
	"context"
	"database/sql"
	_ "embed"
	"testing"
	"time"

	"github.com/google/uuid"

	auditadapter "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	auditconsumer "goodkind.io/tack/audit-consumer"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/testenv"
)

var (
	// eventRowsQuery counts ledger rows for one event ID.
	//go:embed testdata/runtime_audit_event_rows.sql
	eventRowsQuery string
	// outboxRowsQuery counts TiDB pending_events rows for one event ID.
	//go:embed testdata/runtime_audit_outbox_rows.sql
	outboxRowsQuery string
)

// partsPipeline groups a test topic, consumer group, broker address,
// ledger connection string, admin pool, and reader.
type partsPipeline struct {
	topic   string
	group   string
	brokers string
	ledger  string
	admin   *sql.DB
	reader  *tidbaudit.Reader
}

// newPartsPipeline creates a unique topic and consumer group and opens
// TiDB ledger connections with test cleanup.
func newPartsPipeline(t *testing.T) partsPipeline {
	t.Helper()
	tidbDSN := tidbtest.Engine.TiDB(t)
	admin := tidbtest.Engine.TiDBPool(t, tidbDSN)
	readerPool := tidbtest.Engine.TiDBPool(t, tidbDSN)
	reader, err := tidbaudit.NewTiDBReader(t.Context(), readerPool)
	if err != nil {
		t.Fatalf("open the audit reader: %v", err)
	}

	t.Cleanup(reader.Close)
	suffix := uuid.NewString()[:8]

	return partsPipeline{
		topic:   "audit.parts-test-" + suffix,
		group:   "tack-parts-test-" + suffix,
		brokers: testenv.Kafka(t),
		ledger:  tidbDSN,
		admin:   admin,
		reader:  reader,
	}
}

// stack returns a runtimeAuditStack view of the topic, admin pool, and reader.
func (p partsPipeline) stack() runtimeAuditStack {
	return runtimeAuditStack{topic: p.topic, admin: p.admin, reader: p.reader, recorder: nil}
}

// startConsumer starts the production TiDB consumer for the test topic and
// group and registers cleanup.
func (p partsPipeline) startConsumer(t *testing.T) *auditadapter.Consumer {
	t.Helper()
	consumer, err := auditconsumer.NewTiDBConsumer(
		t.Context(),
		auditadapter.ConsumerConfig{
			Brokers:      []string{p.brokers},
			Topic:        p.topic,
			GroupID:      p.group,
			BatchSize:    32,
			PollInterval: 100 * time.Millisecond,
		},
		p.admin,
	)
	if err != nil {
		t.Fatalf("start the audit consumer: %v", err)
	}

	consumer.Start(t.Context())
	t.Cleanup(func() { _ = consumer.Close() })

	return consumer
}

// startRelay starts the production TiDB relay with the given AfterProduce hook
// and registers cleanup.
func (p partsPipeline) startRelay(
	t *testing.T,
	afterProduce func(context.Context, uuid.UUID) error,
) *audit.Relay {
	t.Helper()
	recorder, err := auditadapter.NewKafkaRecorder(auditadapter.KafkaConfig{
		Brokers: []string{
			p.brokers,
		},
		Topic:          p.topic,
		ClientID:       "tack-parts-test",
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
			PollInterval: 100 * time.Millisecond,
			BatchSize:    64,
			AfterProduce: afterProduce,
		},
		p.admin,
	)
	if err != nil {
		t.Fatalf("open the relay: %v", err)
	}

	relay.Start(t.Context())
	t.Cleanup(func() { _ = relay.Close() })

	return relay
}

// waitForConsumed waits until the consumer group's committed offsets match
// the topic high-water marks, which mark the end of each partition.
func (p partsPipeline) waitForConsumed(t *testing.T) {
	t.Helper()
	waitFor(
		t,
		"consumption of every record",
		func() bool {
			return topicConsumed(t, p.reader, p.brokers, p.topic, p.group)
		},
	)
}

// waitFor polls a condition and fails the test if the deadline expires.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := clock.Now().Add(runtimeAuditDeadline)

	for !done() {
		if clock.Now().After(deadline) {
			t.Fatalf("%s did not happen within %s", what, runtimeAuditDeadline)
		}

		time.Sleep(200 * time.Millisecond)
	}
}

// count runs the count query for one event through the pipeline's admin pool.
func (p partsPipeline) count(t *testing.T, query string, eventID uuid.UUID) int64 {
	t.Helper()

	return countRows(t, p.admin, query, eventID)
}

// countRows runs a count query with one event ID (as BINARY(16)) and returns the row count.
func countRows(t *testing.T, pool *sql.DB, query string, eventID uuid.UUID) int64 {
	t.Helper()
	var total int64
	if err := pool.QueryRowContext(t.Context(), query, eventID[:]).Scan(&total); err != nil {
		t.Fatalf("count with %q: %v", query, err)
	}

	return total
}
