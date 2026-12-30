package foundationdb

import (
	"context"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// readRolloutAffected reads at most limit nodes from the affected set of one
// rollout generation in key order.
func readRolloutAffected(
	ctx context.Context,
	transaction fdb.ReadTransaction,
	authorityID uuid.UUID,
	generation int64,
	limit int,
) ([]uuid.UUID, error) {
	keyRange, err := fdb.PrefixRange(searchRolloutAffectedPrefix(authorityID, generation))
	if err != nil {
		return nil, searchReadFailure(
			ctx,
			"create affected node range of authority "+authorityID.String(),
			err,
		)
	}

	items, err := transaction.GetRange(keyRange, fdb.RangeOptions{Limit: limit}).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(
			ctx,
			"read affected nodes of authority "+authorityID.String(),
			err,
		)
	}

	nodes := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		values, unpackErr := tuple.Unpack(stripPrefix(item.Key))
		if unpackErr != nil {
			return nil, searchReadFailure(
				ctx,
				fmt.Sprintf("unpack affected node key %x of authority %s", item.Key, authorityID),
				unpackErr,
			)
		}

		nodeText, isText := "", false
		if len(values) == rolloutAffectedKeyElements {
			nodeText, isText = values[rolloutAffectedKeyElements-1].(string)
		}

		nodeID, parseErr := uuid.Parse(nodeText)
		if !isText || parseErr != nil {
			return nil, searchReadFailure(
				ctx,
				"decode affected node key of authority "+authorityID.String(),
				fmt.Errorf("affected key %x %w", item.Key, errHasNoNodeIdentifier),
			)
		}

		nodes = append(nodes, nodeID)
	}

	return nodes, nil
}

// removeRolloutAffected removes one node from the affected set.
func removeRolloutAffected(
	tr fdb.Transaction,
	authorityID uuid.UUID,
	generation int64,
	nodeID uuid.UUID,
) {
	tr.Clear(fdb.Key(searchRolloutAffectedKey(authorityID, generation, nodeID)))
}

// clearRolloutAffected clears the affected set and recording counter of one
// rollout generation.
func clearRolloutAffected(
	ctx context.Context,
	transaction fdb.Transaction,
	authorityID uuid.UUID,
	generation int64,
) error {
	keyRange, err := fdb.PrefixRange(searchRolloutAffectedPrefix(authorityID, generation))
	if err != nil {
		return searchReadFailure(
			ctx,
			"create affected node range of authority "+authorityID.String(),
			err,
		)
	}

	transaction.ClearRange(keyRange)
	transaction.Clear(fdb.Key(searchRolloutAffectedCountKey(authorityID, generation)))

	return nil
}

// AffectedNodes reads the recording counter and at most 257 affected set
// entries for the current rollout generation of authorityID.
//
// The generation keeps earlier rollouts separate.
//
//   - A page can identify two nodes with changed access.
func (s *SearchAccessRolloutStore) AffectedNodes(
	ctx context.Context,
	authorityID uuid.UUID,
) (searchdomain.AffectedNodes, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.affected_nodes")(&operationErr)
	affected, operationErr := s.affectedNodes(ctx, authorityID)

	return affected, operationErr
}

func (s *SearchAccessRolloutStore) affectedNodes(
	ctx context.Context,
	authorityID uuid.UUID,
) (searchdomain.AffectedNodes, error) {
	var affected searchdomain.AffectedNodes
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, readErr := readRollout(ctx, transaction, authorityID)
			if readErr != nil {
				return readErr
			}

			recorded, readErr := readRolloutAffectedCount(
				ctx,
				transaction,
				authorityID,
				record.Generation,
			)
			if readErr != nil {
				return readErr
			}

			nodes, readErr := readRolloutAffected(
				ctx,
				transaction,
				authorityID,
				record.Generation,
				searchRolloutAffectedLimit+1,
			)
			affected = searchdomain.AffectedNodes{Recorded: recorded, Nodes: nodes}

			return readErr
		},
	)
	if err != nil {
		return affected, searchStorageError(
			ctx,
			"search.rollout.affected_read_failed",
			"read affected nodes of authority "+authorityID.String(),
			uuid.Nil,
			err,
		)
	}

	return affected, nil
}
