// Package auditrelay builds the relay that the audit-consumer runs. The relay
// reads the FoundationDB and TiDB operator outboxes and produces each
// event to the Kafka audit topic.
package auditrelay

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/adapters/foundationdb"
	auditadapter "goodkind.io/tack/internal/audit"
)

// Config provides the dependencies for the relay.
type Config struct {
	// Brokers lists the Kafka bootstrap brokers.
	Brokers []string
	// Topic is the Kafka audit topic.
	Topic string
	// FDBClusterFile enables the FoundationDB operator outbox reader when its
	// value is nonempty.
	FDBClusterFile string
	// FDBTransactionTimeout limits the duration of each FoundationDB relay
	// transaction, including retries.
	FDBTransactionTimeout time.Duration
	// PollInterval sets the delay between outbox drain attempts.
	PollInterval time.Duration
	// BatchSize limits the number of entries in each outbox read.
	BatchSize int
	// LeaseDuration sets the FoundationDB relay lease duration. OpenTiDB uses
	// DefaultLeaseDuration when the value is not positive.
	LeaseDuration time.Duration `exhaustruct:"optional"`
	// AfterProduce runs after each broker acknowledgment when set. An error stops
	// the batch before the relay deletes the current TiDB row or clears the
	// current FoundationDB batch. Production does not set this test callback.
	AfterProduce func(ctx context.Context, eventID uuid.UUID) error `exhaustruct:"optional"`
	// AfterLeaseAcquired runs when the relay acquires the FoundationDB relay
	// lease after a poll in which it did not hold the lease. Production does not
	// set this test callback.
	AfterLeaseAcquired func(ctx context.Context) `exhaustruct:"optional"`
}

// DefaultLeaseDuration sets the FoundationDB relay lease duration when
// Config.LeaseDuration is not positive.
const DefaultLeaseDuration = 10 * time.Second

// Opened contains an initialized Relay (*audit.Relay) and the Kafka Recorder
// that Relay uses. The caller starts Relay and later closes Relay, which also
// closes Recorder.
type Opened struct {
	// Relay drains both operator outboxes.
	Relay *audit.Relay
	// Recorder produces the relayed events to Kafka.
	Recorder *auditadapter.KafkaRecorder
}

type foundationDBOutbox struct {
	store *foundationdb.LeasedOpsOutbox
}

func (s foundationDBOutbox) HoldRelayLease(ctx context.Context) (bool, error) {
	held, err := s.store.Hold(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.relay_lease_hold_failed",
			slog.String("err", err.Error()),
		)

		return false, fmt.Errorf("acquire or renew the FoundationDB relay lease: %w", err)
	}

	return held, nil
}

func (s foundationDBOutbox) ReleaseRelayLease(ctx context.Context) error {
	if err := s.store.Release(ctx); err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.relay_lease_release_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("release the FoundationDB relay lease: %w", err)
	}

	return nil
}

func (s foundationDBOutbox) ReadOutboxFrom(
	ctx context.Context,
	mark []byte,
	limit int,
) ([]audit.RelayOutboxEntry, error) {
	entries, err := s.store.ReadOutboxFrom(ctx, mark, limit)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.relay_fdb_read_failed",
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read FoundationDB relay outbox: %w", err)
	}

	out := make([]audit.RelayOutboxEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(
			out,
			audit.RelayOutboxEntry{
				Mark:          entry.Mark,
				Event:         entry.Event,
				CommitVersion: entry.CommitVersion,
			},
		)
	}

	return out, nil
}

func (s foundationDBOutbox) ClearThrough(ctx context.Context, mark []byte) error {
	if err := s.store.ClearThrough(ctx, mark); err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.relay_fdb_clear_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("clear FoundationDB relay outbox: %w", err)
	}

	return nil
}

func (s foundationDBOutbox) ClearThroughPublished(
	ctx context.Context,
	mark []byte,
	reads []audit.PublishedRead,
) error {
	if err := s.store.ClearThroughPublished(ctx, mark, reads); err != nil {
		slog.ErrorContext(
			ctx,
			"audit_consumer.relay_fdb_clear_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("clear FoundationDB relay outbox and mark reads published: %w", err)
	}

	return nil
}

func openFoundationDBOutbox(cfg Config) (foundationDBOutbox, error) {
	stores, err := foundationdb.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout)
	if err != nil {
		slog.Error("audit.relay_fdb_open_failed", slog.Any("err", err))

		return foundationDBOutbox{}, fmt.Errorf("open FoundationDB outbox: %w", err)
	}

	leaseDuration := cfg.LeaseDuration
	if leaseDuration <= 0 {
		leaseDuration = DefaultLeaseDuration
	}

	return foundationDBOutbox{store: stores.OpsOutbox.Leased(uuid.New(), leaseDuration)}, nil
}

func newRelayRecorder(cfg Config) (*auditadapter.KafkaRecorder, error) {
	recorder, err := auditadapter.NewKafkaRecorder(auditadapter.KafkaConfig{
		Brokers:        cfg.Brokers,
		Topic:          cfg.Topic,
		ClientID:       "tack-audit-relay",
		ProduceTimeout: 0,
	})
	if err != nil {
		slog.Error("audit.relay_kafka_open_failed", slog.Any("err", err))

		return nil, fmt.Errorf("open Kafka relay recorder: %w", err)
	}

	return recorder, nil
}
