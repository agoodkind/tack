package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// maxDeleteEdgePage bounds the edges of one node that one subtree delete
// step reads in each direction.
const maxDeleteEdgePage = maxRelationshipPage

// deleteEdge is one relationship of a node in a subtree delete.
type deleteEdge struct {
	SourceID     uuid.UUID
	RelationType string
	TargetID     uuid.UUID
}

// readDeleteEdges reads at most maxDeleteEdgePage+1 edges of relationType of
// nodeID inside tr. A result longer than maxDeleteEdgePage means more edges
// exist than one step handles. An empty relationType reads edges of every
// type. With incoming true it reads the edges to nodeID, and otherwise the
// edges from nodeID.
func readDeleteEdges(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	relationType string,
	incoming bool,
) ([]deleteEdge, error) {
	limit := maxDeleteEdgePage + 1
	prefix := relationshipPrefixBySource(orgID, nodeID, relationType)
	if incoming {
		prefix = relationshipReversePrefixByTarget(orgID, nodeID, relationType)
	}

	keyRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		return nil, nodeOperationFailure(
			ctx,
			"create relationship range for node "+nodeID.String(),
			err,
		)
	}

	items, err := transaction.GetRange(keyRange, fdb.RangeOptions{Limit: limit}).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(ctx, "read relationships of node "+nodeID.String(), err)
	}

	edges := make([]deleteEdge, 0, len(items))
	for _, item := range items {
		relationType, otherID, err := decodeDeleteEdge(ctx, item.Key)
		if err != nil {
			return nil, err
		}

		if incoming {
			edges = append(
				edges,
				deleteEdge{SourceID: otherID, RelationType: relationType, TargetID: nodeID},
			)
		} else {
			edges = append(
				edges,
				deleteEdge{SourceID: nodeID, RelationType: relationType, TargetID: otherID},
			)
		}
	}

	return edges, nil
}

// decodeDeleteEdge returns the relation type and the other end of one
// forward or reverse relationship key.
func decodeDeleteEdge(ctx context.Context, key fdb.Key) (string, uuid.UUID, error) {
	values, err := tuple.Unpack(stripPrefix(key))
	if err != nil {
		return "", uuid.Nil, searchReadFailure(ctx, "unpack relationship key", err)
	}

	if len(values) < relationshipFields {
		return "", uuid.Nil, searchReadFailure(
			ctx,
			"decode relationship key",
			fmt.Errorf("%w %d tuple elements", errRelationshipKeyHas, len(values)),
		)
	}

	relationType, isText := values[3].(string)
	if !isText {
		return "", uuid.Nil, searchReadFailure(
			ctx,
			"decode relationship key",
			fmt.Errorf("%w %T, not a string", errRelationshipTypeIs, values[3]),
		)
	}

	otherID, err := edgeEnd(ctx, key)
	if err != nil {
		return "", uuid.Nil, err
	}

	return relationType, otherID, nil
}

// clearDeleteEdges clears the forward and reverse key of every edge inside
// tr and records each stored relationship deletion in changes. When search
// work is enabled, it schedules access work for both ends of every cleared
// edge.
func (s *NodeDeleteStore) clearDeleteEdges(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	edges []deleteEdge,
	changes *mutationAudit,
) error {
	removed := make([]*node.Relationship, 0, len(edges))
	for _, edge := range edges {
		removed = append(
			removed,
			&node.Relationship{
				OrgID:        orgID,
				SourceID:     edge.SourceID,
				RelationType: edge.RelationType,
				TargetID:     edge.TargetID,
				CreatedBy:    uuid.Nil,
				CreatedAt:    time.Time{},
				Props:        map[string]json.RawMessage{},
			},
		)
	}

	if err := removeRelationships(ctx, transaction, removed, changes); err != nil {
		return err
	}

	if !s.nodes.searchWork || len(removed) == 0 {
		return nil
	}

	return scheduleRelatedSearchWork(
		ctx,
		transaction,
		s.nodes.clock.Now(),
		[]node.RelationshipChanges{
			{Add: []*node.Relationship{}, Remove: removed},
		},
	)
}
