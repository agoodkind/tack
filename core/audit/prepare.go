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
	var ev Event
	if err := json.Unmarshal(rec.Value, &ev); err != nil {
		slog.WarnContext(ctx, "audit.consumer.malformed_json", slog.String("err", err.Error()))

		return PreparedEvent{}, fmt.Errorf("%w: %w", ErrMalformedPayload, err)
	}

	return PrepareEvent(ctx, ev)
}

// PrepareEvent computes the shard and JSON fields for ledger insertion.
//
// It normalizes correlation fields and rejects missing identifiers or times.
//
// Example input without an event ID:
//
//	Event{Verb: "node.read"}
func PrepareEvent(ctx context.Context, ev Event) (PreparedEvent, error) {
	if ev.OccurredAt.IsZero() {
		slog.WarnContext(ctx, "audit.consumer.malformed_no_occurred_at")

		return PreparedEvent{}, fmt.Errorf("%w: occurred_at missing", ErrMalformedPayload)
	}

	canonicalizeCorrelation(&ev)

	if ev.EventID == uuid.Nil {
		slog.WarnContext(ctx, "audit.consumer.malformed_no_event_id")

		return PreparedEvent{}, fmt.Errorf("%w: event_id missing", ErrMalformedPayload)
	}

	eventID := ev.EventID
	shard := ShardOf(ev.Actor.ID, eventID)

	contextJSON, err := json.Marshal(ev.Context)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.consumer.marshal_context_failed",
			slog.String("err", err.Error()),
		)

		return PreparedEvent{}, fmt.Errorf("marshal context: %w", err)
	}

	deltaJSON := []byte("null")
	if ev.Delta != nil {
		deltaJSON, err = json.Marshal(ev.Delta)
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
		Event:       ev,
		EventID:     eventID,
		Shard:       shard,
		ContextJSON: contextJSON,
		DeltaJSON:   deltaJSON,
		PIIRef:      uuid.Nil,
	}, nil
}
