package audit

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

func newBufferedForTest(
	t *testing.T,
	cluster *kfake.Cluster,
	outbox *memoryOutbox,
	cfg coreaudit.BufferedConfig,
) *coreaudit.BufferedRecorder {
	t.Helper()
	inner := &coreaudit.SpillRecorder{Primary: newKafkaRecorderForTest(t, cluster), Spill: outbox}
	buffered := coreaudit.NewBufferedRecorder(context.Background(), inner, outbox, cfg)
	t.Cleanup(func() { _ = buffered.Close() })

	return buffered
}

// TestBufferedRecordDefersReadsAndSynchronizesChanges checks that read events do
// not synchronously produce on the request while state changes produce once.
func TestBufferedRecordDefersReadsAndSynchronizesChanges(t *testing.T) {
	cluster := newFakeCluster(t)
	outbox := &memoryOutbox{}
	buffered := newBufferedForTest(
		t,
		cluster,
		outbox,
		coreaudit.BufferedConfig{Capacity: 0, BatchSize: 0, FlushInterval: 50 * time.Millisecond},
	)
	ctx, counts := telemetry.WithRequestPath(context.Background())

	const reads = 20
	for i := range reads {
		if err := buffered.Record(ctx, makeEvent("read-"+string(rune('a'+i)))); err != nil {
			t.Fatalf("record read %d: %v", i, err)
		}
	}

	if got := counts.Counts().SyncProduces; got != 0 {
		t.Fatalf("reads cost %d synchronous produces, want 0", got)
	}

	if err := buffered.Record(ctx, spillTestEvent()); err != nil {
		t.Fatalf("record state change: %v", err)
	}

	if got := counts.Counts().SyncProduces; got != 1 {
		t.Fatalf("a state change cost %d synchronous produces, want 1", got)
	}

	if records := consumeRecords(t, cluster.ListenAddrs(), testKafkaTopic, reads+1); len(
		records,
	) != reads+1 {
		t.Fatalf("broker stored %d records, want %d", len(records), reads+1)
	}

	if outbox.count() != 0 {
		t.Fatalf("outbox stored %d events while the broker answered", outbox.count())
	}
}

// TestBufferedFlushSpillsWhatTheBrokerRefuses checks that the outbox stores
// every event in a refused batch for later relay publication.
func TestBufferedFlushSpillsWhatTheBrokerRefuses(t *testing.T) {
	cluster := newFakeCluster(t)
	stop := refuseProduce(cluster)
	t.Cleanup(stop)
	outbox := &memoryOutbox{}
	buffered := newBufferedForTest(
		t,
		cluster,
		outbox,
		coreaudit.BufferedConfig{Capacity: 0, BatchSize: 0, FlushInterval: 50 * time.Millisecond},
	)

	const reads = 5
	for i := range reads {
		if err := buffered.Record(
			context.Background(),
			makeEvent("refused-"+string(rune('a'+i))),
		); err != nil {
			t.Fatalf("record: %v", err)
		}
	}

	waitUntil(
		t,
		10*time.Second,
		"outbox did not store refused reads",
		func() bool {
			return outbox.count() == reads
		},
	)
}

// TestBufferedCloseDrainsTheQueue checks that the broker stores all queued
// events before Close returns.
func TestBufferedCloseDrainsTheQueue(t *testing.T) {
	cluster := newFakeCluster(t)
	outbox := &memoryOutbox{}
	inner := &coreaudit.SpillRecorder{Primary: newKafkaRecorderForTest(t, cluster), Spill: outbox}
	buffered := coreaudit.NewBufferedRecorder(
		context.Background(),
		inner,
		outbox,
		coreaudit.BufferedConfig{Capacity: 0, BatchSize: 1000, FlushInterval: time.Hour},
	)

	const reads = 30
	for i := range reads {
		if err := buffered.Record(
			context.Background(),
			makeEvent("queued-"+string(rune('a'+i))),
		); err != nil {
			t.Fatalf("record: %v", err)
		}
	}

	if err := buffered.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if records := consumeRecords(t, cluster.ListenAddrs(), testKafkaTopic, reads); len(
		records,
	) != reads {
		t.Fatalf("broker stored %d records after Close, want %d", len(records), reads)
	}
}

// waitUntil polls until condition returns true or the deadline expires.
func waitUntil(t *testing.T, limit time.Duration, failure string, condition func() bool) {
	t.Helper()
	deadline := time.After(limit)

	for !condition() {
		select {
		case <-deadline:
			t.Fatal(failure)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
