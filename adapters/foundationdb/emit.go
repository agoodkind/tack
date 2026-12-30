package foundationdb

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
)

// AppendChanges writes one event per change.
//
// After activation, it stores both record versions and writes one digest
// event in the same transaction. Callers make their changes before calling
// it once per transaction attempt. AppendChanges owns the outbox writes for
// that attempt.
//
//   - Two changed records produce two events.
func AppendChanges(
	ctx context.Context,
	transaction fdb.Transaction,
	operation audit.Event,
	changes []audit.Change,
) error {
	if len(changes) == 0 {
		return nil
	}

	outbox := NewOutboxWriter(transaction)
	completedAt := clock.Now().UTC()
	revisionMode, err := revisionAuditEnabled(ctx, transaction)
	if err != nil {
		return nodeOperationFailure(ctx, "read the audit revision mode", err)
	}

	for _, change := range changes {
		if err := appendChange(
			ctx,
			outbox,
			operation,
			change,
			completedAt,
			revisionMode,
		); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.changes.append_failed",
				slog.String("event_id", change.EventID.String()),
				slog.String("err", err.Error()),
			)

			return fmt.Errorf("append change event %s: %w", change.EventID, err)
		}
	}

	return nil
}

func appendChange(
	ctx context.Context,
	outbox *OutboxWriter,
	operation audit.Event,
	change audit.Change,
	completedAt time.Time,
	revisionMode bool,
) error {
	if revisionMode {
		return appendRevisionChange(ctx, outbox, operation, change, completedAt)
	}

	event, err := audit.ChangeEvent(operation, change, completedAt)
	if err != nil {
		return changeEncodingFailure(ctx, "build", change.EventID, err)
	}

	encoded, err := audit.EncodeEvent(event, nil)
	if err != nil {
		return changeEncodingFailure(ctx, "encode", change.EventID, err)
	}

	return outbox.WriteEncodedEvent(ctx, encoded)
}

func changeEncodingFailure(ctx context.Context, step string, eventID uuid.UUID, err error) error {
	slog.ErrorContext(
		ctx,
		"audit.change.encode_failed",
		slog.String("event_id", eventID.String()),
		slog.Any("err", err),
	)

	return fmt.Errorf("%s change event %s: %w", step, eventID, err)
}

// mutationAudit records changes for one write using one operation and base
// event ID. Every transaction attempt uses the same event ID for the same
// change kind and record.
type mutationAudit struct {
	operation audit.Event
	base      uuid.UUID
	changes   []audit.Change
}
