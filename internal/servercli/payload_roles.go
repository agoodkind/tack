package servercli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/adapters/tidb"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/core/config"
)

func openAuditRedactor(ctx context.Context, cfg *config.Config) (*tidbaudit.Redactor, error) {
	return openTiDBRedactor(ctx, cfg.AuditRedactorDSN)
}

func openTiDBRedactor(ctx context.Context, dsn string) (*tidbaudit.Redactor, error) {
	pool, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_redactor_pool_failed", slog.Any("err", err))

		return nil, fmt.Errorf("open TiDB redactor pool: %w", err)
	}

	redactor, err := tidbaudit.NewTiDBRedactor(ctx, pool)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_redactor_connection_failed", slog.Any("err", err))

		return nil, errors.Join(fmt.Errorf("open TiDB redactor: %w", err), pool.Close())
	}

	return redactor, nil
}
