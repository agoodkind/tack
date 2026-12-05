package servercli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
)

func collectLastChanges(
	ctx context.Context,
	factory *cli.Factory,
	deriver *audit.LastChangeDeriver,
) func(audit.Row) error {
	var stores *foundationdb.Stores
	readRevision := func(ctx context.Context, orgID uuid.UUID, digest string) ([]byte, error) {
		if stores == nil {
			opened, err := foundationdb.NewStores(
				factory.Cfg.FDBClusterFile,
				factory.Cfg.FDBTransactionTimeout,
				nil,
			)
			if err != nil {
				slog.ErrorContext(ctx, "audit.revision.database_open_failed", slog.Any("err", err))

				return nil, fmt.Errorf("open FoundationDB for audit revisions: %w", err)
			}

			stores = opened
		}

		return stores.ReadRevision(ctx, orgID, digest)
	}

	return func(row audit.Row) error { return deriver.AddRevision(ctx, row, readRevision) }
}
