package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// ListByTarget reads the reverse keys of targetID, which store empty
// values, and then reads the forward values in bounded page transactions.
//
// The forward records supply the relationship metadata.
//
//   - An edge from A to B appears under B.
func (s *RelationshipStore) ListByTarget(
	ctx context.Context,
	orgID uuid.UUID,
	targetID uuid.UUID,
	relationType string,
) ([]*node.Relationship, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.relationship.list_by_target")(&operationErr)
	rels, operationErr := s.listByTarget(ctx, orgID, targetID, relationType)

	return rels, operationErr
}

// readRelationshipsByTargetPage reads one bounded page of reverse keys in
// selection and issues parallel forward reads for their values inside tr. It
// skips a relationship if it cannot decode the key or parse its source ID.
// It also skips a relationship if the forward value is empty or it cannot
// read or decode it.
func readRelationshipsByTargetPage(
	ctx context.Context,
	transaction fdb.Transaction,
	selection fdb.SelectorRange,
	orgID uuid.UUID,
	targetID uuid.UUID,
) ([]*node.Relationship, fdb.Key, int, error) {
	revKVs, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: maxRelationshipPage},
	).GetSliceWithError()
	if err != nil {
		return nil, nil, 0, searchReadFailure(
			ctx,
			"read relationships to node "+targetID.String(),
			err,
		)
	}

	futures := make([]fdb.FutureByteSlice, 0, len(revKVs))
	for _, entry := range revKVs {
		fields, terr := tuple.Unpack(stripPrefix(entry.Key))
		if terr != nil || len(fields) < 5 {
			continue
		}

		relType, _ := fields[3].(string)
		sourceStr, _ := fields[4].(string)
		sourceID, perr := uuid.Parse(sourceStr)
		if perr != nil {
			continue
		}

		futures = append(
			futures,
			transaction.Get(fdb.Key(relationshipKey(orgID, sourceID, relType, targetID))),
		)
	}

	relationships := make([]*node.Relationship, 0, len(futures))
	for _, future := range futures {
		fwd, err := future.Get()
		if err != nil || len(fwd) == 0 {
			continue
		}

		var rel node.Relationship
		if err := json.Unmarshal(fwd, &rel); err != nil {
			continue
		}

		relationships = append(relationships, &rel)
	}

	var lastKey fdb.Key
	if len(revKVs) > 0 {
		lastKey = revKVs[len(revKVs)-1].Key
	}

	return relationships, lastKey, len(revKVs), nil
}

func decodeRelationships(kvs []fdb.KeyValue) []*node.Relationship {
	rels := make([]*node.Relationship, 0, len(kvs))
	for _, entry := range kvs {
		if len(entry.Value) == 0 {
			continue
		}

		var rel node.Relationship
		if err := json.Unmarshal(entry.Value, &rel); err != nil {
			continue
		}

		rels = append(rels, &rel)
	}

	return rels
}

func (s *RelationshipStore) listByTarget(
	ctx context.Context,
	orgID uuid.UUID,
	targetID uuid.UUID,
	relationType string,
) ([]*node.Relationship, error) {
	var rels []*node.Relationship
	revPR, err := fdb.PrefixRange(relationshipReversePrefixByTarget(orgID, targetID, relationType))
	if err != nil {
		return nil, nodeOperationFailure(
			ctx,
			"create the reverse relationship range of node "+targetID.String(),
			err,
		)
	}

	begin := fdb.FirstGreaterOrEqual(revPR.Begin)
	end := fdb.FirstGreaterOrEqual(revPR.End)

	for {
		var page []*node.Relationship
		var lastKey fdb.Key
		var count int
		err = runNodeReadTransaction(
			ctx,
			s.db,
			"list relationships by target",
			func(tr fdb.Transaction) error {
				var readErr error
				page, lastKey, count, readErr = readRelationshipsByTargetPage(
					ctx,
					tr,
					fdb.SelectorRange{Begin: begin, End: end},
					orgID,
					targetID,
				)

				return readErr
			},
		)
		if err != nil {
			return nil, err
		}

		rels = append(rels, page...)
		if count < maxRelationshipPage {
			return rels, nil
		}

		begin = fdb.FirstGreaterThan(lastKey)
	}
}
