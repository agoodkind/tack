package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/adapters/tidb"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
)

// OpenAuditReader connects with the configured TiDB ledger reader role.
//
// The caller closes the returned reader after processing the results.
// If AUDIT_READER_DSN is empty, OpenAuditReader fails instead of using
// DATABASE_URL.
//
//	reader, err := factory.OpenAuditReader(ctx)
//	if err != nil {
//		return err
//	}
//	defer reader.Close()
func (f *Factory) OpenAuditReader(ctx context.Context) (*tidbaudit.Reader, error) {
	reader, err := openTiDBReader(ctx, f.Cfg.AuditReaderDSN)
	if err != nil {
		slog.ErrorContext(ctx, "audit.reader_open_failed", slog.Any("err", err))

		return nil, fmt.Errorf("read ledger using AUDIT_READER_DSN: %w", err)
	}

	return reader, nil
}

func openTiDBReader(ctx context.Context, dsn string) (*tidbaudit.Reader, error) {
	pool, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_reader_unavailable", slog.Any("err", err))

		return nil, fmt.Errorf("open TiDB reader pool: %w", err)
	}

	reader, err := tidbaudit.NewTiDBReader(ctx, pool)
	if err != nil {
		slog.ErrorContext(ctx, "audit.tidb_reader_open_failed", slog.Any("err", err))

		return nil, errors.Join(fmt.Errorf("open TiDB audit reader: %w", err), pool.Close())
	}

	return reader, nil
}
