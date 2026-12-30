package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// AllocateSequence atomically increments and returns the next sequence
// number.
//
// The transaction also writes one change event with the old and new counter
// values. It refuses to change the counter when ctx lacks a mutation
// operation.
//
//   - A counter at 8 advances to 9.
func (s *NodeStore) AllocateSequence(
	ctx context.Context,
	orgID uuid.UUID,
	scopeNodeID uuid.UUID,
	nodeType string,
) (int64, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.allocate_sequence")(&operationErr)
	seq, operationErr := s.allocateSequence(ctx, orgID, scopeNodeID, nodeType)

	return seq, operationErr
}

// AllocateSequenceByKey atomically increments the sequence stored under
// counterKey and returns the incremented value.
//
// The transaction also writes one change event with the old and new counter
// values. It refuses to change the counter when ctx lacks a mutation
// operation.
//
//   - A counter at 12 advances to 13.
func (s *NodeStore) AllocateSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
) (int64, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.allocate_sequence_by_key")(&operationErr)
	seq, operationErr := s.allocateSequenceByKey(ctx, orgID, counterKey)

	return seq, operationErr
}

func (s *NodeStore) allocateSequence(
	ctx context.Context,
	orgID uuid.UUID,
	scopeNodeID uuid.UUID,
	nodeType string,
) (int64, error) {
	var seq int64
	var err error
	key := fdb.Key(sequenceKey(orgID, scopeNodeID, nodeType))
	seq, _, err = s.writeSequenceWithAudit(
		ctx,
		orgID,
		"node.allocate_sequence",
		key,
		scopeSequenceTarget(orgID, scopeNodeID, nodeType),
		incrementSequence,
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return 0, err
		}

		wrapped := fmt.Errorf("fdb allocate sequence: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.allocate_sequence_failed",
			slog.String("err", wrapped.Error()),
			slog.String("org_id", orgID.String()),
		)

		return 0, wrapped
	}

	return seq, nil
}

func (s *NodeStore) allocateSequenceByKey(
	ctx context.Context,
	orgID uuid.UUID,
	counterKey string,
) (int64, error) {
	var seq int64
	var err error
	seq, _, err = s.writeSequenceWithAudit(
		ctx,
		orgID,
		"node.allocate_sequence_by_key",
		fdb.Key(sequenceByKeyKey(orgID, counterKey)),
		keySequenceTarget(orgID, counterKey),
		incrementSequence,
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return 0, err
		}

		wrapped := fmt.Errorf("fdb allocate sequence for %q: %w", counterKey, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.allocate_sequence_by_key_failed",
			slog.String("counter_key", counterKey),
			slog.String("err", wrapped.Error()),
		)

		return 0, wrapped
	}

	return seq, nil
}
