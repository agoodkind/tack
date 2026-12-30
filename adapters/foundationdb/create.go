package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// CreateAtomic writes a node and its initial indexes and relationships in
// one transaction.
//
// When search work is enabled, the same transaction also schedules search
// work for the node.
//
//   - A failed write leaves the initial relationships absent.
func (s *NodeStore) CreateAtomic(
	ctx context.Context,
	current *node.Node,
	view *node.View,
	relationships []*node.Relationship,
	indexedProps []string,
	referenceKeys []node.ReferenceKey,
	idempotency *node.IdempotencyRecord,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.create_atomic")(&operationErr)
	operationErr = s.createAtomic(
		ctx,
		current,
		view,
		relationships,
		indexedProps,
		referenceKeys,
		idempotency,
	)

	return operationErr
}

func (s *NodeStore) createAtomic(
	ctx context.Context,
	current *node.Node,
	view *node.View,
	relationships []*node.Relationship,
	indexedProps []string,
	referenceKeys []node.ReferenceKey,
	idempotency *node.IdempotencyRecord,
) error {
	changes, err := beginMutationAudit(ctx, current.OrgID)
	if err != nil {
		return err
	}

	for _, relationship := range relationships {
		if relationship.OrgID == uuid.Nil {
			relationship.OrgID = current.OrgID
		}
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"create node "+current.ID.String()+" atomically",
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			strict, err := s.fenceAttempt(ctx, transaction, current.OrgID, current.ID)
			if err != nil {
				return err
			}

			if err := writeCreateIdempotency(
				ctx,
				transaction,
				current.OrgID,
				idempotency,
			); err != nil {
				return err
			}

			source, err := transaction.Get(
				fdb.Key(nodeInstanceKey(current.OrgID, current.NodeType, current.ID)),
			).Get()
			if err != nil {
				return searchReadFailure(ctx, "read node "+current.ID.String(), err)
			}

			encoded, err := writeNodeRecords(ctx, transaction, current, view)
			if err != nil {
				return err
			}

			writeCreatePropertyIndexes(transaction, current, indexedProps)
			if err := claimReferenceKeys(
				transaction,
				current.OrgID,
				current.ID,
				referenceKeys,
			); err != nil {
				return err
			}

			if err := addRelationships(ctx, transaction, relationships, changes); err != nil {
				return err
			}

			if err := checkStrictWrite(
				ctx,
				transaction,
				strict,
				current,
				[]node.RelationshipChanges{{Add: relationships, Remove: nil}},
			); err != nil {
				return err
			}

			if s.searchWork {
				if _, err := scheduleSearchChange(
					ctx,
					transaction,
					s.clock.Now(),
					current.OrgID,
					current.ID,
					searchChangeContent,
				); err != nil {
					return err
				}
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
