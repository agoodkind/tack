package ops

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

const (
	provisionIndex              = "node-pages-1"
	searchProjectionMissingCode = "search_projection_missing"
)

func searchProvisionCommand(factory *cli.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "provision",
		Short: "Create an empty OpenSearch index.",
		Args:  cobra.NoArgs,
	}
	spec := externalSpec(audit.VerbOpsSearchProvision, "opensearch/serving-index")
	clispec.AttachExternal(
		cmd,
		factory,
		spec,
		emptyCommandInput,
		func(ctx context.Context, steps audit.StepRecorder) (audit.OutcomeDetails, error) {
			return runSearchProvisionRecorded(ctx, factory, steps)
		},
	)

	return cmd
}

func runSearchProvisionRecorded(
	ctx context.Context,
	factory *cli.Factory,
	steps audit.StepRecorder,
) (audit.OutcomeDetails, error) {
	if err := requireSearchProjections(ctx, factory); err != nil {
		return commandOutcome(audit.OutcomeRefused, searchProjectionMissingCode, err), err
	}

	topology, err := config.LoadSearchTopology(ctx)
	if err != nil {
		wrapped := searchProvisionFailure(ctx, "load search topology", err)

		return commandOutcome(audit.OutcomeRefused, commandConfigCode, wrapped), wrapped
	}

	adapter, err := newSearchMaintenanceAdapter(ctx, factory.Cfg)
	if err != nil {
		wrapped := searchProvisionFailure(ctx, "create search adapter", err)

		return commandOutcome(audit.OutcomeRefused, commandConfigCode, wrapped), wrapped
	}

	closeAdapter := searchAdapterCloser(ctx, adapter)
	defer func() { _ = closeAdapter() }()

	if err := verifySearchServer(ctx, adapter); err != nil {
		return commandOutcome(audit.OutcomeFailed, commandFailedCode, err), err
	}

	outcome, err := provisionSearchSteps(ctx, factory, adapter, topology, steps)
	if err != nil {
		return outcome, err
	}

	if err := closeAdapter(); err != nil {
		return outcome, searchProvisionFailure(ctx, "close search adapter", err)
	}

	return outcome, nil
}

func searchProvisionFailure(ctx context.Context, operation string, err error) error {
	wrapped := fmt.Errorf("search provision: %s: %w", operation, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.provision.command_failed",
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}
