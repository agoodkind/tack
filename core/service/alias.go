package service

import (
	"context"
	"fmt"

	searchdomain "goodkind.io/tack/core/domain/search"
)

// moveAlias switches the alias when it still selects the source. An alias
// that already selects the target needs no request. Any third target is a
// coordination error.
func (w *SearchWorker) moveAlias(ctx context.Context, rebuild searchdomain.Rebuild) error {
	current, err := w.ports.Replacer.PublicAliasTarget(ctx)
	if err != nil {
		return rebuildStepError{operation: "read public alias", err: err}
	}

	switch current {
	case rebuild.TargetIndex:
		return nil
	case rebuild.SourceIndex:
		switchErr := w.engineStep(
			ctx,
			func(operation context.Context) error {
				return w.ports.Replacer.SwitchPublicAlias(
					operation,
					rebuild.SourceIndex,
					rebuild.TargetIndex,
				)
			},
		)
		if switchErr == nil {
			return nil
		}

		after, readErr := w.ports.Replacer.PublicAliasTarget(ctx)
		if readErr == nil && after == rebuild.TargetIndex {
			return nil
		}

		return switchErr
	default:
		return validationError(
			fmt.Sprintf(
				"public alias selects %s, neither source %s nor target %s",
				current,
				rebuild.SourceIndex,
				rebuild.TargetIndex,
			),
		)
	}
}

// rebuildStepError adds operation context to one failed replacement step.
// The caller logs it once.
type rebuildStepError struct {
	operation string
	err       error
}

func (e rebuildStepError) Error() string { return e.operation + ": " + e.err.Error() }
func (e rebuildStepError) Unwrap() error { return e.err }

// pauseClaims records the durable pause and waits until every lease granted
// before it has expired. It reports whether the step may continue.
func (w *SearchWorker) pauseClaims(
	ctx context.Context,
	work searchdomain.Work,
	rebuild searchdomain.Rebuild,
) (bool, error) {
	if !rebuild.Paused {
		next := rebuild
		next.Paused, next.PausedAt = true, w.clock.Now().UTC()

		return false, w.advanceRebuild(ctx, work, rebuild, next)
	}

	if w.clock.Now().Before(rebuild.PausedAt.Add(w.settings.Lease)) {
		return false, w.waitRebuild(ctx, work)
	}

	return true, nil
}

// waitGreen waits for green health of index until one operation timeout
// before the claim lease ends. That remainder lets the step finish its later
// operations and release the claim. It returns
// [searchdomain.ErrIndexNotReady] when the index is not green by then.
func (w *SearchWorker) waitGreen(ctx context.Context, work searchdomain.Work, index string) error {
	wait := work.LeaseUntil.Sub(w.clock.Now()) - w.settings.OperationTimeout
	if wait <= 0 {
		return searchdomain.ErrIndexNotReady
	}

	if err := w.ports.Replacer.WaitGreen(ctx, index, wait); err != nil {
		return rebuildStepError{operation: fmt.Sprintf("wait %s for green health", wait), err: err}
	}

	return nil
}

// targetNotGreen handles a target that is not green. Before the pause limit
// has passed since the replacement's PausedAt, it releases the claim for a
// later retry. After the limit, it records the replacement as failed. The
// next claim of the failed replacement restores source writes, deletes the
// target, and resumes claims. A split or switch sets PausedAt when it pauses
// claims. A full replacement never pauses claims, and its PausedAt is the
// begin time. For a full replacement, the limit also counts the wait for the
// first claim of the rebuild work, and that claim creates the target.
func (w *SearchWorker) targetNotGreen(
	ctx context.Context,
	work searchdomain.Work,
	rebuild searchdomain.Rebuild,
	cause error,
) error {
	if w.clock.Since(rebuild.PausedAt) < w.settings.ReplacementPauseLimit {
		return w.waitRebuild(ctx, work)
	}

	return w.failRebuild(ctx, work, rebuild, "wait for green target "+rebuild.TargetIndex, cause)
}
