package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// Command groups for the operator `ops` family. One *Group value per parent so
// the renderer attaches every subcommand under a single cobra parent.
var (
	opsGroup = &clispec.Group{
		Use:    "ops",
		Short:  "Operator maintenance commands for node and storage state",
		Long:   "",
		Parent: nil,
	}
	inspectGroup = &clispec.Group{
		Use:    "inspect",
		Short:  "Read, find, and query node and storage state",
		Long:   "",
		Parent: opsGroup,
	}
	verifyGroup = &clispec.Group{
		Use:    verifyCommand,
		Short:  "Check node consistency and constraints",
		Long:   "",
		Parent: opsGroup,
	}
	validateGroup = &clispec.Group{
		Use:    "validate",
		Short:  "Check repair applicability for a node",
		Long:   "",
		Parent: opsGroup,
	}
	repairGroup = &clispec.Group{
		Use:    "repair",
		Short:  "Preview and apply targeted repairs",
		Long:   "",
		Parent: opsGroup,
	}
	auditOpsGroup = &clispec.Group{
		Use:    "audit",
		Short:  "Compliance audit operations",
		Long:   "",
		Parent: opsGroup,
	}
	authOpsGroup = &clispec.Group{
		Use:    "auth",
		Short:  "Issue, list, and revoke API tokens for existing users",
		Long:   "",
		Parent: opsGroup,
	}
	batchGroup = &clispec.Group{
		Use:    "batch",
		Short:  "Run registered batch maintenance operations",
		Long:   "",
		Parent: opsGroup,
	}
)

// noInput represents commands without flags or positional arguments.
type noInput struct {
	clispec.InputMarker
}

// RegisterCommands adds the declared ops commands and handwritten backup
// commands to reg.
//
// The backup parent command rejects invocation without a subcommand.
//
//	"backup"
func RegisterCommands(reg *clispec.Registry, factory *cli.Factory) {
	clispec.Register(reg, inspectReadOp(factory))
	clispec.Register(reg, inspectFindOp(factory))
	clispec.Register(reg, inspectQueryOp(factory))
	clispec.Register(reg, verifyNodeOp(factory))
	clispec.Register(reg, strictValidationOp(factory))
	clispec.Register(reg, validateNodeOp(factory))
	clispec.Register(reg, repairClassesOp(factory))
	clispec.Register(reg, repairPreviewOp(factory))
	clispec.Register(reg, repairApplyOp(factory))
	clispec.Register(reg, repairReferenceUniquenessOp(factory))
	clispec.Register(reg, auditDLQInspectOp(factory))
	clispec.Register(reg, auditDLQReplayOp(factory))
	clispec.Register(reg, auditConsumerOffsetsOp(factory))
	clispec.Register(reg, auditManifestPartsOp(factory))
	clispec.Register(reg, authTokenCreateOp(factory))
	clispec.Register(reg, authTokenListOp(factory))
	clispec.Register(reg, authTokenRevokeOp(factory))
	clispec.Register(reg, actAsCreateOp(factory))
	clispec.Register(reg, dbSQLOp(factory))
	clispec.Register(reg, datagenSeedOp(factory))
	clispec.Register(reg, datagenSoakOp(factory))
	clispec.Register(reg, datagenSearchOp(factory))
	clispec.Register(reg, datagenSearchLoadOp(factory))
	clispec.Register(reg, datagenSearchMixedOp(factory))
	clispec.Register(reg, datagenRepairOp(factory))
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: opsGroup,
		Build: provisionCommand,
	})
	clispec.Register(reg, storeStatusOp(factory))
	clispec.Register(reg, storeSetRedundancyOp(factory))
	clispec.Register(reg, storeSetCoordinatorsOp(factory))
	clispec.Register(reg, storeExcludeOp(factory))
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: deployGroup,
		Build: deployVerifyCommand,
	})
	clispec.Register(reg, searchVerifyOp(factory))
	clispec.Register(reg, searchSettingsOp(factory))
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: searchGroup,
		Build: searchProvisionCommand,
	})
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: searchGroup,
		Build: searchRolloutCommand,
	})
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: searchGroup,
		Build: searchRollbackCommand,
	})
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: searchGroup,
		Build: searchReindexCommand,
	})
	clispec.Register(reg, searchProjectionBackfillOp(factory))
	clispec.Register(reg, fixedDefinitionsOp(factory))
	clispec.Register(reg, metadataNameBackfillOp(factory))
	clispec.Register(reg, orphanNodeBackfillOp(factory))
	clispec.Register(reg, nodeIntegrityBackfillOp(factory))
	clispec.Register(reg, parentRelationshipBackfillOp(factory))
	registerBatchOps(reg, factory)
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: opsGroup,
		Build: backupCommand,
	})
}

// registerBatchOps renders one leaf under `ops batch` per registered batch op,
// excluding the repair.* helpers that the repair family already exposes. The
// canonical name is used verbatim so dotted op names keep their exact spelling.
func registerBatchOps(reg *clispec.Registry, factory *cli.Factory) {
	for _, operation := range List() {
		if strings.HasPrefix(operation.Name, "repair.") {
			continue
		}

		name := operation.Name
		var dryRun func(ctx context.Context, in noInput, sink clispec.ResultSink) error
		if operation.DryRun != nil {
			dryRun = func(ctx context.Context, _ noInput, _ clispec.ResultSink) error {
				return RunDryRun(ctx, factory.Cfg, name)
			}
		}

		clispec.Register(
			reg,
			clispec.Operation[noInput]{
				Name:     clispec.Name{Canonical: name, CLIOverride: name},
				Lifetime: operation.Lifetime,
				Audit:    operation.Audit,
				Group:    batchGroup,
				Aliases:  nil,
				Hidden:   false,
				Short:    operation.Description,
				Long:     "",
				Examples: nil,
				Args:     nil,
				Params:   nil,
				New:      func() noInput { return noInput{InputMarker: clispec.InputMarker{}} },
				DryRun:   dryRun,
				Run: func(ctx context.Context, _ noInput, _ clispec.ResultSink) error {
					return Run(ctx, factory.Cfg, name)
				},
			},
		)
	}
}

const verifyCommand = "verify"

func writeCommandResult(ctx context.Context, sink clispec.ResultSink, result clispec.Result) error {
	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(ctx, "ops.output_failed", slog.Any("err", err))

		return fmt.Errorf("write operation result: %w", err)
	}

	return nil
}
