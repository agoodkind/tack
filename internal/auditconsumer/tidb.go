package auditconsumer

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/config"
)

type tiDBPools struct {
	writer    *sql.DB
	publisher *sql.DB
}

func openTiDBPools(ctx context.Context, cfg config.AuditConsumerSettings) (tiDBPools, error) {
	if cfg.SQLBackend != config.SQLBackendTiDB {
		return tiDBPools{writer: nil, publisher: nil}, nil
	}

	writer, err := tidb.NewPool(ctx, cfg.TiDBWriterDSN)
	if err != nil {
		slog.ErrorContext(ctx, "audit_consumer.tidb_writer_failed", slog.Any("err", err))

		return tiDBPools{}, fmt.Errorf("open TiDB ledger writer: %w", err)
	}

	publisher, err := tidb.NewPool(ctx, cfg.TiDBPublisherDSN)
	if err != nil {
		_ = writer.Close()
		slog.ErrorContext(ctx, "audit_consumer.tidb_publisher_failed", slog.Any("err", err))

		return tiDBPools{}, fmt.Errorf("open TiDB outbox publisher: %w", err)
	}

	return tiDBPools{writer: writer, publisher: publisher}, nil
}

func (p tiDBPools) close() {
	if p.publisher != nil {
		_ = p.publisher.Close()
	}

	if p.writer != nil {
		_ = p.writer.Close()
	}
}
