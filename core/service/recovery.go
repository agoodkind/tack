package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// rebuildRecover restores source writes, deletes the failed target, and ends
// the replacement. The public alias still selects the source in this state.
func (w *SearchWorker) rebuildRecover(
	ctx context.Context,
	work searchdomain.Work,
	rebuild searchdomain.Rebuild,
) error {
	if err := w.engineStep(
		ctx,
		func(operation context.Context) error {
			return w.ports.Replacer.SetWriteBlock(operation, rebuild.SourceIndex, false)
		},
	); err != nil {
		return w.settleEngine(ctx, work, "restore writes to index "+rebuild.SourceIndex, err)
	}

	if err := w.deleteIndex(ctx, rebuild.TargetIndex); err != nil {
		return w.settleEngine(ctx, work, "delete failed target "+rebuild.TargetIndex, err)
	}

	if err := w.ports.Rebuilds.FinishRebuild(ctx, work, rebuild); err != nil {
		return w.settle(ctx, work, "finish failed index replacement", err)
	}

	return nil
}

// advanceRebuild checkpoints next and yields the claim.
func (w *SearchWorker) advanceRebuild(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
	next searchdomain.Rebuild,
) error {
	if err := w.ports.Rebuilds.AdvanceRebuild(ctx, work, read, next); err != nil {
		return w.settle(ctx, work, "advance index replacement to "+string(next.State), err)
	}

	return w.yield(ctx, work)
}

// failRebuild records failure in the durable state. The failed state
// restores source writes and deletes the target on the next claim.
func (w *SearchWorker) failRebuild(
	ctx context.Context,
	work searchdomain.Work,
	rebuild searchdomain.Rebuild,
	operation string,
	cause error,
) error {
	wrapped := fmt.Errorf("%s for index replacement %s: %w", operation, rebuild.ID, cause)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.rebuild.step_failed",
		slog.String("err", wrapped.Error()),
		slog.String("rebuild_id", rebuild.ID.String()),
		slog.String("state", string(rebuild.State)),
	)
	next := rebuild
	next.State, next.Paused, next.Failure = searchdomain.RebuildFailed, false, wrapped.Error()

	return w.advanceRebuild(ctx, work, rebuild, next)
}

func (w *SearchWorker) deleteIndex(
	ctx context.Context,
	index string,
) error {
	return w.engineStep(
		ctx,
		func(operation context.Context) error {
			return w.ports.Replacer.DeleteIndex(operation, index)
		},
	)
}

// engineStep runs one engine operation under the operation timeout.
func (w *SearchWorker) engineStep(ctx context.Context, step func(context.Context) error) error {
	operationContext, cancel := context.WithTimeout(ctx, w.settings.OperationTimeout)
	defer cancel()

	return step(operationContext)
}

// waitRebuild delays the next claim of the replacement without recording a
// failure.
func (w *SearchWorker) waitRebuild(ctx context.Context, work searchdomain.Work) error {
	err := w.ports.Rebuilds.WaitRebuild(ctx, work)
	if err == nil || errors.Is(err, searchdomain.ErrWorkChanged) {
		return nil
	}

	wrapped := fmt.Errorf("delay index replacement: %w", err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.worker.rebuild_wait_failed",
		slog.String("err", wrapped.Error()),
	)

	return loggedWorkerError{err: wrapped}
}
