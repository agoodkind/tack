package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// Delete removes a node, its indexes, and its relationships using bounded
// FoundationDB transactions.
//
// When the node has more than maxDeleteEdgePage relationships in either
// direction, Delete drains excess edges in bounded page transactions before
// clearing the node in a final transaction.
//
//   - Deleting a node also removes its property index entries.
func (s *NodeStore) Delete(ctx context.Context, orgID, nodeID uuid.UUID) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.delete")(&operationErr)
	operationErr = s.delete(ctx, orgID, nodeID)

	return operationErr
}

func (s *NodeStore) delete(ctx context.Context, orgID, nodeID uuid.UUID) error {
	changes, err := beginMutationAudit(ctx, orgID)
	if err != nil {
		return err
	}

	current, err := s.Get(ctx, orgID, nodeID)
	if err != nil || current == nil {
		return err
	}

	deleter := NewNodeDeleteStore(s)
	if err := deleter.drainNodeEdges(ctx, orgID, nodeID, changes); err != nil {
		return err
	}

	transactionErr := runNodeMutation(
		ctx,
		s.db,
		"node.delete",
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			if _, err := s.fenceAttempt(ctx, transaction, orgID, nodeID); err != nil {
				return err
			}

			if err := s.clearNode(ctx, transaction, current, changes); err != nil {
				return err
			}

			return changes.append(ctx, transaction)
		},
	)
	if transactionErr != nil {
		if searchFailureWasLogged(transactionErr) {
			return transactionErr
		}

		err = fmt.Errorf("delete node %s: %w", nodeID, transactionErr)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.delete_failed",
			slog.String("err", err.Error()),
			slog.String("node_id", nodeID.String()),
		)

		return err
	}

	changes.finish(ctx)

	return nil
}

// drainNodeEdges clears incoming and outgoing edges in bounded page
// transactions until at most maxDeleteEdgePage remain in each direction.
func (s *NodeDeleteStore) drainNodeEdges(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	changes *mutationAudit,
) error {
	for {
		drained := false
		err := runNodeMutation(
			ctx,
			s.nodes.db,
			"node.delete_drain_edges",
			func(transaction fdb.Transaction) error {
				changes.startAttempt()
				incoming, readErr := readDeleteEdges(ctx, transaction, orgID, nodeID, "", true)
				if readErr != nil {
					return readErr
				}

				outgoing, readErr := readDeleteEdges(ctx, transaction, orgID, nodeID, "", false)
				if readErr != nil {
					return readErr
				}

				if len(incoming) <= maxDeleteEdgePage && len(outgoing) <= maxDeleteEdgePage {
					return nil
				}

				drained = true
				page := make([]deleteEdge, 0, maxDeleteEdgePage+maxDeleteEdgePage)
				page = append(page, incoming[:min(len(incoming), maxDeleteEdgePage)]...)
				page = append(page, outgoing[:min(len(outgoing), maxDeleteEdgePage)]...)
				if clearErr := s.clearDeleteEdges(
					ctx,
					transaction,
					orgID,
					page,
					changes,
				); clearErr != nil {
					return clearErr
				}

				return changes.append(ctx, transaction)
			},
		)
		if err != nil {
			return err
		}

		if !drained {
			return nil
		}
	}
}
