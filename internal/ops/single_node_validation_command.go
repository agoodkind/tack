package ops

import (
	"context"

	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type validateNodeInput struct {
	clispec.InputMarker

	NodeID  string
	Class   string
	Profile string
}

func validateNodeOp(factory *cli.Factory) clispec.Operation[validateNodeInput] {
	return clispec.Operation[validateNodeInput]{
		Name:     clispec.Name{Canonical: referenceRepairNodeEntity, CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    validateNodeSpec(),
		Group:    validateGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Check repair applicability for a node",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[validateNodeInput]{
			clispec.StringParam(
				referenceRepairNodeEntity,
				"node UUID",
				"",
				true,
				func(in *validateNodeInput, v string) { in.NodeID = v },
			),
			clispec.StringParam(
				"class",
				"repair class",
				string(DefaultRepairClass()),
				false,
				func(in *validateNodeInput, v string) { in.Class = v },
			),
			clispec.StringParam(
				"profile",
				"repair profile JSON file",
				"",
				false,
				func(in *validateNodeInput, v string) { in.Profile = v },
			),
		},
		New: func() validateNodeInput {
			return validateNodeInput{
				InputMarker: clispec.InputMarker{},
				NodeID:      "",
				Class:       string(DefaultRepairClass()),
				Profile:     "",
			}
		},
		Run: func(ctx context.Context, input validateNodeInput, sink clispec.ResultSink) error {
			return runValidateNode(ctx, factory, input, sink)
		},

		DryRun: nil,
	}
}
