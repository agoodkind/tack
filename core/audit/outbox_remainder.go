package audit

import (
	"time"
)

// OutboxRemainder counts the operator-command events that wait in
// public.ops_outbox for the relay. Oldest is nil when no event waits.
type OutboxRemainder struct {
	Rows   int64
	Oldest *time.Time
}
