package tidb

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

const accountDatabase = "tack"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations exposes the embedded TiDB schema files.
//
// Migration previews read these files without opening a database.
//
//	files, err := Migrations()
func Migrations() (fs.FS, error) {
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		slog.Error("tidb.migration_files_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("open embedded TiDB migrations: %w", err)
	}

	return migrations, nil
}

// AppliedVersion reads the newest recorded TiDB migration.
//
// The first result reports whether the migration history table exists.
//
//	present, version, err := AppliedVersion(ctx, dsn)
func AppliedVersion(ctx context.Context, dsn string) (bool, int64, error) {
	config, err := connectionConfig(dsn)
	if err != nil {
		return false, 0, err
	}

	config.DBName = ""
	database, err := openPool(ctx, config)
	if err != nil {
		return false, 0, err
	}

	defer func() { _ = database.Close() }()

	const checkTable = `
		SELECT EXISTS (SELECT 1 FROM information_schema.tables
		WHERE table_schema = ? AND table_name = ?)`
	var present bool
	row := database.QueryRowContext(ctx, checkTable, accountDatabase, goose.DefaultTablename)
	if err := row.Scan(&present); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.migration_status_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return false, 0, fmt.Errorf("check TiDB migration history: %w", err)
	}

	if !present {
		return false, 0, nil
	}

	const query = "SELECT COALESCE(MAX(version_id), 0) FROM " + accountDatabase + "." + goose.DefaultTablename +
		" WHERE is_applied"
	var version int64
	if err := database.QueryRowContext(ctx, query).Scan(&version); err != nil {
		return false, 0, fmt.Errorf("read TiDB migration version: %w", err)
	}

	return true, version, nil
}

// Migrate applies all pending TiDB schema migrations.
//
// The supplied connection uses the migration identity.
//
//	err := Migrate(ctx, dsn)
func Migrate(ctx context.Context, dsn string) error {
	return MigrateTo(ctx, dsn, goose.MaxVersion)
}

// MigrateTo applies TiDB migrations through a requested version.
//
// The provider locks the migration table while it applies changes.
//
//	err := MigrateTo(ctx, dsn, target)
func MigrateTo(ctx context.Context, dsn string, target int64) error {
	config, err := connectionConfig(dsn)
	if err != nil {
		return err
	}

	config.DBName = ""
	bootstrap, err := openPool(ctx, config)
	if err != nil {
		return err
	}

	defer func() { _ = bootstrap.Close() }()

	for _, create := range []string{
		"CREATE DATABASE IF NOT EXISTS tack CHARACTER SET utf8mb4 COLLATE utf8mb4_bin",
		"CREATE DATABASE IF NOT EXISTS audit CHARACTER SET utf8mb4 COLLATE utf8mb4_bin",
	} {
		if _, err := bootstrap.ExecContext(ctx, create); err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.migration_open_failed",
				slog.String("err", databaseErrorKind(err)),
			)

			return fmt.Errorf("create TiDB schemas: %w", err)
		}
	}

	config.DBName = accountDatabase
	database, err := openPool(ctx, config)
	if err != nil {
		return err
	}

	defer func() { _ = database.Close() }()

	migrations, err := Migrations()
	if err != nil {
		return err
	}

	locker, err := lock.NewMySQLTableLocker()
	if err != nil {
		return fmt.Errorf("create TiDB migration lock: %w", err)
	}

	provider, err := goose.NewProvider(
		goose.DialectMySQL,
		database,
		migrations,
		goose.WithLocker(locker),
	)
	if err != nil {
		return fmt.Errorf("load TiDB migrations: %w", err)
	}

	if _, err := provider.UpTo(ctx, target); err != nil {
		return fmt.Errorf("apply TiDB migrations through %d: %w", target, err)
	}

	return nil
}
