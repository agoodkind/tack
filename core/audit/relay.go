package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	errRelayRecorderRequired = errors.New("recorder required")
	errRelayTiDBRequired     = errors.New("TiDB outbox required")
)

// relayDrainGrace bounds how long Close waits for a drain already in flight.
// It is shorter than the audit-consumer's own thirty-second shutdown budget
// so a stuck database cannot consume the whole window.
const relayDrainGrace = 10 * time.Second

// RelayOutboxEntry is one FoundationDB operator-command audit event waiting
// for delivery.
type RelayOutboxEntry struct {
	// Mark is the raw versionstamped key that orders the entry.
	Mark []byte
	// Event is the raw JSON audit event payload.
	Event json.RawMessage
	// CommitVersion is the versionstamp in Mark as hexadecimal text.
	CommitVersion string
}

// FoundationDBOutbox reads and clears FoundationDB operator-command events.
type FoundationDBOutbox interface {
	ReadOutboxFrom(ctx context.Context, mark []byte, limit int) ([]RelayOutboxEntry, error)
	ClearThrough(ctx context.Context, mark []byte) error
}

// RelayConfig collects the relay's Kafka, outbox, and polling dependencies.
type RelayConfig struct {
	// Recorder produces events to Kafka.
	Recorder RelayRecorder
	// FoundationDB reads the FoundationDB operator outbox when enabled. A nil
	// value disables that side and leaves only the TiDB drain running.
	FoundationDB FoundationDBOutbox
	// PollInterval controls the delay between outbox drain attempts.
	PollInterval time.Duration
	// BatchSize limits each outbox read.
	BatchSize int
	// AfterProduce optionally runs with the event ID after each broker
	// acknowledgment. An error stops the current batch before the relay deletes
	// its current TiDB row or clears any FoundationDB entry in that batch. Tests
	// use it to interrupt delivery before outbox removal; production does not
	// set it.
	AfterProduce func(ctx context.Context, eventID uuid.UUID) error //exhaustruct:optional
	// AfterLeaseAcquired optionally runs when the relay acquires the
	// FoundationDB relay lease after a poll in which it did not hold the lease.
	// Tests use it to count lease takeovers; production does not set it.
	AfterLeaseAcquired func(ctx context.Context) //exhaustruct:optional
}

// Relay drains operator-command audit events from both outboxes to Kafka.
type Relay struct {
	recorder     RelayRecorder
	tidb         PendingOutbox
	startGroup   int16
	foundationDB FoundationDBOutbox
	pollInterval time.Duration
	batchSize    int
	afterProduce func(ctx context.Context, eventID uuid.UUID) error
	afterLease   func(ctx context.Context)
	stop         chan struct{}
	stopped      chan struct{}
	once         sync.Once
}

// NewRelay publishes pending events and optional FoundationDB entries.
//
// The relay supplies the pending events to the recorder.
//
//	outbox -> recorder
func NewRelay(cfg RelayConfig, tidb PendingOutbox, startGroup int16) (*Relay, error) {
	if cfg.Recorder == nil {
		slog.Error(
			"audit.relay.recorder_missing",
			slog.String("err", errRelayRecorderRequired.Error()),
		)

		return nil, fmt.Errorf("new audit relay: %w", errRelayRecorderRequired)
	}

	if tidb == nil {
		slog.Error("audit.relay.tidb_missing", slog.String("err", errRelayTiDBRequired.Error()))

		return nil, fmt.Errorf("new audit relay: %w", errRelayTiDBRequired)
	}

	if cfg.PollInterval <= 0 {
		const defaultPollInterval = 250 * time.Millisecond
		cfg.PollInterval = defaultPollInterval
	}

	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 256
	}

	return &Relay{
		recorder:     cfg.Recorder,
		tidb:         tidb,
		startGroup:   startGroup,
		foundationDB: cfg.FoundationDB,
		pollInterval: cfg.PollInterval,
		batchSize:    cfg.BatchSize,
		afterProduce: cfg.AfterProduce,
		afterLease:   cfg.AfterLeaseAcquired,
		stop:         make(chan struct{}),
		stopped:      make(chan struct{}),
		once:         sync.Once{},
	}, nil
}

// Start runs the TiDB and optional FoundationDB drain loops.
//
// Each enabled store drains independently.
//
//	TiDB -> recorder
//	FoundationDB -> recorder
func (r *Relay) Start(ctx context.Context) {
	var workers sync.WaitGroup
	workers.Go(func() {
		r.tiDBLoop(ctx)
	})
	if r.foundationDB != nil {
		workers.Go(func() {
			r.foundationDBLoop(ctx)
		})
	}

	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.ErrorContext(
					ctx,
					"audit.relay.wait_panic",
					slog.Any("panic", recovered),
					slog.String("err", fmt.Sprintf("%v", recovered)),
				)
			}
		}()
		workers.Wait()
		close(r.stopped)
	}()
}

// Close stops the drain loops and closes the recorder when it supports
// Close.
//
// It waits at most relayDrainGrace for active database calls, which use
// their clients' own timeouts. After that deadline it logs a warning and
// continues shutdown. Undelivered events remain in their outboxes for a
// later run. Close attempts to release a supported FoundationDB relay lease
// after the loops stop or the wait expires.
//
//	stop loops -> close recorder
func (r *Relay) Close() error {
	r.once.Do(func() { close(r.stop) })
	timer := time.NewTimer(relayDrainGrace)
	defer timer.Stop()
	select {
	case <-r.stopped:
	case <-timer.C:
		slog.Warn("audit.relay.drain_timeout", slog.Duration("waited", relayDrainGrace))
	}

	r.releaseLease()
	closer, ok := r.recorder.(interface{ Close() error })
	if !ok {
		return nil
	}

	if err := closer.Close(); err != nil {
		slog.Error("audit.relay.recorder_close_failed", slog.String("err", err.Error()))

		return fmt.Errorf("close audit relay recorder: %w", err)
	}

	return nil
}
