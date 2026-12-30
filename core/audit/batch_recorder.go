// batch_recorder.go defines batch recording for ledger backends. The
// buffered recorder flushes read-class events in one broker request
// (TACK-506).

package audit

import (
	"context"
	"fmt"
	"log/slog"
)

// BatchRecorder records multiple events in one request and returns refused
// events for durable storage by the caller. The error reports a failure of
// the whole batch rather than an individual event.
type BatchRecorder interface {
	RecordBatch(ctx context.Context, events []Event) (refused []Event, err error)
}

// RecordBatch records through Primary and appends each refused event to the
// outbox with the same outage logging as Record.
//
// The outbox receives each event the primary recorder refuses.
//
//	primary refusal -> outbox
func (s *SpillRecorder) RecordBatch(ctx context.Context, events []Event) ([]Event, error) {
	batcher, ok := s.Primary.(BatchRecorder)
	if !ok {
		return s.recordOneByOne(ctx, events)
	}

	refused, err := batcher.RecordBatch(ctx, events)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.spill.batch_failed",
			slog.Int("batch", len(events)),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("batch through primary: %w", err)
	}

	if len(refused) == 0 {
		s.noteRecovered(ctx)

		return nil, nil
	}

	var lost []Event

	for _, ev := range refused {
		if spillErr := s.spill(ctx, ev, errBrokerRefused); spillErr != nil {
			lost = append(lost, ev)
		}
	}

	return lost, nil
}

// recordOneByOne records a batch with a primary that accepts one event per
// call.
func (s *SpillRecorder) recordOneByOne(ctx context.Context, events []Event) ([]Event, error) {
	var lost []Event

	for _, ev := range events {
		if err := s.Record(ctx, ev); err != nil {
			lost = append(lost, ev)
		}
	}

	return lost, nil
}
