// Package tidb stores Tack accounts and audit records in TiDB.
package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-sql-driver/mysql"

	"goodkind.io/tack/internal/adapters/tidb/migration"
)

// NewPool opens a TiDB pool without applying migrations.
//
// Each connection connects without selecting a default database, reads
// timestamps in UTC, and uses pessimistic transactions.
//
//   - An empty connection string returns an error before opening a connection.
//   - A failed initial ping closes the pool and returns an error.
//   - A successful call returns a pool that the caller must close.
func NewPool(ctx context.Context, dsn string) (*sql.DB, error) {
	pool, err := migration.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.pool_open_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("open TiDB pool: %w", err)
	}

	return pool, nil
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
