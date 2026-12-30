package audit

import (
	"github.com/google/uuid"
)

// ActorRedaction reports one org-scoped actor redaction, planned or applied.
type ActorRedaction struct {
	OrgID   uuid.UUID
	ActorID uuid.UUID
	// PIIRefCount counts distinct audit.pii references for the actor's events
	// and protected values for the actor as subject within the org, including
	// references to redacted rows.
	PIIRefCount int
	// Unredacted is how many of those rows still held a payload before this
	// run.
	Unredacted int64
	// Redacted is how many rows this run erased. A plan reports zero.
	Redacted int64
}
