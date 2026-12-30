package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// ListBySource reads outgoing edges for a source node.
//
// The relation type can restrict the range of forward keys.
//
//   - An edge from A to B appears under A.
func (s *RelationshipStore) ListBySource(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
) ([]*node.Relationship, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.relationship.list_by_source")(&operationErr)
	rels, operationErr := s.listBySource(ctx, orgID, sourceID, relationType)

	return rels, operationErr
}

func (s *RelationshipStore) listBySource(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
) ([]*node.Relationship, error) {
	var rels []*node.Relationship
	prefixRange, err := fdb.PrefixRange(relationshipPrefixBySource(orgID, sourceID, relationType))
	if err != nil {
		return nil, nodeOperationFailure(
			ctx,
			"create the relationship range of node "+sourceID.String(),
			err,
		)
	}

	begin := fdb.FirstGreaterOrEqual(prefixRange.Begin)
	end := fdb.FirstGreaterOrEqual(prefixRange.End)

	for {
		var kvs []fdb.KeyValue
		err = runNodeReadTransaction(
			ctx,
			s.db,
			"list relationships by source",
			func(tr fdb.Transaction) error {
				var readErr error
				kvs, readErr = tr.GetRange(
					fdb.SelectorRange{Begin: begin, End: end},
					fdb.RangeOptions{Limit: maxRelationshipPage},
				).GetSliceWithError()
				if readErr != nil {
					return searchReadFailure(
						ctx,
						"read relationships of node "+sourceID.String(),
						readErr,
					)
				}

				return nil
			},
		)
		if err != nil {
			return nil, err
		}

		rels = append(rels, decodeRelationships(kvs)...)
		if len(kvs) < maxRelationshipPage {
			return rels, nil
		}

		begin = fdb.FirstGreaterThan(kvs[len(kvs)-1].Key)
	}
}
