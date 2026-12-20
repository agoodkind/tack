// Package tidb stores Tack accounts and audit records in TiDB.
package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	maxOpenConnections = 32
	maxIdleConnections = 8
	connectionLifetime = 5 * time.Minute
)

var errMissingConnectionString = errors.New("set a TiDB connection string")

func connectionConfig(dsn string) (*mysql.Config, error) {
	if dsn == "" {
		return nil, errMissingConnectionString
	}

	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		slog.Error("tidb.connection_config_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("parse TiDB connection string: %w", err)
	}

	config.DBName = ""
	config.ParseTime = true
	config.Loc = time.UTC
	if config.Params == nil {
		config.Params = make(map[string]string)
	}

	config.Params["time_zone"] = "'+00:00'"
	config.Params["tidb_txn_mode"] = "'pessimistic'"

	return config, nil
}

// NewPool opens a TiDB pool without applying migrations.
//
// Each connection connects without selecting a default database, reads
// timestamps in UTC, and uses pessimistic transactions.
//
//   - An empty connection string returns an error before opening a connection.
//   - A failed initial ping closes the pool and returns an error.
//   - A successful call returns a pool that the caller must close.
func NewPool(ctx context.Context, dsn string) (*sql.DB, error) {
	config, err := connectionConfig(dsn)
	if err != nil {
		return nil, err
	}

	return openPool(ctx, config)
}

func openPool(ctx context.Context, config *mysql.Config) (*sql.DB, error) {
	connector, err := mysql.NewConnector(config)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.connection_open_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("create TiDB connector: %w", err)
	}

	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(maxOpenConnections)
	database.SetMaxIdleConns(maxIdleConnections)
	database.SetConnMaxLifetime(connectionLifetime)

	if err := database.PingContext(ctx); err != nil {
		_ = database.Close()

		return nil, fmt.Errorf("ping TiDB: %w", err)
	}

	return database, nil
}

// PingFreshConnection probes TiDB outside the shared pool.
//
// A fresh connection checks whether TiDB accepts a new login, even when an
// application already has authenticated connections in its pool.
//
//   - After a password change, passing the old password reports a
//     login failure.
//   - Passing valid credentials opens, pings, and closes a separate pool.
func PingFreshConnection(ctx context.Context, dsn string) error {
	pool, err := NewPool(ctx, dsn)
	if err != nil {
		return err
	}

	if err := pool.Close(); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.probe_close_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return fmt.Errorf("close TiDB probe connection: %w", err)
	}

	return nil
}

func databaseErrorKind(err error) string {
	if databaseError, ok := errors.AsType[*mysql.MySQLError](err); ok {
		return fmt.Sprintf(
			"SQLSTATE %s (%d)",
			string(databaseError.SQLState[:]),
			databaseError.Number,
		)
	}

	return fmt.Sprintf("%T", err)
}
