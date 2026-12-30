package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

// BatchOutboxWriter commits all events for a request in one transaction.
type BatchOutboxWriter interface {
	WriteOutboxBatch(ctx context.Context, events []Event) error
}

// OutboxBatchAppender commits encoded events together in slice order.
type OutboxBatchAppender interface {
	AppendBatch(ctx context.Context, events []json.RawMessage) error
}

// BatchAppendOutbox encodes request events for a transactional outbox.
type BatchAppendOutbox struct {
	appender OutboxBatchAppender
}

// NewBatchAppendOutbox uses appender for each request batch.
//
// Each request batch includes one event per organization.
//
// Example:
//
//	outbox := NewBatchAppendOutbox(stores.OpsOutbox)
//	if err := outbox.WriteOutboxBatch(ctx, events); err != nil {
//		return err
//	}
func NewBatchAppendOutbox(appender OutboxBatchAppender) BatchAppendOutbox {
	return BatchAppendOutbox{appender: appender}
}

// WriteOutbox commits one operator event before returning.
//
// WriteOutbox requires the complete encoded event to fit in one outbox record.
// It does not split larger events into parts.
//
// For example, at the record size boundary:
//   - An encoded event of EventPartMaxBytes bytes passes the size check.
//   - One additional byte returns ErrEventNotRecorded without calling appender.
func (outbox BatchAppendOutbox) WriteOutbox(ctx context.Context, event Event) error {
	return outbox.WriteOutboxBatch(ctx, []Event{event})
}

// WriteOutboxBatch commits the events in slice order.
//
// If any event exceeds the outbox record size, it rejects the whole batch.
//
// Example:
//
//	if err := outbox.WriteOutboxBatch(ctx, events); err != nil {
//		return err
//	}
func (outbox BatchAppendOutbox) WriteOutboxBatch(ctx context.Context, events []Event) error {
	records := make([]json.RawMessage, 0, len(events))
	for _, event := range events {
		encoded, err := MarshalEvent(event)
		if err != nil {
			slog.ErrorContext(ctx, "audit.request.encode_failed", slog.Any("err", err))

			return fmt.Errorf("encode request event %s: %w", event.EventID, err)
		}

		if !FitsSingleRecord(encoded) {
			return fmt.Errorf(
				"%w: request event %s exceeds the outbox record size",
				ErrEventNotRecorded,
				event.EventID,
			)
		}

		records = append(records, encoded)
	}

	if err := outbox.appender.AppendBatch(ctx, records); err != nil {
		slog.ErrorContext(ctx, "audit.request.append_failed", slog.Any("err", err))

		return fmt.Errorf("append request events: %w", err)
	}

	return nil
}
