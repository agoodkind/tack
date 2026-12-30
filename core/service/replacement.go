package service

import (
	"context"
	"errors"

	searchdomain "goodkind.io/tack/core/domain/search"
)

// rebuildCreate creates the empty full-replacement target, or splits the
// source after claims pause and every earlier lease expires.
func (w *SearchWorker) rebuildCreate(
	ctx context.Context,
	work searchdomain.Work,
	rebuild searchdomain.Rebuild,
) error {
	if rebuild.Mode == searchdomain.ReplacementFull {
		if err := w.engineStep(
			ctx,
			func(operation context.Context) error {
				return w.ports.Replacer.CreateReplacement(
					operation,
					rebuild.TargetIndex,
					rebuild.PrimaryShards,
					rebuild.RoutingShards,
					rebuild.Replicas,
				)
			},
		); err != nil {
			return w.settleEngine(ctx, work, "create replacement index "+rebuild.TargetIndex, err)
		}

		switch err := w.waitGreen(ctx, work, rebuild.TargetIndex); {
		case errors.Is(err, searchdomain.ErrIndexNotReady):
			return w.targetNotGreen(ctx, work, rebuild, err)
		case err != nil:
			return w.settleEngine(
				ctx,
				work,
				"wait for green replacement index "+rebuild.TargetIndex,
				err,
			)
		}

		next := rebuild
		next.State, next.ScanCursor, next.ScanComplete = searchdomain.RebuildCopying, "", false

		return w.advanceRebuild(ctx, work, rebuild, next)
	}

	if paused, err := w.pauseClaims(ctx, work, rebuild); !paused || err != nil {
		return err
	}

	splitErr := w.splitSource(ctx, work, rebuild)
	switch err := splitErr; {
	case errors.Is(err, searchdomain.ErrIndexNotReady):
		return w.targetNotGreen(ctx, work, rebuild, err)
	case err != nil:
		return w.failRebuild(ctx, work, rebuild, "split index "+rebuild.SourceIndex, err)
	}

	next := rebuild
	next.State, next.Paused, next.ScanComplete = searchdomain.RebuildCopying, false, true

	return w.advanceRebuild(ctx, work, rebuild, next)
}

// splitSource blocks source writes, splits the source into the target,
// clears the block the target inherits, waits for green health, and restores
// source writes. The public alias selects the readable source during every
// operation. A target that is not green within the claim lease returns
// [searchdomain.ErrIndexNotReady] with source writes still blocked. Claims
// stay paused, and the next claim repeats the split steps until the pause
// limit ends.
func (w *SearchWorker) splitSource(
	ctx context.Context,
	work searchdomain.Work,
	rebuild searchdomain.Rebuild,
) error {
	steps := []func(context.Context) error{
		func(operation context.Context) error {
			return w.ports.Replacer.SetWriteBlock(operation, rebuild.SourceIndex, true)
		},
		func(operation context.Context) error {
			return w.ports.Replacer.SplitIndex(
				operation,
				rebuild.SourceIndex,
				rebuild.TargetIndex,
				rebuild.PrimaryShards,
				rebuild.Replicas,
			)
		},
		func(operation context.Context) error {
			return w.ports.Replacer.SetWriteBlock(operation, rebuild.TargetIndex, false)
		},
	}
	for _, step := range steps {
		if err := w.engineStep(ctx, step); err != nil {
			return err
		}
	}

	if err := w.waitGreen(ctx, work, rebuild.TargetIndex); err != nil {
		return rebuildStepError{
			operation: "wait for green split target " + rebuild.TargetIndex,
			err:       err,
		}
	}

	return w.engineStep(
		ctx,
		func(operation context.Context) error {
			return w.ports.Replacer.SetWriteBlock(operation, rebuild.SourceIndex, false)
		},
	)
}
