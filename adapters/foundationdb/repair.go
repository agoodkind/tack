package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

func repairCheckpointKey(repairID string) []byte {
	return withPrefix(tuple.Tuple{keyRepairCheckpoint, repairID}.Pack())
}

// RepairStore reads repair evidence and manages checkpoints for reviewed
// repairs.
type RepairStore struct {
	db fdb.Database
}

// Repairs returns a repair store that uses the shared database connection.
//
// The store checks progress before advancing a checkpoint.
//
//   - The store can resume a repair from its checkpoint.
func (s *Stores) Repairs() *RepairStore {
	return &RepairStore{db: s.db}
}

// RepairCheckpoint reads the checkpoint for repairID.
//
// It returns nil if the checkpoint does not exist.
//
//   - A missing repair returns nil.
func (s *RepairStore) RepairCheckpoint(
	ctx context.Context,
	repairID string,
) (*node.RepairCheckpoint, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.repair_checkpoint.get")(&operationErr)
	checkpoint, operationErr := s.repairCheckpoint(ctx, repairID)

	return checkpoint, operationErr
}

// AdvanceRepairCheckpoint writes next if the stored phase equals previous,
// the node ID and source digest match next, and next.Phase ranks higher.
//
// An empty previous requires that the checkpoint does not exist. If any
// check fails, it returns an error that wraps [domain.ErrConflict] and does
// not write the checkpoint.
//
//   - A stale checkpoint cannot overwrite a later phase.
func (s *RepairStore) AdvanceRepairCheckpoint(
	ctx context.Context,
	previous node.RepairPhase,
	next node.RepairCheckpoint,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.repair_checkpoint.advance")(&operationErr)
	operationErr = s.advanceRepairCheckpoint(ctx, previous, next)

	return operationErr
}

func advanceRepairCheckpoint(
	ctx context.Context,
	transaction fdb.Transaction,
	previous node.RepairPhase,
	next node.RepairCheckpoint,
) error {
	stored, err := readRepairCheckpoint(ctx, transaction, next.RepairID)
	if err != nil {
		return err
	}

	storedPhase := node.RepairPhase("")
	if stored != nil {
		storedPhase = stored.Phase
	}

	if storedPhase != previous {
		return repairCheckpointConflict(
			ctx,
			next,
			fmt.Sprintf("stored phase %q, expected %q", storedPhase, previous),
		)
	}

	if stored != nil && (stored.SourceDigest != next.SourceDigest || stored.NodeID != next.NodeID) {
		return repairCheckpointConflict(ctx, next, "stored node or source digest differs")
	}

	if !next.Phase.Follows(storedPhase) {
		return repairCheckpointConflict(
			ctx,
			next,
			fmt.Sprintf("phase %q cannot follow %q", next.Phase, storedPhase),
		)
	}

	encoded, err := json.Marshal(next)
	if err != nil {
		wrapped := fmt.Errorf("encode repair checkpoint %s: %w", next.RepairID, err)
		slog.ErrorContext(
			ctx,
			"repair.checkpoint.encode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("repair_id", next.RepairID),
		)

		return loggedSearchError{err: wrapped}
	}

	transaction.Set(fdb.Key(repairCheckpointKey(next.RepairID)), encoded)

	return nil
}

func (s *RepairStore) repairCheckpoint(
	ctx context.Context,
	repairID string,
) (*node.RepairCheckpoint, error) {
	var checkpoint *node.RepairCheckpoint
	err := runNodeReadTransaction(
		ctx,
		s.db,
		"read repair checkpoint "+repairID,
		func(tr fdb.Transaction) error {
			var readErr error
			checkpoint, readErr = readRepairCheckpoint(ctx, tr, repairID)

			return readErr
		},
	)
	if err != nil {
		return nil, err
	}

	return checkpoint, nil
}

func (s *RepairStore) advanceRepairCheckpoint(
	ctx context.Context,
	previous node.RepairPhase,
	next node.RepairCheckpoint,
) error {
	return runNodeMutation(
		ctx,
		s.db,
		"advance repair checkpoint "+next.RepairID,
		func(tr fdb.Transaction) error {
			return advanceRepairCheckpoint(ctx, tr, previous, next)
		},
	)
}
