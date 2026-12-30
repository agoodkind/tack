package ops

import (
	"context"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type repairApplyInput struct {
	clispec.InputMarker

	NodeID   string
	ActorID  string
	Class    string
	Profile  string
	Manifest string
	Confirm  string
	Yes      bool
}

func repairApplyOp(factory *cli.Factory) clispec.Operation[repairApplyInput] {
	return clispec.Operation[repairApplyInput]{
		Name:     clispec.Name{Canonical: "apply", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Verb:                       string(audit.VerbOpsRepairApply),
			Mutates:                    true,
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		Group:    repairGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Apply a previewed repair after explicit confirmation",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[repairApplyInput]{
			clispec.StringParam(
				"node",
				"node UUID",
				"",
				false,
				func(in *repairApplyInput, v string) { in.NodeID = v },
			),
			clispec.StringParam(
				"actor",
				"actor UUID",
				"",
				true,
				func(in *repairApplyInput, v string) { in.ActorID = v },
			),
			clispec.StringParam(
				"class",
				"repair class",
				string(DefaultRepairClass()),
				false,
				func(in *repairApplyInput, v string) { in.Class = v },
			),
			clispec.StringParam(
				"profile",
				"repair profile JSON file",
				"",
				false,
				func(in *repairApplyInput, v string) { in.Profile = v },
			),
			clispec.StringParam(
				"manifest",
				"repair manifest JSON file",
				"",
				false,
				func(in *repairApplyInput, v string) { in.Manifest = v },
			),
			clispec.StringParam(
				"confirm",
				"preview confirmation token",
				"",
				false,
				func(in *repairApplyInput, v string) { in.Confirm = v },
			),
			clispec.BoolParam(
				"yes",
				"confirm that this command may write",
				false,
				func(in *repairApplyInput, v bool) { in.Yes = v },
			),
		},
		New: func() repairApplyInput {
			return repairApplyInput{
				InputMarker: clispec.InputMarker{},
				NodeID:      "",
				ActorID:     "",
				Class:       string(DefaultRepairClass()),
				Profile:     "",
				Manifest:    "",
				Confirm:     "",
				Yes:         false,
			}
		},
		Run: func(ctx context.Context, input repairApplyInput, sink clispec.ResultSink) error {
			return runRepairApply(ctx, factory, input, sink)
		},

		DryRun: nil,
	}
}
