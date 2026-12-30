package foundationdb

import (
	"context"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// addTargetContribution adds one record's contribution to target.Sum.
// It does not change the sum when target is nil.
func addTargetContribution(
	ctx context.Context,
	target *searchProjectionTarget,
	contribution []byte,
) error {
	if target == nil {
		return nil
	}

	sum, err := replaceContribution(ctx, target.Sum, nil, contribution)
	if err != nil {
		return err
	}

	target.Sum = sum

	return nil
}

// finishMetadataPass completes the metadata pass of state. If state has a
// projection target, it compares the organization's metadata epoch with
// the target's epoch. It restarts the metadata pass if the epoch changed.
// Otherwise, it activates the target. A renderer change selects content
// work for every node. After completing the metadata pass, it starts the
// node pass at Stop.
func finishMetadataPass(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	state *searchScanRecord,
) error {
	target := state.Projection
	if target != nil {
		epoch, err := readSearchCounter(ctx, transaction, searchEpochKey(orgID))
		if err != nil {
			return err
		}

		if epoch != target.Epoch {
			*state = restartProjectionPass(*state, epoch)
			telemetry.L(ctx).InfoContext(
				ctx,
				"search.projection.recompute_restarted",
				slog.String("org_id", orgID.String()),
				slog.Int64("epoch", epoch),
			)

			return nil
		}

		if err := activateProjection(ctx, transaction, orgID, *target, state); err != nil {
			return err
		}
	}

	state.Phase, state.Cursor = scanNodes, state.Stop

	return nil
}

// activateProjection writes target as the organization's projection state.
// It records the current rescan generation as the activation number.
func activateProjection(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	target searchProjectionTarget,
	state *searchScanRecord,
) error {
	previous, _, err := readProjectionState(ctx, transaction, orgID)
	if err != nil {
		return err
	}

	activation, err := readSearchCounter(ctx, transaction, searchScanKey(orgID))
	if err != nil {
		return err
	}

	active := searchProjectionState{
		Renderer:   target.Renderer,
		Format:     target.Format,
		Digest:     target.Sum,
		Activation: activation,
	}
	if err := writeSearchRecord(
		ctx,
		transaction,
		searchProjectionStateKey(orgID),
		active,
	); err != nil {
		return err
	}

	state.Projection = nil
	if previous.Renderer != target.Renderer {
		*state = selectAllContent(*state)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.projection.activated",
		slog.String("org_id", orgID.String()),
		slog.Int("renderer", active.Renderer),
		slog.Int("format", active.Format),
		slog.Int64("activation", activation),
		slog.Int("previous_renderer", previous.Renderer),
	)

	return nil
}
