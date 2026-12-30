package audit

import "context"

// PendingEvent pairs the decoded event with its original outbox bytes.
type PendingEvent struct {
	Event   Event
	Payload []byte
}

// PendingOutbox claims a batch and removes only events that publish accepts.
type PendingOutbox interface {
	Claim(
		ctx context.Context,
		start int16,
		limit int,
		publish func(context.Context, PendingEvent) error,
	) (int, int16, error)
}
