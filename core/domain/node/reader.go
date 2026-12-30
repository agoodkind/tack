package node

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ListQuery describes a read request to Reader.List or
// Reader.Stream.
//
// Choose at most one primary index for the scan.
//   - ByProperty matches PropName and Value in the property index.
//   - BySourceRelation returns targets for SourceID and RelationType.
//   - ByTargetRelation returns sources for TargetID and RelationType.
//   - Without a selector, the reader scans views for the org and type.
//
// After the scan, PropFilters requires a match for every specified
// property, including properties without an index.
type ListQuery struct {
	OrgID    uuid.UUID
	NodeType string // optional; empty = all types under OrgID

	// Primary index selector: set at most one.
	ByProperty       *PropertyMatch
	BySourceRelation *RelationScan
	ByTargetRelation *RelationScan

	// UUIDv7 time-range boundaries; no extra index needed.
	CreatedAfter  *time.Time
	CreatedBefore *time.Time

	// Post-scan Props filters. AND across keys; each entry matches when the
	// node's Props[key] equals Value (raw JSON equality).
	PropFilters []PropertyMatch

	// Pagination.
	Limit  int
	Cursor string
}

// PropertyMatch pairs a PropertyDef name with an expected raw JSON value.
// Raw JSON equality is used for indexed scans and post-filter comparisons.
type PropertyMatch struct {
	PropName string
	Value    json.RawMessage
}

// RelationScan selects nodes via a relationship scan.
type RelationScan struct {
	NodeID       uuid.UUID
	RelationType string
}

// StreamResult is one item delivered through a Reader.Stream
// channel.
type StreamResult struct {
	View *View
	Err  error
}

// Page is one page of a ListPage call. NextCursor is empty on the last
// page.
type Page struct {
	Views      []*View
	NextCursor string
}

// Reader is the read path for all node types. The service layer MUST use
// Reader for reads; it must not call storage-layer repositories
// directly.
type Reader interface {
	// Get resolves nodeID via the global resolve record and fetches the
	// View. Does not require org context from the caller. The caller
	// authorizes the returned OrgID.
	Get(ctx context.Context, nodeID uuid.UUID) (*View, error)

	// GetBatch resolves and fetches views for nodeIDs in bounded read
	// transactions. Missing nodes are omitted from the returned map.
	GetBatch(ctx context.Context, nodeIDs []uuid.UUID) (map[uuid.UUID]*View, error)

	// Resolve returns the org / type context for any node UUID.
	Resolve(ctx context.Context, nodeID uuid.UUID) (*Resolve, error)

	// List is for bounded result sets. Blocks until all matching views assemble.
	List(ctx context.Context, q ListQuery) ([]*View, error)

	// Stream is for large or unbounded scans.
	Stream(ctx context.Context, q ListQuery) (<-chan StreamResult, error)

	// ListPage returns at most q.Limit views after q.Cursor, in node ID
	// order. It supports ByProperty and full type scans.
	ListPage(ctx context.Context, q ListQuery) (Page, error)
}
