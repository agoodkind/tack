package config

import (
	"errors"
	"fmt"
	"log/slog"
)

const (
	// SQLBackendYugabyte uses the PostgreSQL driver and legacy migrations.
	SQLBackendYugabyte = "yugabyte"
	// SQLBackendTiDB uses the MySQL driver and TiDB migrations.
	SQLBackendTiDB = "tidb"
)

var errSQLBackend = errors.New("use yugabyte or tidb")

func validateSQLBackend(backend string) error {
	switch backend {
	case SQLBackendYugabyte, SQLBackendTiDB:
		return nil
	default:
		err := fmt.Errorf("TACK_SQL_BACKEND %q: %w", backend, errSQLBackend)
		slog.Error("config.sql_backend_invalid", slog.Any("err", err))

		return err
	}
}
