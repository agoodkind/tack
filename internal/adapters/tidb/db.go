// Package tidb stores Tack accounts and audit records in TiDB.
package tidb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	maxOpenConnections = 32
	maxIdleConnections = 8
	connectionLifetime = 5 * time.Minute
)

func connectionConfig(dsn string) (*mysql.Config, error) {
	if dsn == "" {
		return nil, fmt.Errorf("set a TiDB connection string")
	}

	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse TiDB connection string: %w", err)
	}

	config.ParseTime = true
	config.Loc = time.UTC
	if config.Params == nil {
		config.Params = make(map[string]string)
	}

	config.Params["time_zone"] = "'+00:00'"
	config.Params["tidb_txn_mode"] = "'pessimistic'"
	return config, nil
}

// NewPool opens and checks a TiDB connection pool without applying migrations.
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
