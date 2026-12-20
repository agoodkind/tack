package ops

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/ops/tidbcutover"
)

type tiDBCutoverPrepInput struct {
	clispec.InputMarker

	Stage string
}

type tiDBCutoverPrepOutput struct {
	clispec.ResultMarker

	Command string             `json:"command"`
	Result  tidbcutover.Result `json:"result"`
}

// tiDBCutoverPrepOp registers the one-time ops backfill once-tidb-cutover
// command for TiDB schema setup, login provisioning, and PITR verification.
func tiDBCutoverPrepOp(factory *cli.Factory) clispec.Operation[tiDBCutoverPrepInput] {
	return clispec.Operation[tiDBCutoverPrepInput]{
		Name: clispec.Name{Canonical: "tidb-cutover", CLIOverride: ""},
		Lifetime: clispec.Lifetime{
			Ticket:   "TACK-659",
			RemoveBy: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC),
		},
		Audit: audit.Spec{
			Verb:                       string(audit.VerbDatabaseMigrate),
			Mutates:                    true,
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		Group:    opsGroup,
		Aliases:  nil,
		Hidden:   false,
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[tiDBCutoverPrepInput]{
			clispec.StringParam(
				"stage",
				"Cutover stage to run: prepare or verify-restore.",
				tidbcutover.StagePrepare,
				false,
				func(input *tiDBCutoverPrepInput, value string) { input.Stage = value },
			),
		},
		Short: "Prepare TiDB logins and verify point-in-time restore cutover",
		Long: "Stage prepare applies TiDB migrations, provisions the six service logins, " +
			"verifies least-privilege isolation, and seeds PITR drill markers. " +
			"Stage verify-restore checks schema, markers, logins, and audit chains on the restore cluster, " +
			"then drops restore_drill on the primary cluster.",
		New: func() tiDBCutoverPrepInput {
			return tiDBCutoverPrepInput{
				InputMarker: clispec.InputMarker{},
				Stage:       tidbcutover.StagePrepare,
			}
		},
		DryRun: func(ctx context.Context, input tiDBCutoverPrepInput, sink clispec.ResultSink) error {
			return runTiDBCutoverPrep(ctx, factory.Cfg, input, sink, true)
		},
		Run: func(ctx context.Context, input tiDBCutoverPrepInput, sink clispec.ResultSink) error {
			return runTiDBCutoverPrep(ctx, factory.Cfg, input, sink, false)
		},
	}
}

func runTiDBCutoverPrep(
	ctx context.Context,
	cfg *config.Config,
	input tiDBCutoverPrepInput,
	sink clispec.ResultSink,
	dryRun bool,
) error {
	result, err := tidbcutover.Run(ctx, cfg, input.Stage, dryRun)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.stage_failed",
			slog.String("stage", input.Stage),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("run TiDB cutover stage %q: %w", input.Stage, err)
	}

	output := tiDBCutoverPrepOutput{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.backfill.once-tidb-cutover",
		Result:       result,
	}
	if err := clispec.WriteJSONValue(ctx, sink, output); err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.report_failed", slog.String("err", err.Error()))

		return fmt.Errorf("write TiDB cutover report: %w", err)
	}

	return nil
}
