//go:build runtimeaudit

package integration_test

import (
	"database/sql"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	"goodkind.io/tack/internal/auditrelay"
	"goodkind.io/tack/testenv"
)

// ledgerStorage stores TiDB size measurements for the audit tables.
type ledgerStorage struct {
	indexBytes      int64
	totalBytes      int64
	eventTableBytes int64
	events          int64
	partTableBytes  int64
	parts           int64
}

// readLedgerStorage returns index and total size sums for the TiDB audit
// tables, plus the total size and row count of audit.events and
// audit.event_parts.
func readLedgerStorage(t *testing.T, admin *sql.DB) ledgerStorage {
	t.Helper()
	var storage ledgerStorage
	err := admin.QueryRowContext(
		t.Context(),
		readTestSQL(t, "runtime_audit_scaling_storage.sql"),
	).Scan(
		&storage.indexBytes,
		&storage.totalBytes,
		&storage.eventTableBytes,
		&storage.events,
		&storage.partTableBytes,
		&storage.parts,
	)
	if err != nil {
		t.Fatalf(
			"Reading the TiDB audit table sizes failed; the storage measurement requires them: %v",
			err,
		)
	}
	return storage
}

// perUnit divides total by count and returns zero when count is zero.
func perUnit(total, count int64) float64 {
	if count == 0 {
		return 0
	}
	return float64(total) / float64(count)
}

// perUnitGrowth divides the byte growth of a table by the rows the run added
// and formats the result for the storage table. It returns "not measured"
// when the byte growth or the added row count is not positive.
func perUnitGrowth(growth, added int64) string {
	if growth <= 0 || added <= 0 {
		return "not measured"
	}
	return strconv.FormatFloat(float64(growth)/float64(added), 'f', 0, 64)
}

// outboxRecordCount counts pending rows in the TiDB operator outbox.
func outboxRecordCount(t *testing.T, admin *sql.DB) int64 {
	t.Helper()
	var records int64
	if err := admin.QueryRowContext(
		t.Context(),
		readTestSQL(t, "runtime_audit_outbox_records.sql"),
	).Scan(
		&records,
	); err != nil {
		t.Fatalf("Counting TiDB operator outbox rows failed: %v", err)
	}
	return records
}

// drainEarlierOutbox relays the TiDB operator outbox records that earlier tests
// in this test binary left to a separate topic, and an audit consumer that
// creates that topic stores them in the ledger. It waits until the outbox is
// empty and returns the number of drained records. The scaling run invokes it
// before the workload, and the measured topic then receives only the records of
// that workload.
func drainEarlierOutbox(t *testing.T, clusterFile string) int64 {
	t.Helper()
	admin := ledgerAdminPool(t)
	earlier := outboxRecordCount(t, admin)
	if earlier == 0 {
		return 0
	}
	topic := "audit.scaling-drain-" + uuid.NewString()[:8]
	startScalingConsumer(t, topic, "tack-scaling-drain-"+uuid.NewString()[:8])
	relayPool := tidbtest.Engine.TiDBPool(t, tidbtest.Engine.TiDB(t))
	opened, err := auditrelay.OpenTiDB(
		t.Context(),
		auditrelay.Config{
			Brokers:               []string{testenv.Kafka(t)},
			Topic:                 topic,
			FDBClusterFile:        clusterFile,
			FDBTransactionTimeout: 5 * time.Second,
			PollInterval:          100 * time.Millisecond,
			BatchSize:             scalingRelayBatch,
		},
		relayPool,
	)
	if err != nil {
		t.Fatalf("Opening a relay for the earlier TiDB outbox records failed: %v", err)
	}
	opened.Relay.Start(t.Context())
	deadline := scalingDeadline()
	remaining := earlier
	for remaining > 0 && clock.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		remaining = outboxRecordCount(t, admin)
	}
	if err := opened.Relay.Close(); err != nil {
		t.Fatalf("Closing the relay for the earlier TiDB outbox records failed: %v", err)
	}
	if remaining > 0 {
		t.Fatalf(
			"The relay did not drain the earlier TiDB outbox records before the deadline: %d of %d remain",
			remaining,
			earlier,
		)
	}
	return earlier
}
