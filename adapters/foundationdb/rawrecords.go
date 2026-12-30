package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// RepairEvidenceRequest specifies which node records a repair reads.
type RepairEvidenceRequest struct {
	NodeID uuid.UUID
	// ParentID selects the first node in the ancestor chain.
	// [uuid.Nil] uses the repaired node's current child_of parent.
	ParentID uuid.UUID
	// Related specifies additional node IDs to read, such as targets of new edges.
	Related []uuid.UUID
}

// RepairNodeRecord records a node's stored state for a repair.
type RepairNodeRecord struct {
	NodeID   uuid.UUID
	Found    bool
	OrgID    uuid.UUID
	NodeType string
	// Primary contains the primary record's exact stored bytes.
	Primary []byte
	// ParentID is the sole child_of target. Roots and ambiguous parents use
	// [uuid.Nil]; Outgoing preserves every edge for an explicit repair.
	ParentID uuid.UUID
}

// RepairEdgeRecord identifies a stored relationship to or from the repaired
// node.
type RepairEdgeRecord struct {
	SourceID     uuid.UUID
	RelationType string
	TargetID     uuid.UUID
}

// RepairEvidence contains the source state that a repair reads in one
// transaction.
type RepairEvidence struct {
	Node     RepairNodeRecord
	Outgoing []RepairEdgeRecord
	Incoming []RepairEdgeRecord
	// Related contains records for edge ends, requested related nodes, and
	// ancestors, sorted by node ID without duplicates.
	Related []RepairNodeRecord
	// Chain lists ancestor node IDs, beginning with the chain start.
	Chain []uuid.UUID
	// Cycle reports whether the ancestor traversal encounters a repeated node
	// or the repaired node.
	Cycle bool
	// MetadataEpoch records the metadata epoch counter for the node's organization.
	MetadataEpoch int64
}

// RepairEvidence reads the node's resolution, exact primary record, edges
// in both directions, organization metadata epoch, and child_of ancestor
// chain in one read transaction.
//
// It also reads primary records for edge ends, requested related nodes, and
// ancestors within that transaction. It returns an error that wraps
// [domain.ErrFailedPrecondition] if the edges in either direction exceed
// one page.
//
//   - A node can have both incoming and outgoing edges.
func (s *RepairStore) RepairEvidence(
	ctx context.Context,
	request RepairEvidenceRequest,
) (RepairEvidence, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.repair.evidence")(&operationErr)
	evidence, operationErr := s.repairEvidence(ctx, request)

	return evidence, operationErr
}

func (s *RepairStore) repairEvidence(
	ctx context.Context,
	request RepairEvidenceRequest,
) (RepairEvidence, error) {
	var evidence RepairEvidence
	err := runNodeReadTransaction(
		ctx,
		s.db,
		"read repair evidence of node "+request.NodeID.String(),
		func(tr fdb.Transaction) error {
			var readErr error
			evidence, readErr = readRepairEvidence(ctx, tr, request)

			return readErr
		},
	)

	return evidence, err
}
