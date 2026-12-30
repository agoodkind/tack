package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
)

// CanonicalRecorder assigns missing EventID and OccurredAt before a backend
// serializes or partitions the event. Partitioning depends on EventID and
// the chain hash includes OccurredAt; both values must remain stable on
// redelivery.
type CanonicalRecorder struct{ Inner Recorder }

// Record assigns canonical event fields before recording the event.
//
// The inner recorder receives the prepared event.
//
//	event -> canonical fields -> recorder
func (s CanonicalRecorder) Record(ctx context.Context, event Event) error {
	if event.EventID == uuid.Nil {
		event.EventID = uuid.Must(uuid.NewV7())
	}

	if event.OccurredAt.IsZero() {
		event.OccurredAt = clock.Now().UTC()
	}

	err := s.Inner.Record(ctx, event)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.record_failed",
			slog.String("verb", event.Verb),
			slog.String("event_id", event.EventID.String()),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("record audit event %s: %w", event.Verb, err)
	}

	return nil
}

// Close closes the wrapped Recorder when it supports closing.
//
// A recorder without a close method needs no cleanup.
//
//	nil
func (s CanonicalRecorder) Close() error {
	switch recorder := s.Inner.(type) {
	case interface{ Close() error }:
		err := recorder.Close()
		if err != nil {
			slog.Error("audit.recorder_close_failed", slog.String("err", err.Error()))

			return fmt.Errorf("close audit recorder: %w", err)
		}

		return nil
	case interface{ Close() }:
		recorder.Close()
	}

	return nil
}

func canonicalizeCorrelation(ev *Event) {
	if ev.Context.RequestID == "" {
		ev.Context.RequestID = ev.Actor.RequestID
	}
}
