package audit

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"goodkind.io/tack/core/clock"
)

// MemoryRecorder captures events in memory for tests and integration
// harnesses. It supports concurrent use, but not production use.
type MemoryRecorder struct {
	mu     sync.Mutex
	events []Event
}

// NewMemoryRecorder creates an in-memory recorder.
//
// The new recorder starts with an empty event list.
//
//	[]
func NewMemoryRecorder() *MemoryRecorder {
	return &MemoryRecorder{
		mu:     sync.Mutex{},
		events: nil,
	}
}

// Record appends one event to the in-memory list.
//
// A later call to Events includes the new event.
//
//	[event A, event B]
func (m *MemoryRecorder) Record(_ context.Context, event Event) error {
	if event.OccurredAt.IsZero() {
		event.OccurredAt = clock.Now().UTC()
	}

	m.mu.Lock()
	m.events = append(m.events, event)
	m.mu.Unlock()

	return nil
}

// Events returns a copy of every event captured so far.
//
// The slice follows the order of recording.
//
//	[event A, event B]
func (m *MemoryRecorder) Events() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Event, len(m.events))
	copy(out, m.events)

	return out
}

// Reset deletes all captured events between subtests.
//
// The next snapshot starts empty.
//
//	[]
func (m *MemoryRecorder) Reset() {
	m.mu.Lock()
	m.events = nil
	m.mu.Unlock()
}

// NoopRecorder discards every event. A deployment must set
// AUDIT_ALLOW_UNRECORDED to allow operation without recording. Do not use it
// when a recorder fails to open.
type NoopRecorder struct{}

// Record discards the event.
//
// The caller receives a nil error.
//
//	nil
func (NoopRecorder) Record(context.Context, Event) error { return nil }

// ErrRecorderUnwired reports a missing recorder rather than a backend
// failure.
var ErrRecorderUnwired = errors.New("audit: no recorder installed")

// UnwiredRecorder refuses events before startup installs a recorder.
// A missing recorder must fail rather than silently discard events.
type UnwiredRecorder struct{}

// Record refuses the event and reports the missing recorder.
//
// The caller can match the missing dependency error.
//
//	ErrRecorderUnwired
func (UnwiredRecorder) Record(_ context.Context, ev Event) error {
	slog.Error(
		"audit.recorder_unwired",
		slog.String("verb", ev.Verb),
		slog.String("err", ErrRecorderUnwired.Error()),
	)

	return ErrRecorderUnwired
}
