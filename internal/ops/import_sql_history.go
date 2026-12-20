package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/auditmigration"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/ops/tidbcutover"
)

const minCutoverSourceConns = 8

type tiDBCutoverOutput struct {
	clispec.ResultMarker

	Command string                     `json:"command"`
	DryRun  bool                       `json:"dry_run"`
	Tables  []auditmigration.TableCopy `json:"tables"`
}

var (
	errCutoverBackend = errors.New(
		"set TACK_SQL_BACKEND=tidb and DATABASE_URL to the TiDB migration account",
	)
	errCutoverSource = errors.New(
		"set TACK_TIDB_CUTOVER_SOURCE_DSN to the read-only YugabyteDB account",
	)
	errCutoverSourceConfig = errors.New("TACK_TIDB_CUTOVER_SOURCE_DSN does not parse")
)

func tiDBLedgerCutoverOp(factory *cli.Factory) clispec.Operation[noInput] {
	return clispec.Operation[noInput]{
		Name: clispec.Name{Canonical: "tidb-ledger", CLIOverride: ""},
		Lifetime: clispec.Lifetime{
			Ticket:   "TACK-646",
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
		Params:   nil,
		Short:    "Copy the stopped YugabyteDB ledger into TiDB",
		Long: "The command compares accounts and audit tables in its preview. " +
			"Execution copies the original records, verifies the audit chains, and enables FoundationDB revisions.",
		New: func() noInput { return noInput{InputMarker: clispec.InputMarker{}} },
		DryRun: func(ctx context.Context, _ noInput, sink clispec.ResultSink) error {
			return runTiDBLedgerCutover(ctx, factory.Cfg, sink, false)
		},
		Run: func(ctx context.Context, _ noInput, sink clispec.ResultSink) error {
			return runTiDBLedgerCutover(ctx, factory.Cfg, sink, true)
		},
	}
}

func runTiDBLedgerCutover(
	ctx context.Context,
	cfg *config.Config,
	sink clispec.ResultSink,
	execute bool,
) error {
	if cfg.SQLBackend != config.SQLBackendTiDB {
		return errCutoverBackend
	}

	if cfg.TiDBCutoverSourceDSN == "" {
		return errCutoverSource
	}

	sourceConfig, err := pgxpool.ParseConfig(cfg.TiDBCutoverSourceDSN)
	if err != nil {
		return errCutoverSourceConfig
	}

	if sourceConfig.MaxConns < minCutoverSourceConns {
		sourceConfig.MaxConns = minCutoverSourceConns
	}

	source, err := pgxpool.NewWithConfig(ctx, sourceConfig)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.cutover.source_open_failed",
			slog.Any("err", errCutoverSourceConfig),
		)

		return errCutoverSourceConfig
	}

	defer source.Close()

	targetDSN, err := tidbcutover.AdminDSN(cfg)
	if err != nil {
		slog.ErrorContext(ctx, "audit.cutover.target_dsn_failed", slog.Any("err", err))

		return fmt.Errorf("build TiDB cutover target DSN: %w", err)
	}

	target, err := tidb.NewPool(ctx, targetDSN)
	if err != nil {
		slog.ErrorContext(ctx, "audit.cutover.target_open_failed", slog.Any("err", err))

		return fmt.Errorf("open TiDB cutover target: %w", err)
	}

	defer func() { _ = target.Close() }()

	tables, err := auditmigration.Copy(ctx, source, target, execute)
	if err != nil {
		slog.ErrorContext(ctx, "audit.cutover.copy_failed", slog.Any("err", err))

		return fmt.Errorf("copy the audit ledger: %w", err)
	}

	if execute {
		if err := enableCutoverRevisions(ctx, cfg); err != nil {
			return err
		}
	}

	output := tiDBCutoverOutput{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.backfill.once-tidb-ledger",
		DryRun:       !execute,
		Tables:       tables,
	}
	if err := clispec.WriteJSONValue(ctx, sink, output); err != nil {
		slog.ErrorContext(ctx, "audit.cutover.report_failed", slog.Any("err", err))

		return fmt.Errorf("write the TiDB cutover report: %w", err)
	}

	return nil
}

func enableCutoverRevisions(ctx context.Context, cfg *config.Config) error {
	stores, err := foundationdb.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout, nil)
	if err != nil {
		slog.ErrorContext(ctx, "audit.cutover.foundationdb_open_failed", slog.Any("err", err))

		return fmt.Errorf("open FoundationDB before enabling audit revisions: %w", err)
	}

	if err := stores.EnableRevisionAudit(ctx); err != nil {
		slog.ErrorContext(ctx, "audit.cutover.revisions_failed", slog.Any("err", err))

		return fmt.Errorf("enable FoundationDB revisions: %w", err)
	}

	return nil
}
