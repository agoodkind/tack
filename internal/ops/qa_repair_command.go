package ops

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// datagenRepairClasses lists the repair classes of the entries that the
// command builds. A dry run prints this list.
var datagenRepairClasses = []string{
	"multiple_child_of_edges",
	"legacy_status",
	"select_label",
	"printed_parent",
	"absent_parent_uuid",
	"absent_parent",
	"test_fixture",
}

type datagenRepairInput struct {
	clispec.InputMarker

	Commit bool
}

type datagenRepairResult struct {
	clispec.ResultMarker

	Command        string                `json:"command"`
	DryRun         bool                  `json:"dry_run"`
	Classes        []string              `json:"classes"`
	OrgID          uuid.UUID             `json:"org_id"`
	ManifestDigest string                `json:"manifest_digest,omitempty"`
	Preview        *NodeIntegrityPreview `json:"preview,omitempty"`
	Applied        *NodeIntegrityApply   `json:"applied,omitempty"`
	Rerun          *NodeIntegrityApply   `json:"rerun,omitempty"`
	Verified       bool                  `json:"verified"`
}

func datagenRepairOp(factory *cli.Factory) clispec.Operation[datagenRepairInput] {
	return clispec.Operation[datagenRepairInput]{
		Name:     clispec.Name{Canonical: "repair", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    audit.Spec{Verb: string(audit.VerbOpsDatagenRepair), Mutates: true},
		Group:    datagenGroup,
		Short:    "Prove the ops backfill once-node-integrity repair path on QA or a local stack.",
		Long: "The command defaults to a dry run and prints the repair classes it seeds. " +
			"It does not write records during a dry run. " +
			"With --commit, TACK_DATAGEN_ALLOW_TARGET must be exactly qa or local. " +
			"TACK_REPAIR_DIR must identify the repair directory. " +
			"The command creates a datagen organization, freezes and previews a repair manifest, " +
			"applies every entry, verifies the results through view and relationship reads, " +
			"then applies the manifest again. The second application must report every entry as unchanged. " +
			"Each repair ID includes an organization ID suffix. Each run writes new repair checkpoints.",
		Params: []clispec.Param[datagenRepairInput]{
			clispec.BoolParam(
				"commit",
				"Create the datagen organization and run the repair proof with TACK_DATAGEN_ALLOW_TARGET "+
					"set to exactly qa or local and the repair directory set by TACK_REPAIR_DIR.",
				false,
				func(input *datagenRepairInput, value bool) { input.Commit = value },
			),
		},
		New: func() datagenRepairInput {
			return datagenRepairInput{InputMarker: clispec.InputMarker{}, Commit: false}
		},
		Run: func(ctx context.Context, input datagenRepairInput, sink clispec.ResultSink) error {
			return runDatagenRepair(ctx, factory, input, sink)
		},
	}
}

// runDatagenRepair writes the result, including every step that completed,
// and returns the repair error. When writing the result fails, it returns
// that write failure instead. Without --commit, it writes only the class
// list to the output.
func runDatagenRepair(
	ctx context.Context,
	factory *cli.Factory,
	input datagenRepairInput,
	sink clispec.ResultSink,
) error {
	result := datagenRepairResult{
		ResultMarker:   clispec.ResultMarker{},
		Command:        "ops.qa.datagen.repair",
		DryRun:         !input.Commit,
		Classes:        datagenRepairClasses,
		OrgID:          uuid.Nil,
		ManifestDigest: "",
		Preview:        nil,
		Applied:        nil,
		Rerun:          nil,
		Verified:       false,
	}
	var runErr error
	if input.Commit {
		runErr = commitDatagenRepair(ctx, factory, &result)
	}

	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		return datagenRepairFailure(ctx, "write the result", err)
	}

	return runErr
}
