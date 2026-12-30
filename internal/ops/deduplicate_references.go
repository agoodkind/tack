package ops

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/clispec"
)

const (
	keepOldest = "oldest"
	keepNewest = "newest"
)

func repairReferenceUniquenessOperation(name string) Operation {
	return Operation{
		Name:     name,
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Verb:                       string(audit.VerbOpsRepairReferenceUniqueness),
			Reads:                      true,
			Mutates:                    false,
			Atomic:                     false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		Description: "Report planned reference repairs without writing.",
		Run:         runRepairReferenceUniqueness,

		DryRun: nil,
	}
}

// RepairReferenceOptions configures one reference uniqueness repair.
type RepairReferenceOptions struct {
	// Execute applies the repair. False reports planned changes only.
	Execute bool
	// Keep selects the retained node: oldest or newest. Empty keeps oldest.
	Keep string
	// FailAfterRenames stops execution after the specified number of renames
	// to test recording of partial repairs against a real store. Zero disables
	// the fault. The CLI permits it only on QA or local targets (TACK-452).
	FailAfterRenames int
}

// ErrRepairFaultInjected reports a stop requested by FailAfterRenames.
// Applied renames still require audit records after this failure.
var ErrRepairFaultInjected = errors.New("repair stopped by the injected testbed fault")

// ReferenceRename records one repaired node reference.
type ReferenceRename struct {
	OrgID  uuid.UUID
	NodeID uuid.UUID
	From   string
	To     string
}

// ReferenceCounterSeed records one sequence counter the repair seeded to its
// scope's high-water mark.
type ReferenceCounterSeed struct {
	OrgID uuid.UUID
	Key   string
	Value int64
}

// ReferenceKeyWrite records one reference key the repair claimed for a node.
type ReferenceKeyWrite struct {
	OrgID        uuid.UUID
	NodeID       uuid.UUID
	NodeType     string
	TemplateName string
	Encoded      string
}

// RepairReferenceReport records each planned or applied change. The ledger
// requires one event per item; counts cannot reconstruct the changed items.
type RepairReferenceReport struct {
	Renumbered []ReferenceRename
	Counters   []ReferenceCounterSeed
	Keys       []ReferenceKeyWrite
}

func runRepairReferenceUniqueness(ctx context.Context, env *Env) error {
	report, err := RepairReferenceUniqueness(
		ctx,
		env,
		RepairReferenceOptions{
			Execute:          false,
			Keep:             keepOldest,
			FailAfterRenames: 0,
		},
	)
	if err != nil {
		return err
	}

	for _, rename := range report.Renumbered {
		env.Log.DebugContext(
			ctx,
			"reference.rename.planned",
			slog.String("node_id", rename.NodeID.String()),
			slog.String("from", rename.From),
			slog.String("to", rename.To),
		)
	}

	env.Log.InfoContext(
		ctx,
		"repair.reference_uniqueness.completed",
		slog.Int("renumbered", len(report.Renumbered)),
		slog.Int("counters_seeded", len(report.Counters)),
		slog.Int("keys_written", len(report.Keys)),
	)

	return nil
}
