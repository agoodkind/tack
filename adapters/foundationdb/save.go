package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
)

func (s *NodeStore) set(ctx context.Context, current *node.Node, view *node.View) error {
	changes, err := beginMutationAudit(ctx, current.OrgID)
	if err != nil {
		return err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"set node "+current.ID.String(),
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			strict, err := s.fenceAttempt(ctx, transaction, current.OrgID, current.ID)
			if err != nil {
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

			if err := checkStrictRecord(ctx, transaction, strict, current); err != nil {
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

			if err := changes.record(nodeTarget(current), source, encoded); err != nil {
				return nodeOperationFailure(
					ctx,
					"record the change of node "+current.ID.String(),
					err,
				)
			}

			return changes.append(ctx, transaction)
		},
	)
	if err != nil {
		return err
	}

	changes.finish(ctx)

	return nil
}
