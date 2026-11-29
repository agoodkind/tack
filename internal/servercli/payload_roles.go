package servercli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
)

func openAuditRedactor(ctx context.Context, cfg *config.Config) (*audit.Redactor, error) {
	if cfg.SQLBackend == config.SQLBackendTiDB {
		return openTiDBRedactor(ctx, cfg.AuditRedactorDSN)
	}

	redactor, err := audit.NewRedactor(ctx, cfg.AuditRedactorDSN)
	if err != nil {
		slog.ErrorContext(ctx, "audit.redactor_connection_failed", slog.Any("err", err))

		return nil, fmt.Errorf("open audit redactor: %w", err)
	}

	return redactor, nil
}

func openTiDBRedactor(ctx context.Context, dsn string) (*audit.Redactor, error) {
	pool, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_redactor_pool_failed", slog.Any("err", err))

		return nil, fmt.Errorf("open TiDB redactor pool: %w", err)
	}

	redactor, err := audit.NewTiDBRedactor(ctx, pool)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_redactor_connection_failed", slog.Any("err", err))

		return nil, errors.Join(fmt.Errorf("open TiDB redactor: %w", err), pool.Close())
	}

	return redactor, nil
}
