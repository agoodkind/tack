package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// SetReferenceKeys replaces the rendered references owned by a node.
//
// The transaction updates both ownership indexes.
//
//   - A new reference can replace the previous reference.
func (s *NodeStore) SetReferenceKeys(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	keys []node.ReferenceKey,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.set_reference_keys")(&operationErr)
	operationErr = s.setReferenceKeys(ctx, orgID, nodeID, keys)

	return operationErr
}

// EnsurePropertyIndex writes secondary-index entries for the selected
// properties.
//
// Each entry identifies a node by its property value.
//
//   - An indexed name gains an entry for its current value.
func (s *NodeStore) EnsurePropertyIndex(
	ctx context.Context,
	current *node.Node,
	indexedProps []string,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.ensure_property_index")(&operationErr)
	operationErr = s.ensurePropertyIndex(ctx, current, indexedProps)

	return operationErr
}

func (s *NodeStore) setReferenceKeys(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	keys []node.ReferenceKey,
) error {
	changes, err := beginMutationAudit(ctx, orgID)
	if err != nil {
		return err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"node.set_reference_keys",
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			if _, err := s.fenceAttempt(ctx, transaction, orgID, nodeID); err != nil {
				return err
			}

			before, err := readOwnedReferences(ctx, transaction, orgID, nodeID)
			if err != nil {
				return err
			}

			if err := writeReferenceKeys(transaction, orgID, nodeID, keys); err != nil {
				return err
			}

			if err := recordReferenceChange(
				ctx,
				transaction,
				changes,
				orgID,
				nodeID,
				before,
				keys,
			); err != nil {
				return err
			}

			return changes.append(ctx, transaction)
		},
	)
	if err == nil {
		changes.finish(ctx)
	}

	if err != nil {
		if searchFailureWasLogged(err) {
			return err
		}

		wrapped := fmt.Errorf("set references for node %s: %w", nodeID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.reference.set_failed",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", nodeID.String()),
		)

		return wrapped
	}

	return nil
}

func (s *NodeStore) ensurePropertyIndex(
	ctx context.Context,
	current *node.Node,
	indexedProps []string,
) error {
	err := runNodeMutation(
		ctx,
		s.db,
		"node.ensure_property_index",
		func(tr fdb.Transaction) error {
			if _, err := s.fenceAttempt(ctx, tr, current.OrgID, current.ID); err != nil {
				return err
			}

			writeCreatePropertyIndexes(tr, current, indexedProps)

			return nil
		},
	)
	if err != nil {
		return nodeOperationFailure(ctx, "ensure property index", err)
	}

	return nil
}
