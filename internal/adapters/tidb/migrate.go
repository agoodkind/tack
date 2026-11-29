package tidb

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

const accountDatabase = "tack"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the SQL files for the TiDB schema.
func Migrations() (fs.FS, error) {
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("open embedded TiDB migrations: %w", err)
	}
	return migrations, nil
}

// AppliedVersion reports whether TiDB has migration history and its latest version.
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
	if err := database.QueryRowContext(ctx, checkTable, accountDatabase, goose.DefaultTablename).Scan(&present); err != nil {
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

// Migrate applies the TiDB schema using the configured migration identity.
func Migrate(ctx context.Context, dsn string) error {
	return MigrateTo(ctx, dsn, goose.MaxVersion)
}

// MigrateTo applies the TiDB schema through a requested version.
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

	for _, schema := range []string{accountDatabase, "audit"} {
		query := "CREATE DATABASE IF NOT EXISTS " + schema + " CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"
		if _, err := bootstrap.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("create TiDB database %s: %w", schema, err)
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

	provider, err := goose.NewProvider(goose.DialectMySQL, database, migrations, goose.WithLocker(locker))
	if err != nil {
		return fmt.Errorf("load TiDB migrations: %w", err)
	}

	if _, err := provider.UpTo(ctx, target); err != nil {
		return fmt.Errorf("apply TiDB migrations through %d: %w", target, err)
	}

	return nil
}
