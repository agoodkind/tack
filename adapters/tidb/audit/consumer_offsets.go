package audit

import (
	"context"
	"fmt"
	"log/slog"

	coreaudit "goodkind.io/tack/core/audit"
)

// ConsumerOffsets reads each consumer group's committed checkpoints.
//
// Each offset identifies the next record to process in its partition.
//
// Example:
//
//	ConsumerOffset{Group: "projector", Topic: "audit", Partition: 1, Offset: 3}
func (r *Reader) ConsumerOffsets(ctx context.Context) ([]coreaudit.ConsumerOffset, error) {
	if !r.configured() {
		return nil, errReaderNotConfigured
	}

	rows, err := r.queryLedger(
		ctx,
		`
		SELECT consumer_group, topic, partition, "offset", updated_at
		  FROM audit.consumer_offsets
		 ORDER BY consumer_group, topic, partition
	`,
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer_offsets.read_failed",
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read consumer offsets: %w", err)
	}
	defer rows.Close()
	offsets := make([]coreaudit.ConsumerOffset, 0)

	for rows.Next() {
		var row coreaudit.ConsumerOffset
		if err := rows.Scan(
			&row.Group,
			&row.Topic,
			&row.Partition,
			&row.Offset,
			&row.UpdatedAt,
		); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.consumer_offsets.scan_failed",
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("scan consumer offset: %w", err)
		}

		offsets = append(offsets, row)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer_offsets.rows_failed",
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read consumer offset rows: %w", err)
	}

	return offsets, nil
}
