package ops

import (
	"context"
	"errors"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

var errRepairNodeRequired = errors.New(
	"repair apply: --node and --confirm are required unless --manifest is used",
)

var errRepairConfirmation = errors.New(
	"repair apply: --yes is required because this command writes persisted state",
)

type repairClassEntry struct {
	Class       RepairClass `json:"class"`
	Description string      `json:"description"`
}

// repairClassListResult is the JSON payload listing supported repair classes.
type repairClassListResult struct {
	clispec.ResultMarker

	Command string             `json:"command"`
	Classes []repairClassEntry `json:"classes"`
}

func repairClassesOp(f *cli.Factory) clispec.Operation[noInput] {
	_ = f

	return clispec.Operation[noInput]{
		Name:     clispec.Name{Canonical: "classes", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    singletonReadSpec(audit.VerbOpsRepairClasses, "repair/classes"),
		Group:    repairGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "List supported repair classes",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params:   nil,
		New:      func() noInput { return noInput{InputMarker: clispec.InputMarker{}} },
		Run: func(ctx context.Context, _ noInput, sink clispec.ResultSink) error {
			available := RepairClasses()
			classes := make([]repairClassEntry, 0, len(available))

			for _, info := range available {
				classes = append(classes, repairClassEntry(info))
			}

			return writeCommandResult(
				ctx,
				sink,
				repairClassListResult{
					ResultMarker: clispec.ResultMarker{},
					Command:      "repair.classes",
					Classes:      classes,
				},
			)
		},

		DryRun: nil,
	}
}

type repairPreviewInput struct {
	clispec.InputMarker

	NodeID   string
	Class    string
	Profile  string
	Manifest string
}

func repairPreviewOp(factory *cli.Factory) clispec.Operation[repairPreviewInput] {
	return clispec.Operation[repairPreviewInput]{
		Name:     clispec.Name{Canonical: "preview", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    repairPreviewSpec(),
		Group:    repairGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Preview one node with --profile or many nodes with --manifest",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[repairPreviewInput]{
			clispec.StringParam(
				"node",
				"node UUID",
				"",
				false,
				func(in *repairPreviewInput, v string) { in.NodeID = v },
			),
			clispec.StringParam(
				"class",
				"repair class",
				string(DefaultRepairClass()),
				false,
				func(in *repairPreviewInput, v string) { in.Class = v },
			),
			clispec.StringParam(
				"profile",
				"repair profile JSON file",
				"",
				false,
				func(in *repairPreviewInput, v string) { in.Profile = v },
			),
			clispec.StringParam(
				"manifest",
				"repair manifest JSON file",
				"",
				false,
				func(in *repairPreviewInput, v string) { in.Manifest = v },
			),
		},
		New: func() repairPreviewInput {
			return repairPreviewInput{
				InputMarker: clispec.InputMarker{},
				NodeID:      "",
				Class:       string(DefaultRepairClass()),
				Profile:     "",
				Manifest:    "",
			}
		},
		Run: func(ctx context.Context, input repairPreviewInput, sink clispec.ResultSink) error {
			return runRepairPreview(ctx, factory, input, sink)
		},

		DryRun: nil,
	}
}
