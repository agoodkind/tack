package foundationdb

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// maxRelationshipPage bounds one relationship page.
const maxRelationshipPage = 100

// EdgesFrom reads at most limit relationships of relationType from sourceID
// after cursor and returns their target node IDs in key order.
//
// The source stays fixed across pages.
//
//   - Edges from A to B and C yield the target IDs B and C.
func (s *RelationshipStore) EdgesFrom(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
	cursor string,
	limit int,
) (node.IDPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.relationship.edges_from")(&operationErr)
	page, operationErr := s.edgesFrom(ctx, orgID, sourceID, relationType, cursor, limit)

	return page, operationErr
}

// EdgesTo reads at most limit relationships of relationType to targetID
// after cursor and returns their source node IDs in key order.
//
// The target stays fixed across pages.
//
//   - Edges from A and C to B yield the source IDs A and C.
func (s *RelationshipStore) EdgesTo(
	ctx context.Context,
	orgID uuid.UUID,
	targetID uuid.UUID,
	relationType string,
	cursor string,
	limit int,
) (node.IDPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.relationship.edges_to")(&operationErr)
	page, operationErr := s.edgesTo(ctx, orgID, targetID, relationType, cursor, limit)

	return page, operationErr
}

func (s *RelationshipStore) edgesFrom(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
	cursor string,
	limit int,
) (node.IDPage, error) {
	return s.edgePage(
		ctx,
		relationshipPrefixBySource(orgID, sourceID, relationType),
		sourceID,
		cursor,
		limit,
	)
}

func (s *RelationshipStore) edgesTo(
	ctx context.Context,
	orgID uuid.UUID,
	targetID uuid.UUID,
	relationType string,
	cursor string,
	limit int,
) (node.IDPage, error) {
	return s.edgePage(
		ctx,
		relationshipReversePrefixByTarget(orgID, targetID, relationType),
		targetID,
		cursor,
		limit,
	)
}
