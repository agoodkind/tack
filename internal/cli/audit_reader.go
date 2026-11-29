package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
)

// OpenAuditReader connects with the configured ledger reader role.
//
// OpenAuditReader uses the same backend selection as the server. The caller
// closes the returned reader after processing the results.
//
//	reader, err := factory.OpenAuditReader(ctx)
func (f *Factory) OpenAuditReader(ctx context.Context) (*audit.Reader, error) {
	var reader *audit.Reader
	var err error
	if f.Cfg.SQLBackend == config.SQLBackendTiDB {
		reader, err = openTiDBReader(ctx, f.Cfg.AuditReaderDSN)
	} else {
		reader, err = audit.NewReader(ctx, f.Cfg.AuditReaderDSN)
	}

	if err != nil {
		slog.ErrorContext(ctx, "audit.reader_open_failed", slog.Any("err", err))

		return nil, fmt.Errorf("read ledger using AUDIT_READER_DSN: %w", err)
	}

	return reader, nil
}

func openTiDBReader(ctx context.Context, dsn string) (*audit.Reader, error) {
	pool, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_reader_unavailable", slog.Any("err", err))

		return nil, fmt.Errorf("open TiDB reader pool: %w", err)
	}

	reader, err := audit.NewTiDBReader(ctx, pool)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_reader_open_failed", slog.Any("err", err))

		return nil, errors.Join(fmt.Errorf("open TiDB audit reader: %w", err), pool.Close())
	}

	return reader, nil
}
