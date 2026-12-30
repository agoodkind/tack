package ops

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

func runRepairReferenceUniquenessCommand(
	ctx context.Context,
	factory *cli.Factory,
	input repairReferenceUniquenessInput,
	sink clispec.ResultSink,
	execute bool,
) error {
	if err := checkRepairFaultAllowed(ctx, factory, input.FailAfterRenames); err != nil {
		return err
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		wrapped := fmt.Errorf("open ops environment for the reference repair: %w", err)
		slog.ErrorContext(
			ctx,
			"repair.reference_uniqueness.env_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}
	defer env.Close()

	report, err := RepairReferenceUniqueness(
		ctx,
		env,
		RepairReferenceOptions{
			Execute:          execute,
			Keep:             input.Keep,
			FailAfterRenames: input.FailAfterRenames,
		},
	)
	if outcomeErr := repairRecordOutcome(
		ctx,
		report,
		err,
		execute,
		func(recordCtx context.Context) error {
			return recordRepairReferenceRun(recordCtx, factory, report)
		},
	); outcomeErr != nil {
		return outcomeErr
	}

	renamed := make([]repairReferenceRenameResult, 0, len(report.Renumbered))
	for _, rename := range report.Renumbered {
		renamed = append(
			renamed,
			repairReferenceRenameResult{
				NodeID: rename.NodeID.String(),
				From:   rename.From,
				To:     rename.To,
			},
		)
	}

	writeErr := clispec.WriteJSONValue(
		ctx,
		sink,
		repairReferenceUniquenessResult{
			ResultMarker:   clispec.ResultMarker{},
			Command:        "ops.repair.reference-uniqueness",
			DryRun:         !execute,
			Keep:           input.Keep,
			CountersSeeded: len(report.Counters),
			KeysWritten:    len(report.Keys),
			RenamedCount:   len(renamed),
			Renamed:        renamed,
		},
	)
	if writeErr != nil {
		wrapped := fmt.Errorf("write the reference repair report: %w", writeErr)
		slog.ErrorContext(
			ctx,
			"repair.reference_uniqueness.report_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}

// checkRepairFaultAllowed permits deliberate partial repairs only on disposable
// QA or local targets. It uses the QA generator's write-approval marker.
func checkRepairFaultAllowed(
	ctx context.Context,
	factory *cli.Factory,
	failAfterRenames int,
) error {
	if failAfterRenames <= 0 {
		return nil
	}

	target := ""
	if factory != nil && factory.Cfg != nil {
		target = factory.Cfg.DatagenAllowTarget
	}

	if target == "qa" || target == "local" {
		return nil
	}

	err := &opsError{
		message: fmt.Sprintf(
			"--fail-after-renames is a testbed fault and needs TACK_DATAGEN_ALLOW_TARGET to be qa or local, not %q",
			target,
		),
	}
	slog.ErrorContext(
		ctx,
		"repair.reference_uniqueness.fault_refused",
		slog.String("target", target),
		slog.String("err", err.Error()),
	)

	return err
}
