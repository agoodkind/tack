package tidbcutover

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
)

var (
	// ErrRestoreAddr reports a missing or primary-matching restore address.
	ErrRestoreAddr = errors.New(
		"set TACK_TIDB_ADMIN_ADDR to the restore cluster address distinct from DATABASE_URL",
	)
	// ErrRestoreRootSecret reports a missing root credential for restore checks.
	ErrRestoreRootSecret = errors.New("set TACK_TIDB_ROOT_PASSWORD for verify-restore")
)

func runVerifyRestore(ctx context.Context, cfg *config.Config, dryRun bool) (Result, error) {
	if err := requireRestoreTarget(cfg); err != nil {
		return Result{}, err
	}

	restoreAdminDSN, err := AdminDSN(cfg)
	if err != nil {
		return Result{}, err
	}

	primaryAdminDSN, err := PrimaryAdminDSN(cfg)
	if err != nil {
		return Result{}, err
	}

	logins, err := ServiceLogins(cfg, cfg.TiDBAdminAddr)
	if err != nil {
		return Result{}, err
	}

	result := newResult(StageVerifyRestore, dryRun, loginLabels(logins))
	restorePool, err := tidb.NewPool(ctx, restoreAdminDSN)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.restore_pool_failed", slog.String("err", err.Error()))

		return result, fmt.Errorf("open TiDB restore admin pool: %w", err)
	}

	defer func() { _ = restorePool.Close() }()

	if dryRun {
		present, version, err := tidbmigration.AppliedVersion(ctx, restoreAdminDSN)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.cutover.restore_version_failed",
				slog.String("err", err.Error()),
			)

			return result, fmt.Errorf("read restored TiDB migration version: %w", err)
		}

		markers, err := readRestoreMarkers(ctx, restorePool)
		if err != nil {
			return result, err
		}

		result.MigrationPresent = present
		result.MigrationVersion = version
		result.Markers = markers

		return result, nil
	}

	return executeVerifyRestore(ctx, restoreAdminDSN, primaryAdminDSN, restorePool, logins, result)
}

func executeVerifyRestore(
	ctx context.Context,
	restoreAdminDSN string,
	primaryAdminDSN string,
	restorePool *sql.DB,
	logins []LoginSpec,
	result Result,
) (Result, error) {
	version, groups, err := verifySchemaState(ctx, restoreAdminDSN, restorePool)
	if err != nil {
		return result, err
	}

	markers, err := verifyRestoreMarkers(ctx, restorePool)
	if err != nil {
		return result, err
	}

	if err := verifyLoginsAndIsolation(ctx, restorePool, logins); err != nil {
		return result, err
	}

	if err := audit.VerifyTiDBChains(ctx, restorePool); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.restore_chains_failed",
			slog.String("err", err.Error()),
		)

		return result, fmt.Errorf("verify restored TiDB audit chains: %w", err)
	}

	primaryPool, err := tidb.NewPool(ctx, primaryAdminDSN)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.primary_pool_failed", slog.String("err", err.Error()))

		return result, fmt.Errorf("open primary TiDB admin pool: %w", err)
	}

	defer func() { _ = primaryPool.Close() }()

	if err := dropRestoreDrill(ctx, primaryPool); err != nil {
		return result, err
	}

	result.MigrationPresent = true
	result.MigrationVersion = version
	result.OutboxGroups = groups
	result.Markers = markers
	result.DrillDropped = true
	slog.InfoContext(
		ctx,
		"tidb.cutover.verify_restore_completed",
		slog.Int64("migration_version", version),
		slog.Int("outbox_groups", groups),
	)

	return result, nil
}

func requireRestoreTarget(cfg *config.Config) error {
	if cfg.TiDBAdminAddr == "" {
		return ErrRestoreAddr
	}

	if cfg.TiDBRootPassword == "" {
		return ErrRestoreRootSecret
	}

	primaryAddr, err := parseDSNAddr(cfg.DatabaseURL)
	if err != nil {
		return err
	}

	if cfg.TiDBAdminAddr == primaryAddr {
		return ErrRestoreAddr
	}

	return nil
}
