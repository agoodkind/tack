package audit

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// QueryFilter requires an org selection and both time bounds. Page callers
// must enforce their upper row limit.
type QueryFilter struct {
	OrgID     uuid.UUID
	Oldest    time.Time
	Latest    time.Time
	Action    string
	ActorID   uuid.UUID
	EntityID  uuid.UUID
	RequestID string
	TraceID   string
	Limit     int
	// BeforeTime and BeforeSeq select rows strictly before this (event_time,
	// seq) position in descending order. Zero BeforeTime disables the cursor.
	BeforeTime time.Time `exhaustruct:"optional"`
	BeforeSeq  int64     `exhaustruct:"optional"`
	// NilOrg explicitly selects historical rows under the nil org. A nil OrgID
	// without this flag fails validation. Combining it with a non-nil OrgID also
	// fails; the flag must not disable org isolation.
	NilOrg bool `exhaustruct:"optional"`
}

// Validate checks the organization and time bounds of a ledger query.
//
// Historical rows with a nil organization require explicit selection.
//
// Example:
//
//	"audit query: org_id required"
func (f QueryFilter) Validate() error {
	if f.NilOrg && f.OrgID != uuid.Nil {
		return fmt.Errorf("audit query: nil_org set beside org %s", f.OrgID)
	}

	if f.OrgID == uuid.Nil && !f.NilOrg {
		return errors.New("audit query: org_id required")
	}

	if f.Oldest.IsZero() || f.Latest.IsZero() {
		return errors.New("audit query: oldest and latest required")
	}

	return nil
}

// RowVisitor receives one ledger row valid for the duration of the call.
// The visitor must copy any values it retains. An error stops the stream.
type RowVisitor func(Row) error

// VerbPresence is the number of ledger rows of one verb in one organization
// and the newest event_time among them. Latest is nil when Rows is 0.
type VerbPresence struct {
	Verb   string
	Rows   int64
	Latest *time.Time
}
