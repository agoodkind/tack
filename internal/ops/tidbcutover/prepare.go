package tidbcutover

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/config"
)

const (
	expectedMigrationVersion = int64(5)
	expectedOutboxGroups     = 256
)

var (
	errMigrationVersion = errors.New("unexpected TiDB migration version")
	errOutboxGroupCount = errors.New("unexpected audit.outbox_groups row count")
)

func runPrepare(ctx context.Context, cfg *config.Config, dryRun bool) (Result, error) {
	adminDSN, err := AdminDSN(cfg)
	if err != nil {
		return Result{}, err
	}

	logins, err := ServiceLogins(cfg, cfg.TiDBAdminAddr)
	if err != nil {
		return Result{}, err
	}

	result := newResult(StagePrepare, dryRun, loginLabels(logins))
	if dryRun {
		present, version, err := tidbmigration.AppliedVersion(ctx, adminDSN)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.cutover.version_read_failed",
				slog.String("err", err.Error()),
			)

			return result, fmt.Errorf("read TiDB migration version: %w", err)
		}

		result.MigrationPresent = present
		result.MigrationVersion = version

		return result, nil
	}

	if err := tidbmigration.Migrate(ctx, adminDSN); err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.migrate_failed", slog.String("err", err.Error()))

		return result, fmt.Errorf("migrate TiDB schema: %w", err)
	}

	adminPool, err := tidb.NewPool(ctx, adminDSN)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.admin_pool_failed", slog.String("err", err.Error()))

		return result, fmt.Errorf("open TiDB admin pool: %w", err)
	}

	defer func() { _ = adminPool.Close() }()

	version, groups, err := verifySchemaState(ctx, adminDSN, adminPool)
	if err != nil {
		return result, err
	}

	if err := provisionLogins(ctx, adminPool, logins); err != nil {
		return result, err
	}

	if err := verifyLoginsAndIsolation(ctx, adminPool, logins); err != nil {
		return result, err
	}

	restoredAt, err := seedRestoreMarkers(ctx, adminPool, restoreMarkerPause)
	if err != nil {
		return result, err
	}

	result.MigrationPresent = true
	result.MigrationVersion = version
	result.OutboxGroups = groups
	result.RestoredAt = restoredAt
	slog.InfoContext(
		ctx,
		"tidb.cutover.prepare_completed",
		slog.Int64("migration_version", version),
		slog.Int("outbox_groups", groups),
		slog.String("restored_at", restoredAt),
	)

	return result, nil
}

func verifySchemaState(ctx context.Context, adminDSN string, pool *sql.DB) (int64, int, error) {
	present, version, err := tidbmigration.AppliedVersion(ctx, adminDSN)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.version_read_failed", slog.String("err", err.Error()))

		return 0, 0, fmt.Errorf("read TiDB migration version: %w", err)
	}

	if !present || version != expectedMigrationVersion {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.version_mismatch",
			slog.Bool("present", present),
			slog.Int64("version", version),
			slog.String("err", errMigrationVersion.Error()),
		)

		return 0, 0, fmt.Errorf(
			"%w: present=%t version=%d want=%d",
			errMigrationVersion,
			present,
			version,
			expectedMigrationVersion,
		)
	}

	var groups int
	if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.outbox_groups").Scan(
		&groups,
	); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.outbox_groups_count_failed",
			slog.String("err", err.Error()),
		)

		return 0, 0, fmt.Errorf("count audit.outbox_groups rows: %w", err)
	}

	if groups != expectedOutboxGroups {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.outbox_groups_mismatch",
			slog.Int("groups", groups),
			slog.String("err", errOutboxGroupCount.Error()),
		)

		return 0, 0, fmt.Errorf(
			"%w: got %d, want %d",
			errOutboxGroupCount,
			groups,
			expectedOutboxGroups,
		)
	}

	return version, groups, nil
}
