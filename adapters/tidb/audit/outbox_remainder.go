package audit

import (
	"context"
	"fmt"
	"log/slog"

	coreaudit "goodkind.io/tack/core/audit"
)

// OperatorOutboxRemainder reads the row count and the oldest created_at of
// public.ops_outbox through the ledger reader.
//
// The reader may select only the event_id and created_at columns (migration
// 016), never the payloads.
//
//	OutboxRemainder{}
func (r *Reader) OperatorOutboxRemainder(ctx context.Context) (coreaudit.OutboxRemainder, error) {
	if !r.configured() {
		return coreaudit.OutboxRemainder{
			Rows:   0,
			Oldest: nil,
		}, errAuditReaderNotConfigured
	}

	var remainder coreaudit.OutboxRemainder
	err := r.scanOutboxRemainder(ctx, &remainder)
	if err != nil {
		slog.ErrorContext(ctx, "audit.ops_outbox.remainder_failed", slog.String("err", err.Error()))

		return coreaudit.OutboxRemainder{
			Rows:   0,
			Oldest: nil,
		}, fmt.Errorf("read the operator outbox remainder: %w", err)
	}

	return remainder, nil
}

func (r *Reader) scanOutboxRemainder(
	ctx context.Context,
	remainder *coreaudit.OutboxRemainder,
) error {
	err := r.tidb.QueryRowContext(
		ctx,
		"SELECT COUNT(created_at), MIN(created_at) FROM audit.pending_events",
	).
		Scan(
			&remainder.Rows,
			&remainder.Oldest,
		)

	return tiDBReaderFailure(err)
}
