package ops

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
)

// partitionLags pairs every partition high-water mark with the committed
// offset of each consumer group on topic. A partition without a committed row
// has committed offset 0.
func partitionLags(
	topic string,
	offsets []audit.ConsumerOffset,
	marks map[int32]int64,
) ([]auditPartitionLag, int64) {
	committed := map[string]map[int32]audit.ConsumerOffset{}

	for _, offset := range offsets {
		if offset.Topic != topic {
			continue
		}

		if committed[offset.Group] == nil {
			committed[offset.Group] = map[int32]audit.ConsumerOffset{}
		}

		committed[offset.Group][offset.Partition] = offset
	}

	if len(committed) == 0 {
		committed[""] = map[int32]audit.ConsumerOffset{}
	}

	partitions := slices.Sorted(maps.Keys(marks))
	lags := make([]auditPartitionLag, 0, len(committed)*len(partitions))
	total := int64(0)

	for _, group := range slices.Sorted(maps.Keys(committed)) {
		for _, partition := range partitions {
			row, found := committed[group][partition]
			lag := auditPartitionLag{
				Group:       group,
				Partition:   partition,
				Committed:   0,
				CommittedAt: "",
				HighWater:   marks[partition],
				Lag:         0,
			}
			if found {
				lag.Committed, lag.CommittedAt = row.Offset, row.UpdatedAt.UTC().Format(
					time.RFC3339Nano,
				)
			}

			lag.Lag = max(lag.HighWater-lag.Committed, 0)
			total += lag.Lag
			lags = append(lags, lag)
		}
	}

	return lags, total
}

// countFoundationDBOutbox counts the FoundationDB operator outbox entries by
// reading them in pages from the start of the outbox.
func countFoundationDBOutbox(ctx context.Context, f *cli.Factory) (int, error) {
	stores, err := fdbadapter.NewStores(f.Cfg.FDBClusterFile, f.Cfg.FDBTransactionTimeout)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer_offsets.environment_failed",
			slog.String("err", err.Error()),
		)

		return 0, fmt.Errorf("open the FoundationDB outbox: %w", err)
	}

	total := 0
	var mark []byte

	for {
		entries, err := stores.OpsOutbox.ReadOutboxFrom(ctx, mark, auditOutboxCountPage)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"audit.consumer_offsets.outbox_read_failed",
				slog.String("err", err.Error()),
			)

			return total, fmt.Errorf("count the FoundationDB operator outbox: %w", err)
		}

		total += len(entries)
		if len(entries) < auditOutboxCountPage {
			return total, nil
		}

		mark = entries[len(entries)-1].Mark
	}
}

// consumerOffsetsFailure logs one failed read of the report and returns it
// wrapped with the operation.
func consumerOffsetsFailure(ctx context.Context, operation string, err error) error {
	wrapped := fmt.Errorf("ops audit consumer-offsets: %s: %w", operation, err)
	slog.ErrorContext(ctx, "audit.consumer_offsets.failed", slog.String("err", wrapped.Error()))

	return wrapped
}
