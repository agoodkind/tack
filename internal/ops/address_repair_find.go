package ops

import (
	"context"
	"sort"
	"strings"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/clispec"
)

// repairFindMode identifies the node-lookup strategy for repair.find.
type repairFindMode string

const (
	repairFindModeAddress  repairFindMode = "address"
	repairFindModeProperty repairFindMode = "property"
)

func repairFindOperation(name string) Operation {
	return Operation{
		Name:     name,
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Verb:                       string(audit.VerbOpsInspectFind),
			Reads:                      true,
			Mutates:                    false,
			Atomic:                     false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		Description: "Find nodes by address or indexed property from TACK_REPAIR_FIND_* env " +
			"vars and print deterministic inspection summaries.",
		Run: runRepairFind,

		DryRun: nil,
	}
}

func runRepairFind(ctx context.Context, env *Env) error {
	modeStr, err := readRequiredStringEnv(repairFindModeEnv)
	if err != nil {
		return err
	}

	mode := repairFindMode(strings.TrimSpace(modeStr))
	result := &repairFindResult{
		Mode:         string(mode),
		Input:        map[string]string{},
		Matches:      make([]repairSelectedNode, 0),
		Inspections:  nil,
		RemovalGates: nil,
		Warnings:     nil,
	}
	nodeIDs, err := findNodeIDsByMode(ctx, env, mode, result)
	if err != nil {
		return err
	}

	sort.Slice(
		nodeIDs,
		func(i int, j int) bool {
			return nodeIDs[i].String() < nodeIDs[j].String()
		},
	)

	result.Inspections = make([]fdbadapter.NodeInspectionReport, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		report, err := queryRepairNode(ctx, env, nodeID)
		if err != nil {
			return err
		}

		result.Inspections = append(result.Inspections, *report)
		result.Matches = append(result.Matches, *selectRepairNode(report))
	}

	if len(nodeIDs) == 0 {
		result.Warnings = append(result.Warnings, "no matching node UUIDs found")
	}

	return writeRepairOutput(result)
}
