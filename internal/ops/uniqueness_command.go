package ops

import (
	"context"
	"time"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// repairRecordTimeout limits mandatory audit writes after a repair. Recording
// ignores command cancellation but must end if the ledger remains unavailable.
const repairRecordTimeout = 30 * time.Second

type repairReferenceUniquenessInput struct {
	clispec.InputMarker

	Keep             string
	FailAfterRenames int
}

// repairReferenceRenameResult reports a planned or applied reference change.
// Operators must review the mapping before changing references people may use.
type repairReferenceRenameResult struct {
	NodeID string `json:"node_id"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// repairReferenceUniquenessResult counts actual or planned changes, excluding
// counters already at their maximum and existing claims for the same node.
// Reasserting those values does not require a mutation event.
type repairReferenceUniquenessResult struct {
	clispec.ResultMarker

	Command        string                        `json:"command"`
	DryRun         bool                          `json:"dry_run"`
	Keep           string                        `json:"keep"`
	CountersSeeded int                           `json:"counters_seeded"`
	KeysWritten    int                           `json:"keys_written"`
	RenamedCount   int                           `json:"renamed_count"`
	Renamed        []repairReferenceRenameResult `json:"renamed"`
}

func repairReferenceUniquenessOp(
	factory *cli.Factory,
) clispec.Operation[repairReferenceUniquenessInput] {
	return clispec.Operation[repairReferenceUniquenessInput]{
		Name:     clispec.Name{Canonical: "reference-uniqueness", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Verb:                       string(audit.VerbOpsRepairReferenceUniqueness),
			Mutates:                    true,
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		Group:   repairGroup,
		Aliases: nil,
		Hidden:  false,
		Short:   "Renumber duplicated references, seed counters, and backfill the uniqueness index",
		Long: "Print every planned rename without changing state unless --execute is present. " +
			"Renumbering changes references people may have written down. " +
			"Review the printed mapping before execution.",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[repairReferenceUniquenessInput]{
			clispec.StringParam(
				"keep",
				"which node keeps a contested reference: oldest or newest",
				keepOldest,
				false,
				func(input *repairReferenceUniquenessInput, value string) { input.Keep = value },
			),
			clispec.IntParam(
				"fail-after-renames",
				"testbed only: stop after this many renames to test audit recording of partial repairs; "+
					"TACK_DATAGEN_ALLOW_TARGET must be qa or local",
				0,
				func(input *repairReferenceUniquenessInput, value int) { input.FailAfterRenames = value },
			),
		},
		New: func() repairReferenceUniquenessInput {
			return repairReferenceUniquenessInput{
				InputMarker:      clispec.InputMarker{},
				Keep:             keepOldest,
				FailAfterRenames: 0,
			}
		},
		// The audit mechanism reads the global --execute flag. A local flag
		// would override it and prevent execution (TACK-449).
		DryRun: func(
			ctx context.Context,
			input repairReferenceUniquenessInput,
			sink clispec.ResultSink,
		) error {
			return runRepairReferenceUniquenessCommand(ctx, factory, input, sink, false)
		},
		Run: func(
			ctx context.Context,
			input repairReferenceUniquenessInput,
			sink clispec.ResultSink,
		) error {
			return runRepairReferenceUniquenessCommand(ctx, factory, input, sink, true)
		},
	}
}
