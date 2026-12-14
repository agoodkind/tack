package runtime

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/config"
)

func openRuntimeStores(
	ctx context.Context,
	cfg *config.Config,
	accounts accountRuntime,
) (*foundationdb.Stores, error) {
	stores, err := foundationdb.NewStores(
		cfg.FDBClusterFile,
		cfg.FDBTransactionTimeout,
		accounts.postgresPool,
	)
	if err != nil {
		slog.ErrorContext(ctx, "server.foundationdb_open_failed", slog.Any("err", err))

		return nil, fmt.Errorf("open FoundationDB stores: %w", err)
	}

	if cfg.SQLBackend == config.SQLBackendTiDB {
		if err := stores.RequireRevisionAudit(ctx); err != nil {
			slog.ErrorContext(ctx, "server.tidb_cutover_required", slog.Any("err", err))

			return nil, fmt.Errorf("check the TiDB cutover: %w", err)
		}
	}

	return stores, nil
}
