package servercli

import (
	"context"
	"log/slog"

	"goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
)

func configureTiDBAuditOutbox(factory *cli.Factory) {
	ctx := context.Background()
	stores, err := foundationdb.NewStores(
		factory.Cfg.FDBClusterFile,
		factory.Cfg.FDBTransactionTimeout,
		nil,
	)
	if err != nil {
		slog.ErrorContext(ctx, "audit.operator_foundationdb_open_failed", slog.Any("err", err))

		return
	}

	factory.SetAuditOutbox(audit.NewBatchAppendOutbox(stores.OpsOutbox))
}
