package audit

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

// gatedRecorder waits for release before calling the real recorder. It
// simulates a slow broker without blocking the test's Kafka consumer.
type gatedRecorder struct {
	inner   *coreaudit.SpillRecorder
	started chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func newGatedRecorder(inner *coreaudit.SpillRecorder) *gatedRecorder {
	return &gatedRecorder{
		inner:   inner,
		started: make(chan struct{}, 1),
		gate:    make(chan struct{}),
		once:    sync.Once{},
	}
}

func (g *gatedRecorder) release() { g.once.Do(func() { close(g.gate) }) }

func (g *gatedRecorder) Record(ctx context.Context, ev coreaudit.Event) error {
	<-g.gate

	return g.inner.Record(ctx, ev)
}

func (g *gatedRecorder) RecordBatch(
	ctx context.Context,
	events []coreaudit.Event,
) ([]coreaudit.Event, error) {
	select {
	case g.started <- struct{}{}:
	case <-g.gate:
	}

	<-g.gate

	return g.inner.RecordBatch(ctx, events)
}

func (g *gatedRecorder) Close() error { return g.inner.Close() }

// TestBufferedRecordAppendsOverflowToOutbox checks immediate durable storage
// of a full queue's overflow while broker delivery waits.
func TestBufferedRecordAppendsOverflowToOutbox(t *testing.T) {
	cluster := newFakeCluster(t)
	outbox := &memoryOutbox{}
	gated := newGatedRecorder(&coreaudit.SpillRecorder{
		Primary: newKafkaRecorderForTest(t, cluster),
		Spill:   outbox,
	})
	buffered := coreaudit.NewBufferedRecorder(
		context.Background(),
		gated,
		outbox,
		coreaudit.BufferedConfig{Capacity: 1, BatchSize: 1, FlushInterval: time.Hour},
	)
	t.Cleanup(func() { gated.release(); _ = buffered.Close() })

	// The flusher waits on the first delivery. The second event fills the
	// queue, and the third must append to the outbox.
	first := makeEvent("held-first")
	if err := buffered.Record(context.Background(), first); err != nil {
		t.Fatalf("record first: %v", err)
	}

	select {
	case <-gated.started:
	case <-t.Context().Done():
		t.Fatal("the flusher never took the first event")
	}

	if err := buffered.Record(context.Background(), makeEvent("held-second")); err != nil {
		t.Fatalf("record second: %v", err)
	}

	overflow := makeEvent("overflow")
	overflow.EventID = uuid.Must(uuid.NewV7())
	start := time.Now()
	if err := buffered.Record(context.Background(), overflow); err != nil {
		t.Fatalf("record overflow: %v", err)
	}

	if took := time.Since(start); took > time.Second {
		t.Fatalf("the overflowing record waited %s on a held delivery", took)
	}

	if outbox.count() != 1 {
		t.Fatalf("outbox stored %d events, want the one overflowed event", outbox.count())
	}

	var stored coreaudit.Event
	if err := json.Unmarshal(outbox.entries[0], &stored); err != nil {
		t.Fatalf("decode the overflowed event: %v", err)
	}

	if stored.EventID != overflow.EventID {
		t.Fatalf("outbox stored event %s, want the overflowed %s", stored.EventID, overflow.EventID)
	}

	// Release delivery and require both queued events on the broker.
	gated.release()
	if records := consumeRecords(t, cluster.ListenAddrs(), testKafkaTopic, 2); len(records) != 2 {
		t.Fatalf("broker stored %d records after release, want 2", len(records))
	}
}
