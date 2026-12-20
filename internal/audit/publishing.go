package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// errRelayStopped signals that AfterProduce stopped the current batch after a
// broker acknowledgment.
var errRelayStopped = errors.New("relay stopped after broker acknowledgment")

type tiDBRelayOutbox struct {
	pool       *sql.DB
	startGroup int16
}

// NewTiDBRelay creates an audit relay that uses TiDB for pending events.
//
// The caller retains the publisher pool. The relay also reads the configured
// FoundationDB outbox.
//
// For example, when Start processes pending events A and B in one group:
//   - If Kafka acknowledges A and rejects B, the relay deletes A and leaves B
//     pending when the database transaction commits.
//   - If that commit fails, both events remain pending and a later attempt can
//     publish A again.
func NewTiDBRelay(ctx context.Context, cfg RelayConfig, pool *sql.DB) (*Relay, error) {
	if err := pool.PingContext(ctx); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("connect TiDB audit publisher: %w", err))
	}

	if _, ok := cfg.Recorder.(messageProducer); !ok {
		return nil, errRelayMessageProducer
	}

	var start [1]byte
	_, _ = rand.Read(start[:])

	return newRelay(cfg, &tiDBRelayOutbox{pool: pool, startGroup: int16(start[0])})
}

func (r *Relay) tiDBLoop(ctx context.Context) {
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	start := r.tidb.startGroup

	for {
		_, next, err := r.tidb.claim(ctx, start, r.batchSize, r.produceTiDBEvent)
		if err != nil && !errors.Is(err, errRelayStopped) && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "audit.relay.tidb_claim_failed", slog.Any("err", err))
		}

		start = next

		select {
		case <-ctx.Done():
			return
		case <-r.stop:
			return
		case <-ticker.C:
		}
	}
}

func (r *Relay) produceTiDBEvent(ctx context.Context, row tiDBPendingEvent) error {
	if err := r.produceMessage(ctx, kafkaPartitionKey(row.event), row.payload); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("produce TiDB audit event %s: %w", row.event.EventID, err),
		)
	}

	if r.stopAfterProduce(ctx, row.event.EventID) {
		return errRelayStopped
	}

	return nil
}
