package ops

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/datagen"
)

func runDatagenSoak(
	ctx context.Context,
	factory *cli.Factory,
	input datagenSoakInput,
	sink clispec.ResultSink,
) error {
	duration, err := time.ParseDuration(input.Duration)
	if err != nil {
		return fmt.Errorf("qa datagen soak: parse duration %q: %w", input.Duration, err)
	}

	if input.Commit {
		if err := datagen.ValidateTarget(factory.Cfg); err != nil {
			slog.ErrorContext(ctx, "qa.datagen.soak_target_invalid", slog.Any("err", err))

			return fmt.Errorf("qa datagen soak: validate target: %w", err)
		}
	}

	signalContext, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	callContext := context.WithoutCancel(signalContext)
	summary, err := datagen.RunSoak(
		signalContext,
		callContext,
		factory.Cfg,
		datagen.SoakOptions{
			Duration: duration,
			Rate:     input.Rate,
			MaxOps:   input.MaxOps,
			Scale:    input.Scale,
			Seed:     int64(input.Seed),
			Commit:   input.Commit,
		},
		signalContext.Done(),
	)
	if err != nil {
		slog.ErrorContext(ctx, "qa.datagen.soak_failed", slog.String("err", err.Error()))

		return fmt.Errorf("qa datagen soak: %w", err)
	}

	return writeCommandResult(
		ctx,
		sink,
		datagenSoakResult{
			ResultMarker:        clispec.ResultMarker{},
			Command:             "ops.qa.datagen.soak",
			Seed:                summary.Seed,
			DryRun:              summary.DryRun,
			StopReason:          summary.StopReason,
			Operations:          summary.Operations,
			Created:             summary.Created,
			Updated:             summary.Updated,
			Relationships:       summary.Relationships,
			Comments:            summary.Comments,
			Reads:               summary.Reads,
			Searches:            summary.Searches,
			SearchesUnavailable: summary.SearchesUnavailable,
			QuietOps:            summary.QuietOps,
			SpikeOps:            summary.SpikeOps,
			Elapsed:             summary.Elapsed.String(),
			Latency:             soakLatencyResult(summary.Latency),
		},
	)
}
