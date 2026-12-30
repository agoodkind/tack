package search

import (
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// IssuedDocument identifies one registered page document.
type IssuedDocument struct {
	DocumentID string
	Revision   int64
	Ordinal    uint64
	Projection string
}

// DocumentBatch is one bounded read of issued documents.
type DocumentBatch struct {
	Documents []IssuedDocument
	Done      bool
}

// AccessIntent updates only the indexed generation and opaque access values.
type AccessIntent struct {
	Work      Work
	Documents []IssuedDocument
	Access    node.SearchAccess
}

// RetirementIntent replaces obsolete documents with text-free retired
// records.
type RetirementIntent struct {
	Work      Work
	Documents []IssuedDocument
}

// AccessPlan is the next step of one access work item after FoundationDB
// recorded its compiled access. Finished means no step remains.
type AccessPlan struct {
	Work     Work
	Finished bool
}

// AccessCheckpoint records the accepted prefix of one access-only batch.
type AccessCheckpoint struct {
	Access    node.SearchAccess
	Accepted  []IssuedDocument
	PagesDone bool
}

// ScanResult is one bounded FoundationDB scan page.
type ScanResult struct {
	Nodes      []uuid.UUID
	NextCursor string
	Done       bool
}

// ContentRequest selects one revision-bound projected page.
type ContentRequest struct {
	NodeID           uuid.UUID
	Cursor           string
	ProjectionConfig string
	AccessVersions   []string
	MaxBytes         int
	SearchGeneration int64
}
