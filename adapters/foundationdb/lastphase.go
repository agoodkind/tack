package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

// readRepairCheckpoint returns nil if the record does not exist.
func readRepairCheckpoint(
	ctx context.Context,
	tr fdb.Transaction,
	repairID string,
) (*node.RepairCheckpoint, error) {
	encoded, err := tr.Get(fdb.Key(repairCheckpointKey(repairID))).Get()
	if err != nil {
		return nil, searchReadFailure(ctx, "read repair checkpoint "+repairID, err)
	}

	if len(encoded) == 0 {
		return nil, nil
	}

	var checkpoint node.RepairCheckpoint
	if err := json.Unmarshal(encoded, &checkpoint); err != nil {
		wrapped := fmt.Errorf("decode repair checkpoint %s: %w", repairID, err)
		slog.ErrorContext(
			ctx,
			"repair.checkpoint.decode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("repair_id", repairID),
		)

		return nil, loggedSearchError{err: wrapped}
	}

	return &checkpoint, nil
}

func repairCheckpointConflict(
	ctx context.Context,
	next node.RepairCheckpoint,
	reason string,
) error {
	wrapped := fmt.Errorf(
		"advance repair checkpoint %s to %s: %s: %w",
		next.RepairID,
		next.Phase,
		reason,
		domain.ErrConflict,
	)
	slog.ErrorContext(
		ctx,
		"repair.checkpoint.conflict",
		slog.String("err", wrapped.Error()),
		slog.String("repair_id", next.RepairID),
	)

	return loggedSearchError{err: wrapped}
}
