package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain/node"
)

// readOutgoingSnapshots reads relationships of relationType from nodeID inside
// transaction, bounded by node.MutationEdgeLimit.
func readOutgoingSnapshots(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	relationType string,
) ([]node.RelationshipSnapshot, error) {
	items, _, err := readBoundedOutgoingItems(ctx, transaction, orgID, nodeID, relationType)
	if err != nil {
		return nil, err
	}

	return decodeRelationshipSnapshots(ctx, items)
}

// readBoundedOutgoingSnapshots reads outgoing relationships from nodeID inside
// transaction, bounded by node.MutationEdgeLimit. When the outgoing count
// exceeds the limit, it reports true and returns only outgoing child_of
// relationships so ParentID and parent updates stay exact.
func readBoundedOutgoingSnapshots(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) ([]node.RelationshipSnapshot, bool, error) {
	items, overflow, err := readBoundedOutgoingItems(ctx, transaction, orgID, nodeID, "")
	if err != nil {
		return nil, false, err
	}

	if overflow {
		childItems, _, childErr := readBoundedOutgoingItems(
			ctx,
			transaction,
			orgID,
			nodeID,
			node.RelChildOf,
		)
		if childErr != nil {
			return nil, false, childErr
		}

		snapshots, decodeErr := decodeRelationshipSnapshots(ctx, childItems)
		if decodeErr != nil {
			return nil, false, decodeErr
		}

		return snapshots, true, nil
	}

	snapshots, decodeErr := decodeRelationshipSnapshots(ctx, items)
	if decodeErr != nil {
		return nil, false, decodeErr
	}

	return snapshots, false, nil
}

func readBoundedOutgoingItems(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	relationType string,
) ([]fdb.KeyValue, bool, error) {
	keyRange, err := fdb.PrefixRange(relationshipPrefixBySource(orgID, nodeID, relationType))
	if err != nil {
		return nil, false, nodeOperationFailure(
			ctx,
			"create relationship range for node "+nodeID.String(),
			err,
		)
	}

	limit := node.MutationEdgeLimit + 1
	items, err := transaction.GetRange(
		keyRange,
		fdb.RangeOptions{Limit: limit},
	).GetSliceWithError()
	if err != nil {
		return nil, false, searchReadFailure(
			ctx,
			"read relationships of node "+nodeID.String(),
			err,
		)
	}

	if len(items) > node.MutationEdgeLimit {
		return items[:node.MutationEdgeLimit], true, nil
	}

	return items, false, nil
}

func decodeRelationshipSnapshots(
	ctx context.Context,
	items []fdb.KeyValue,
) ([]node.RelationshipSnapshot, error) {
	snapshots := make([]node.RelationshipSnapshot, 0, len(items))
	for _, item := range items {
		snapshot, err := decodeRelationshipSnapshot(ctx, item.Value)
		if err != nil {
			return nil, err
		}

		snapshots = append(snapshots, snapshot)
	}

	return snapshots, nil
}

// readIncomingSnapshots reads relationships to nodeID inside transaction. If
// their
// count exceeds node.MutationEdgeLimit, it reports true and does not return
// relationships. readDeleteEdges reads more than that limit.
func readIncomingSnapshots(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) ([]node.RelationshipSnapshot, bool, error) {
	edges, err := readDeleteEdges(ctx, transaction, orgID, nodeID, "", true)
	if err != nil {
		return nil, false, err
	}

	if len(edges) > node.MutationEdgeLimit {
		return nil, true, nil
	}

	futures := make([]fdb.FutureByteSlice, 0, len(edges))
	for _, edge := range edges {
		futures = append(
			futures,
			transaction.Get(
				fdb.Key(relationshipKey(orgID, edge.SourceID, edge.RelationType, edge.TargetID)),
			),
		)
	}

	snapshots := make([]node.RelationshipSnapshot, 0, len(edges))

	for position, future := range futures {
		metadata, err := future.Get()
		if err != nil {
			return nil, false, searchReadFailure(
				ctx,
				"read relationship from "+edges[position].SourceID.String(),
				err,
			)
		}

		snapshot, err := decodeRelationshipSnapshot(ctx, metadata)
		if err != nil {
			return nil, false, err
		}

		snapshots = append(snapshots, snapshot)
	}

	return snapshots, false, nil
}

// decodeRelationshipSnapshot decodes the stored metadata of one relationship
// and returns the relationship with its digest.
func decodeRelationshipSnapshot(
	ctx context.Context,
	metadata []byte,
) (node.RelationshipSnapshot, error) {
	var relationship node.Relationship
	if err := json.Unmarshal(metadata, &relationship); err != nil {
		return node.RelationshipSnapshot{}, nodeOperationFailure(
			ctx,
			"decode relationship metadata",
			err,
		)
	}

	return node.RelationshipSnapshot{
		Relationship: relationship,
		Digest:       node.RelationshipDigest(metadata),
	}, nil
}
