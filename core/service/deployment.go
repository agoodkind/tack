package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// attempt reads the deployment again and sends one deploy when the model is
// still stuck. Otherwise it releases the claim without counting it.
func (r *SearchModelRepair) attempt(
	ctx context.Context,
	index string,
	claim searchdomain.ModelRepairClaim,
	stuckFor time.Duration,
) error {
	modelID := claim.Record.ModelID
	again, err := r.ports.Engine.ModelDeployment(ctx, index, r.clock.Now())
	if err != nil {
		failure := modelRepairFailure(ctx, "read model deployment of index "+index+" again", err)
		if releaseErr := r.release(ctx, claim); releaseErr != nil {
			return releaseErr
		}

		return failure
	}

	if !again.Stuck() || again.ModelID != modelID {
		if releaseErr := r.release(ctx, claim); releaseErr != nil {
			return releaseErr
		}

		telemetry.L(ctx).InfoContext(
			ctx,
			"search.model_repair.attempt_aborted",
			slog.String("model_id", modelID),
			slog.String("state", again.State),
			slog.Int("active_tasks", again.ActiveTasks),
		)

		return nil
	}

	return r.deploy(ctx, claim, again.State, stuckFor)
}

// deployFailed logs one failed attempt. The attempt stays counted. The last
// allowed attempt also logs that the episode is exhausted.
func (r *SearchModelRepair) deployFailed(
	ctx context.Context,
	claim searchdomain.ModelRepairClaim,
	taskID string,
	err error,
) error {
	record := claim.Record
	wrapped := fmt.Errorf(
		"repair deploy %d of model %s, task %q: %w",
		record.Attempts,
		record.ModelID,
		taskID,
		err,
	)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.model_repair.deploy_failed",
		slog.String("model_id", record.ModelID),
		slog.String("task_id", taskID),
		slog.Int("attempt", record.Attempts),
		slog.String("err", wrapped.Error()),
	)
	if record.Attempts >= r.settings.MaxAttempts {
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.model_repair.attempts_exhausted",
			slog.String("model_id", record.ModelID),
			slog.Int("attempts", record.Attempts),
			slog.Time("episode_started", record.EpisodeStarted),
		)
	}

	return wrapped
}

func (r *SearchModelRepair) release(
	ctx context.Context,
	claim searchdomain.ModelRepairClaim,
) error {
	if err := r.ports.Records.ReleaseModelRepair(ctx, claim); err != nil {
		return modelRepairFailure(ctx, "release repair of model "+claim.Record.ModelID, err)
	}

	return nil
}

// reset deletes the repair record after a DEPLOYED read and logs how the
// episode ended.
func (r *SearchModelRepair) reset(ctx context.Context, modelID string) error {
	record, found, err := r.ports.Records.ResetModelRepair(ctx)
	if err != nil {
		return modelRepairFailure(ctx, "reset repair of model "+modelID, err)
	}

	if !found {
		return nil
	}

	if record.ModelID != modelID {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.model_repair.record_replaced",
			slog.String("old_model_id", record.ModelID),
			slog.String("model_id", modelID),
			slog.Int("attempts", record.Attempts),
		)

		return nil
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.model_repair.episode_reset",
		slog.String("model_id", modelID),
		slog.Int("attempts", record.Attempts),
		slog.Duration("episode_duration", r.clock.Since(record.EpisodeStarted)),
	)

	return nil
}

// modelRepairFailure logs one failed repair step at Error and returns it
// wrapped.
func modelRepairFailure(ctx context.Context, operation string, err error) error {
	wrapped := fmt.Errorf("search model repair: %s: %w", operation, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.model_repair.check_failed",
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}
