package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
)

func TestTiDBLedgerCommitsIdentityHeadAndOffsetTogether(t *testing.T) {
	dsn := os.Getenv("TACK_TIDB_TEST_DSN")
	if dsn == "" || testing.Short() {
		t.Skip("set TACK_TIDB_TEST_DSN to a disposable TiDB database with Tack migrations")
	}

	pool, err := sql.Open("mysql", dsn)
	requireTiDBSuccess(t, err)
	t.Cleanup(func() { requireTiDBSuccess(t, pool.Close()) })

	ctx := t.Context()
	organizationID, group := uuid.New(), uuid.NewString()
	partition := coreaudit.TopicPartition{Topic: "audit-fixture", Partition: 0}
	first := tiDBTestEvent(organizationID)
	second := first
	second.EventID = tiDBSameShardID(first)
	t.Cleanup(func() {
		cleanup := context.Background()
		_, deleteErr := pool.ExecContext(
			cleanup,
			"DELETE FROM audit.chain_heads WHERE org_id = ?",
			organizationID[:],
		)
		requireTiDBSuccess(t, deleteErr)
		_, deleteErr = pool.ExecContext(
			cleanup,
			"DELETE FROM audit.events WHERE org_id = ?",
			organizationID[:],
		)
		requireTiDBSuccess(t, deleteErr)
		_, deleteErr = pool.ExecContext(
			cleanup,
			"DELETE FROM audit.projected_events WHERE event_id IN (?, ?)",
			first.EventID[:],
			second.EventID[:],
		)
		requireTiDBSuccess(t, deleteErr)
		_, deleteErr = pool.ExecContext(
			cleanup,
			"DELETE FROM audit.consumer_offsets WHERE consumer_group = ?",
			group,
		)
		requireTiDBSuccess(t, deleteErr)
	})

	store := &tiDBDeliveryStore{pool: pool, group: group}
	consumer := &Consumer{store: store}
	firstRecord := tiDBTestRecord(t, first, partition, 0)
	secondRecord := tiDBTestRecord(t, second, partition, 1)
	gapRecord := tiDBTestRecord(t, second, partition, 3)

	err = consumer.projectBatch(ctx, partition, []*kgo.Record{firstRecord, gapRecord})
	if err == nil || !strings.Contains(err.Error(), "missing offset 1") {
		t.Fatalf("project a batch with a gap: %v", err)
	}

	var headCount int
	requireTiDBSuccess(
		t,
		pool.QueryRowContext(
			ctx,
			"SELECT COUNT(*) FROM audit.chain_heads WHERE org_id = ?",
			organizationID[:],
		).Scan(
			&headCount,
		),
	)
	if headCount != 0 {
		t.Fatalf("failed batch saved %d chain heads", headCount)
	}

	requireTiDBSuccess(
		t,
		consumer.projectBatch(ctx, partition, []*kgo.Record{firstRecord, secondRecord}),
	)
	retry := tiDBTestRecord(t, second, partition, 2)
	requireTiDBSuccess(t, consumer.projectBatch(ctx, partition, []*kgo.Record{retry}))

	var sequence, position int64
	requireTiDBSuccess(
		t,
		pool.QueryRowContext(
			ctx,
			"SELECT last_seq FROM audit.chain_heads WHERE org_id = ?",
			organizationID[:],
		).Scan(
			&sequence,
		),
	)
	requireTiDBSuccess(
		t,
		pool.QueryRowContext(
			ctx,
			"SELECT `offset` FROM audit.consumer_offsets WHERE consumer_group = ?",
			group,
		).Scan(
			&position,
		),
	)
	if sequence != 2 || position != 3 {
		t.Fatalf("TiDB chain sequence = %d, Kafka position = %d, want 2 and 3", sequence, position)
	}

	assigned, err := assignedDeliveryOffsets(store)(
		ctx,
		assignedOffsets{
			partition.Topic: {partition.Partition: kgo.NewOffset().At(99)},
		},
	)
	requireTiDBSuccess(t, err)
	if got, want := assigned[partition.Topic][partition.Partition], kgo.NoResetOffset().At(
		3,
	); got != want {
		t.Fatalf("Kafka assigned offset = %v, want %v", got, want)
	}

	requireTiDBSuccess(t, VerifyTiDBChains(ctx, pool))
	verifyTiDBReader(t, pool, first)
}

func requireTiDBSuccess(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func tiDBSameShardID(event coreaudit.Event) uuid.UUID {
	shard := coreaudit.ShardOf(event.Actor.ID, event.EventID)
	next := event.EventID

	for range 256 {
		next[0]++

		for i := range 256 {
			next[1] = byte(i)
			if next != event.EventID && coreaudit.ShardOf(event.Actor.ID, next) == shard {
				return next
			}
		}
	}

	panic("TiDB test fixture failed to find a second event on the same shard")
}

func tiDBTestEvent(organizationID uuid.UUID) coreaudit.Event {
	var event coreaudit.Event
	event.EventID = uuid.New()
	event.Actor.Type = coreaudit.ActorUser
	event.Actor.ID = uuid.New()
	event.Entity.Type = "node"
	event.Entity.ID = uuid.New()
	event.Context.OrgID = organizationID
	event.Context.Source = coreaudit.SourceMCP
	event.Context.RequestID = "fixture-request"
	event.Context.TraceID = "fixture-trace"
	event.Verb = "fixture.created"
	event.OccurredAt = time.Date(2026, 11, 28, 1, 2, 3, 456789123, time.UTC)

	return event
}

func tiDBTestRecord(
	t *testing.T,
	event coreaudit.Event,
	partition coreaudit.TopicPartition,
	offset int64,
) *kgo.Record {
	t.Helper()
	payload, err := json.Marshal(event)
	requireTiDBSuccess(t, err)
	record := &kgo.Record{}
	record.Topic = partition.Topic
	record.Partition = partition.Partition
	record.Offset = offset
	record.Value = payload

	return record
}
