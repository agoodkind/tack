package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// errRelayStopped signals that AfterProduce stopped the current batch after a
// broker acknowledgment.
var errRelayStopped = errors.New("relay stopped after broker acknowledgment")

func (r *Relay) tiDBLoop(ctx context.Context) {
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	start := r.startGroup

	for {
		_, next, err := r.tidb.Claim(ctx, start, r.batchSize, r.produceTiDBEvent)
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

func (r *Relay) produceTiDBEvent(ctx context.Context, row PendingEvent) error {
	if err := r.produceMessage(ctx, PartitionKey(row.Event), row.Payload); err != nil {
		slog.ErrorContext(ctx, "audit.storage.failed", slog.Any("err", err))

		return fmt.Errorf("produce TiDB audit event %s: %w", row.Event.EventID, err)
	}

	if r.stopAfterProduce(ctx, row.Event.EventID) {
		return errRelayStopped
	}

	return nil
}
