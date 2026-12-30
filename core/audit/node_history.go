package audit

import (
	"time"

	"github.com/google/uuid"
)

const (
	// LastChangeRowLimit caps the ledger rows that one ReadNodeHistory call
	// reads.
	LastChangeRowLimit = 5000
)

// NodeHistoryFilter selects the ledger rows of one node in one org: the rows
// of the node itself and the relationship rows with the node as source or
// target. Oldest is inclusive and Latest is exclusive.
type NodeHistoryFilter struct {
	OrgID  uuid.UUID
	NodeID uuid.UUID
	Oldest time.Time
	Latest time.Time
	// rowLimitOverride lowers the row cap below LastChangeRowLimit. Only
	// tests set it, through WithNodeHistoryRowLimit in export_test.go. Zero,
	// a negative value, or a value above LastChangeRowLimit uses
	// LastChangeRowLimit.
	rowLimitOverride int `exhaustruct:"optional"`
}

// RowLimit returns the maximum number of rows for one history read.
//
// The filter can lower the limit but cannot raise it.
//
// Example:
//
//	5000
func (filter NodeHistoryFilter) RowLimit() int {
	if filter.rowLimitOverride <= 0 || filter.rowLimitOverride > LastChangeRowLimit {
		return LastChangeRowLimit
	}

	return filter.rowLimitOverride
}

// NodeHistoryRead reports one ReadNodeHistory call. Truncated is true when
// the call stopped at its row limit before the oldest row of the window.
// NextCursor then resumes the read after the last row read.
type NodeHistoryRead struct {
	RowsRead   int
	Truncated  bool
	NextCursor string
}
