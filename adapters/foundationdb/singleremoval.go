package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// DeleteNode deletes exactly one node and its relationships in one
// transaction.
//
// Each attempt rereads the source, expected graph records, and
// relationships from and to the node. It returns an error that wraps
// domain.ErrFailedPrecondition if the node has a hierarchy child or more
// than MutationEdgeLimit relationships in one direction. It returns an
// error that wraps domain.ErrConflict if a relationship differs from the
// graph expectation.
//
//   - The deletion removes the edges of one node.
func (s *NodeStore) DeleteNode(
	ctx context.Context,
	plan node.DeletionPlan,
) (node.MutationReceipt, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.delete_node")(&operationErr)
	receipt, operationErr := s.deleteNode(ctx, plan)

	return receipt, operationErr
}

func (s *NodeStore) deleteNode(
	ctx context.Context,
	plan node.DeletionPlan,
) (node.MutationReceipt, error) {
	var receipt node.MutationReceipt
	changes, err := beginMutationAudit(ctx, plan.OrgID)
	if err != nil {
		return node.MutationReceipt{}, err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"delete node "+plan.NodeID.String(),
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			var attemptErr error
			receipt, attemptErr = s.deleteNodeAttempt(ctx, transaction, plan, changes)
			if attemptErr != nil {
				return attemptErr
			}

			return changes.append(ctx, transaction)
		},
	)
	if err != nil {
		return node.MutationReceipt{}, err
	}

	changes.finish(ctx)

	return receipt, nil
}

// deleteNodeAttempt runs one attempt of plan inside tr and records node and
// relationship deletions in changes.
func (s *NodeStore) deleteNodeAttempt(
	ctx context.Context,
	transaction fdb.Transaction,
	plan node.DeletionPlan,
	changes *mutationAudit,
) (node.MutationReceipt, error) {
	none := node.MutationReceipt{
		OrgID:        plan.OrgID,
		NodeID:       plan.NodeID,
		SourceDigest: node.Digest{},
		ResultDigest: node.Digest{},
	}
	if plan.Source.Absent {
		return none, mutationRefusal(
			ctx,
			plan.NodeID,
			"a deletion requires an expected stored node",
			domain.ErrInvalidArgument,
		)
	}

	source, err := readMutationSource(ctx, transaction, plan.OrgID, plan.NodeID)
	if err != nil {
		return none, err
	}

	if err := checkSource(ctx, plan.NodeID, plan.Source, source); err != nil {
		return none, err
	}

	if _, err := checkGraphRecords(
		ctx,
		transaction,
		plan.OrgID,
		plan.NodeID,
		plan.Graph.Records,
	); err != nil {
		return none, err
	}

	outgoing, err := readOutgoingSnapshots(ctx, transaction, plan.OrgID, plan.NodeID, "")
	if err != nil {
		return none, err
	}

	incoming, overflow, err := readIncomingSnapshots(ctx, transaction, plan.OrgID, plan.NodeID)
	if err != nil {
		return none, err
	}

	if overflow || len(outgoing) > node.MutationEdgeLimit {
		return none, mutationRefusal(
			ctx,
			plan.NodeID,
			"the node has more relationships than one transaction deletes",
			domain.ErrFailedPrecondition,
		)
	}

	if err := refuseHierarchyChild(ctx, transaction, plan, incoming); err != nil {
		return none, err
	}

	if err := refuseReferencedNode(ctx, transaction, plan.OrgID, source); err != nil {
		return none, err
	}

	if !outgoingMatches(plan.Graph.Relationships, outgoing) ||
		!incomingMatches(plan.Graph.Incoming, incoming) {
		return none, mutationRefusal(
			ctx,
			plan.NodeID,
			"the stored relationships differ from the graph expectation",
			domain.ErrConflict,
		)
	}

	if _, err := s.fenceAttempt(ctx, transaction, plan.OrgID, plan.NodeID); err != nil {
		return none, err
	}

	if err := advanceMutationCheckpoint(ctx, transaction, plan.Checkpoint, nil); err != nil {
		return none, err
	}

	if err := s.clearNode(ctx, transaction, &source.Node, changes); err != nil {
		return none, err
	}

	none.SourceDigest = node.PrimaryDigest(source.Encoding)

	return none, nil
}
