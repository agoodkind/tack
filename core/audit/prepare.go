package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// ErrMalformedPayload identifies a record the consumer cannot decode.
var ErrMalformedPayload = errors.New("malformed payload")

// PreparedEvent caches decoded fields and their JSON encodings for chain
// insertion.
type PreparedEvent struct {
	Event       Event
	EventID     uuid.UUID
	Shard       int16
	ContextJSON []byte
	DeltaJSON   []byte
	PIIRef      uuid.UUID
}

// UnmarshalRecord decodes a delivery record for ledger insertion.
//
// The consumer checks for ErrMalformedPayload to identify dead letters.
//
// Example:
//
//	{"verb":"node.read"}
func UnmarshalRecord(ctx context.Context, rec DeliveryRecord) (PreparedEvent, error) {
	var event Event
	if err := json.Unmarshal(rec.Value, &event); err != nil {
		slog.WarnContext(ctx, "audit.consumer.malformed_json", slog.String("err", err.Error()))

		return PreparedEvent{}, fmt.Errorf("%w: %w", ErrMalformedPayload, err)
	}

	return PrepareEvent(ctx, event)
}

// PrepareEvent computes the shard and JSON fields for ledger insertion.
//
// It normalizes correlation fields and rejects missing identifiers or
// times.
//
// Example input without an event ID:
//
//	Event{Verb: "node.read"}
func PrepareEvent(ctx context.Context, event Event) (PreparedEvent, error) {
	if event.OccurredAt.IsZero() {
		slog.WarnContext(ctx, "audit.consumer.malformed_no_occurred_at")

		return PreparedEvent{}, fmt.Errorf("%w: occurred_at missing", ErrMalformedPayload)
	}

	canonicalizeCorrelation(&event)

	if event.EventID == uuid.Nil {
		slog.WarnContext(ctx, "audit.consumer.malformed_no_event_id")

		return PreparedEvent{}, fmt.Errorf("%w: event_id missing", ErrMalformedPayload)
	}

	eventID := event.EventID
	shard := ShardOf(event.Actor.ID, eventID)

	contextJSON, err := json.Marshal(event.Context)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer.marshal_context_failed",
			slog.String("err", err.Error()),
		)

		return PreparedEvent{}, fmt.Errorf("marshal context: %w", err)
	}

	deltaJSON := []byte("null")
	if event.Delta != nil {
		deltaJSON, err = json.Marshal(event.Delta)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"audit.consumer.marshal_delta_failed",
				slog.String("err", err.Error()),
			)

			return PreparedEvent{}, fmt.Errorf("marshal delta: %w", err)
		}
	}

	return PreparedEvent{
		Event:       event,
		EventID:     eventID,
		Shard:       shard,
		ContextJSON: contextJSON,
		DeltaJSON:   deltaJSON,
		PIIRef:      uuid.Nil,
	}, nil
}
