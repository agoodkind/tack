package ops

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/moby/moby/client"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/clispec"
)

// provisionSeedRecorded records the product seed as one step. A deferred
// seed returns an incomplete outcome.
func provisionSeedRecorded(
	ctx context.Context,
	cli *client.Client,
	cfg *config.Config,
	sink clispec.ResultSink,
	steps audit.StepRecorder,
) (audit.OutcomeDetails, error) {
	var state string
	seedEvidence := provisionEvidence{
		Step:         seedCommand,
		Redundancy:   "",
		AllowFDBInit: false,
		Container:    cfg.OpsAppContainer,
	}
	details, err := provisionStateStep(
		ctx,
		steps,
		"docker/"+cfg.OpsAppContainer+"/seed",
		seedEvidence,
		func(ctx context.Context) (string, error) {
			observed, seedErr := provisionSeed(ctx, cli, cfg)
			state = observed

			return observed, seedErr
		},
	)
	if err != nil {
		return details, err
	}

	if state == provisionSeedDeferred {
		return provisionResult(
			ctx,
			sink,
			errProvisionSeedDeferred.Error(),
			commandOutcome(
				audit.OutcomeIncomplete,
				provisionSeedDeferredCode,
				errProvisionSeedDeferred,
			),
		)
	}

	return provisionResult(
		ctx,
		sink,
		"provision complete",
		commandOutcome(audit.OutcomeCompleted, "", nil),
	)
}

// provisionStateStep records one step on reference. The step result records
// the state that effect returns.
func provisionStateStep(
	ctx context.Context,
	steps audit.StepRecorder,
	reference string,
	planned provisionEvidence,
	effect func(context.Context) (string, error),
) (audit.OutcomeDetails, error) {
	plannedJSON, err := encodeEvidence(ctx, planned)
	if err != nil {
		return commandOutcome(audit.OutcomeFailed, commandFailedCode, err), err
	}

	return recordedStep(
		ctx,
		steps,
		audit.ExternalStep(externalTarget(reference), plannedJSON),
		func(ctx context.Context) error {
			_, effectErr := effect(ctx)

			return effectErr
		},
	)
}

// provisionResult writes message to sink and returns details.
func provisionResult(
	ctx context.Context,
	sink clispec.ResultSink,
	message string,
	details audit.OutcomeDetails,
) (audit.OutcomeDetails, error) {
	if err := sink.WriteText(ctx, message); err != nil {
		wrapped := fmt.Errorf("provision: write the result: %w", err)
		slog.ErrorContext(ctx, "provision.output_failed", slog.String("err", wrapped.Error()))

		return commandOutcome(audit.OutcomeFailed, commandFailedCode, wrapped), wrapped
	}

	return details, nil
}
