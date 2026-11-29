package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestTiDBLedgerCommitsIdentityHeadAndOffsetTogether(t *testing.T) {
	dsn := os.Getenv("TACK_TIDB_TEST_DSN")
	if dsn == "" {
		t.Skip("set TACK_TIDB_TEST_DSN to a disposable TiDB database with Tack migrations")
	}
	pool, err := sql.Open("mysql", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })

	ctx := t.Context()
	organizationID, group := uuid.New(), uuid.NewString()
	partition := topicPartition{Topic: "audit-fixture", Partition: 0}
	first := tiDBTestEvent(organizationID)
	second := first
	second.EventID = tiDBSameShardID(first)
	t.Cleanup(func() {
		cleanup := context.Background()
		_, deleteErr := pool.ExecContext(cleanup, "DELETE FROM audit.chain_heads WHERE org_id = ?", organizationID[:])
		require.NoError(t, deleteErr)
		_, deleteErr = pool.ExecContext(cleanup, "DELETE FROM audit.events WHERE org_id = ?", organizationID[:])
		require.NoError(t, deleteErr)
		_, deleteErr = pool.ExecContext(cleanup, "DELETE FROM audit.projected_events WHERE event_id IN (?, ?)",
			first.EventID[:], second.EventID[:])
		require.NoError(t, deleteErr)
		_, deleteErr = pool.ExecContext(cleanup, "DELETE FROM audit.consumer_offsets WHERE consumer_group = ?", group)
		require.NoError(t, deleteErr)
	})

	consumer := &Consumer{}
	consumer.cfg.GroupID = group
	consumer.tidbpool = pool
	firstRecord := tiDBTestRecord(t, first, partition, 0)
	secondRecord := tiDBTestRecord(t, second, partition, 1)
	gapRecord := tiDBTestRecord(t, second, partition, 3)

	require.ErrorContains(t, consumer.projectBatch(ctx, partition, []*kgo.Record{firstRecord, gapRecord}), "missing offset 1")
	var headCount int
	require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.chain_heads WHERE org_id = ?", organizationID[:]).Scan(&headCount))
	require.Zero(t, headCount)

	require.NoError(t, consumer.projectBatch(ctx, partition, []*kgo.Record{firstRecord, secondRecord}))
	retry := tiDBTestRecord(t, second, partition, 2)
	require.NoError(t, consumer.projectBatch(ctx, partition, []*kgo.Record{retry}))

	var sequence, position int64
	require.NoError(t, pool.QueryRowContext(ctx, "SELECT last_seq FROM audit.chain_heads WHERE org_id = ?", organizationID[:]).Scan(&sequence))
	require.EqualValues(t, 2, sequence)
	require.NoError(t, pool.QueryRowContext(ctx, "SELECT `offset` FROM audit.consumer_offsets WHERE consumer_group = ?", group).Scan(&position))
	require.EqualValues(t, 3, position)
	assigned, err := tiDBAssignedOffsets(pool, group)(ctx, assignedOffsets{
		partition.Topic: {partition.Partition: kgo.NewOffset().At(99)},
	})
	require.NoError(t, err)
	require.Equal(t, kgo.NoResetOffset().At(3), assigned[partition.Topic][partition.Partition])
	require.NoError(t, VerifyTiDBChains(ctx, pool))
}

func tiDBSameShardID(event Event) uuid.UUID {
	shard := shardOf(event.Actor.ID, event.EventID)
	next := event.EventID
	for range 256 {
		next[0]++
		for i := range 256 {
			next[1] = byte(i)
			if next != event.EventID && shardOf(event.Actor.ID, next) == shard {
				return next
			}
		}
	}
	panic("TiDB test fixture failed to find a second event on the same shard")
}

func tiDBTestEvent(organizationID uuid.UUID) Event {
	var event Event
	event.EventID = uuid.New()
	event.Actor.Type = ActorUser
	event.Actor.ID = uuid.New()
	event.Entity.Type = "node"
	event.Entity.ID = uuid.New()
	event.Context.OrgID = organizationID
	event.Context.Source = SourceMCP
	event.Verb = "fixture.created"
	event.OccurredAt = time.Date(2026, 11, 28, 1, 2, 3, 456789123, time.UTC)
	return event
}

func tiDBTestRecord(t *testing.T, event Event, partition topicPartition, offset int64) *kgo.Record {
	t.Helper()
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	record := &kgo.Record{}
	record.Topic = partition.Topic
	record.Partition = partition.Partition
	record.Offset = offset
	record.Value = payload
	return record
}
