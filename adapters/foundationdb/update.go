package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// UpdateAtomic stores a node and reconciles its indexes and relationships
// in one transaction.
//
// When search work is enabled, the same transaction also schedules search
// work for the node and the endpoints of each changed relationship. The
// transaction writes one change event for the node when its stored value
// changes and one for each changed relationship.
//
//   - Renaming a node to Budget updates both copies of its name.
func (s *NodeStore) UpdateAtomic(
	ctx context.Context,
	current *node.Node,
	view *node.View,
	oldProps map[string]json.RawMessage,
	indexedProps []string,
	referenceKeys []node.ReferenceKey,
	relationshipChanges ...node.RelationshipChanges,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.update_atomic")(&operationErr)
	operationErr = s.updateAtomic(
		ctx,
		nil,
		current,
		view,
		oldProps,
		indexedProps,
		referenceKeys,
		relationshipChanges,
	)

	return operationErr
}

// updateAtomic performs the UpdateAtomic write. When readDigest is not nil,
// updateAtomic compares it with the stored record digest inside the write
// transaction. If the digests differ, updateAtomic returns an error that
// wraps domain.ErrConflict and does not write any changes.
func (s *NodeStore) updateAtomic(
	ctx context.Context,
	readDigest *node.Digest,
	current *node.Node,
	view *node.View,
	oldProps map[string]json.RawMessage,
	indexedProps []string,
	referenceKeys []node.ReferenceKey,
	relationshipChanges []node.RelationshipChanges,
) error {
	changes, err := beginMutationAudit(ctx, current.OrgID)
	if err != nil {
		return err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"update node "+current.ID.String()+" atomically",
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			source, err := transaction.Get(
				fdb.Key(nodeInstanceKey(current.OrgID, current.NodeType, current.ID)),
			).Get()
			if err != nil {
				return searchReadFailure(ctx, "read node "+current.ID.String(), err)
			}

			if readDigest != nil && node.PrimaryDigest(source) != *readDigest {
				return mutationRefusal(
					ctx,
					current.ID,
					"stored node changed after the command read it; "+
						"the operator must run the command again to read the current record",
					domain.ErrConflict,
				)
			}

			strict, err := s.fenceAttempt(ctx, transaction, current.OrgID, current.ID)
			if err != nil {
				return err
			}

			encoded, err := writeNodeRecords(ctx, transaction, current, view)
			if err != nil {
				return err
			}

			reconcilePropertyIndexes(transaction, current, oldProps, indexedProps)
			if referenceKeys != nil {
				if err := writeReferenceKeys(
					transaction,
					current.OrgID,
					current.ID,
					referenceKeys,
				); err != nil {
					return err
				}
			}

			if err := applyRelationshipChanges(
				ctx,
				transaction,
				relationshipChanges,
				changes,
			); err != nil {
				return err
			}

			if err := checkStrictWrite(
				ctx,
				transaction,
				strict,
				current,
				relationshipChanges,
			); err != nil {
				return err
			}

			if err := s.scheduleUpdatedNode(
				ctx,
				transaction,
				current,
				relationshipChanges,
			); err != nil {
				return err
			}

			return recordNodeChange(ctx, transaction, changes, current, source, encoded)
		},
	)
	if err != nil {
		return err
	}

	changes.finish(ctx)

	return nil
}
