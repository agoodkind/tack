// buffered_wait.go admits read-class events when the queue is full and the
// buffered recorder does not use overflow. Record waits for queue capacity
// for at most queueWaitTimeout without locking shutdownMutex. It refuses
// events immediately when the flusher retains undelivered events. Another
// delivery must succeed before admission in that case (TACK-583).

package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// queueWaitTimeout bounds the queue admission wait without overflow.
const queueWaitTimeout = 10 * time.Second

var (
	// errRetainedFull is the refusal of an event that found the queue full
	// while the flusher retained undelivered events.
	errRetainedFull = errors.New("audit buffer is full of undelivered events")
	// errQueueWaitTimeout is the refusal of an event that waited
	// queueWaitTimeout for queue room.
	errQueueWaitTimeout = errors.New("audit buffer queue stayed full")
)

// waitForRoom admits ev to the queue, records it with inner when Close ran
// during the wait, or returns an error when the wait cannot succeed.
func (b *BufferedRecorder) waitForRoom(ctx context.Context, event Event) error {
	deadline := time.NewTimer(queueWaitTimeout)
	defer deadline.Stop()

	for {
		b.shutdownMutex.RLock()
		if b.closed {
			b.shutdownMutex.RUnlock()

			return b.recordThrough(ctx, event)
		}

		result, opened := b.room.admitOrWait(event)
		b.shutdownMutex.RUnlock()
		switch result {
		case admitted:
			return nil
		case refusedRetained:
			return b.refuseQueued(ctx, event, errRetainedFull)
		case mustWait:
		}

		// The wait ends when room opens, Close runs, the deadline passes, or
		// ctx ends. The loop then checks the queue again.
		select {
		case <-opened:
			b.room.stopWaiting()
		case <-b.done:
			b.room.stopWaiting()
		case <-deadline.C:
			b.room.stopWaiting()

			return b.refuseQueued(ctx, event, errQueueWaitTimeout)
		case <-ctx.Done():
			b.room.stopWaiting()

			return b.refuseQueued(ctx, event, ctx.Err())
		}
	}
}

// refuseQueued logs and returns the refusal of one read-class event.
func (b *BufferedRecorder) refuseQueued(ctx context.Context, event Event, cause error) error {
	slog.ErrorContext(
		ctx,
		"audit.buffer.queue_refused",
		slog.String("verb", event.Verb),
		slog.String("event_id", event.EventID.String()),
		slog.Int("capacity", cap(b.queue)),
		slog.String("err", cause.Error()),
	)

	return fmt.Errorf("queue audit event %s: %w", event.Verb, cause)
}
