package ops

import (
	"context"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

var searchGroup = &clispec.Group{
	Use:    "search",
	Short:  "Control the native OpenSearch adapter",
	Long:   "",
	Parent: opsGroup,
}

type searchVerifyInput struct {
	clispec.InputMarker
}

func searchVerifyOp(factory *cli.Factory) clispec.Operation[searchVerifyInput] {
	return clispec.Operation[searchVerifyInput]{
		Name:     clispec.Name{Canonical: verifyCommand, CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    readSpec(audit.VerbOpsSearchVerify, "opensearch/verification"),
		Group:    searchGroup,
		Short: "Verify the configured native OpenSearch endpoint, list excluded nodes " +
			"and stuck work, and count expired search sessions",
		New: func() searchVerifyInput {
			return searchVerifyInput{
				InputMarker: clispec.InputMarker{},
			}
		},
		Run: func(ctx context.Context, _ searchVerifyInput, sink clispec.ResultSink) error {
			if err := requireSearchProjections(ctx, factory); err != nil {
				return err
			}

			stuck, err := reportSearchWorkState(ctx, factory, sink)
			if err != nil {
				return err
			}

			return joinVerifyFailures(ctx, stuck, runSearchVerify(ctx, factory))
		},

		Aliases:  nil,
		Hidden:   false,
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params:   nil,
		DryRun:   nil,
	}
}
