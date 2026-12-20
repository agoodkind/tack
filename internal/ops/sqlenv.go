package ops

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/telemetry"
)

var errUnsupportedOpsSQLBackend = errors.New("unsupported SQL backend")

type envSQLRepos struct {
	users   actAsUserFinder
	members org.MemberRepository
}

// openEnvSQL opens the configured SQL pool for an ops environment.
func openEnvSQL(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, *sql.DB, error) {
	switch cfg.SQLBackend {
	case config.SQLBackendTiDB:
		database, err := tidb.NewPool(ctx, cfg.DatabaseURL)
		if err != nil {
			slog.ErrorContext(ctx, "ops.tidb_open_failed", slog.String("err", err.Error()))

			return nil, nil, fmt.Errorf("tidb: %w", err)
		}

		return nil, database, nil
	case "", config.SQLBackendYugabyte:
		pool, err := postgres.NewPool(ctx, cfg.DatabaseURL, &telemetry.QueryTracer{})
		if err != nil {
			slog.ErrorContext(ctx, "ops.postgres_open_failed", slog.String("err", err.Error()))

			return nil, nil, fmt.Errorf("postgres: %w", err)
		}

		return pool, nil, nil
	default:
		err := fmt.Errorf("%w: %q", errUnsupportedOpsSQLBackend, cfg.SQLBackend)
		slog.ErrorContext(
			ctx,
			"ops.sql_backend_unsupported",
			slog.String("backend", cfg.SQLBackend),
			slog.String("err", err.Error()),
		)

		return nil, nil, err
	}
}

func closeEnvSQL(pool *pgxpool.Pool, tidbPool *sql.DB) {
	if pool != nil {
		pool.Close()
	}

	if tidbPool != nil {
		_ = tidbPool.Close()
	}
}

func (e *Env) sqlRepos() envSQLRepos {
	if e.TiDB != nil {
		return envSQLRepos{
			users:   tidb.NewUserRepo(e.TiDB),
			members: tidb.NewOrgMemberRepo(e.TiDB),
		}
	}

	return envSQLRepos{
		users:   postgres.NewUserRepo(e.Pool),
		members: postgres.NewOrgMemberRepo(e.Pool),
	}
}

func listTiDBOrgIDs(ctx context.Context, env *Env) (map[uuid.UUID]struct{}, error) {
	rows, err := env.TiDB.QueryContext(ctx, "SELECT DISTINCT org_id FROM tack.org_members")
	if err != nil {
		env.Log.ErrorContext(ctx, "ops.tidb_org_list_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("query TiDB org IDs: %w", err)
	}

	defer func() { _ = rows.Close() }()

	orgIDs := map[uuid.UUID]struct{}{}

	for rows.Next() {
		var orgID uuid.UUID
		if err := rows.Scan(&orgID); err != nil {
			env.Log.ErrorContext(ctx, "ops: scan org id", slog.String("err", err.Error()))

			continue
		}

		orgIDs[orgID] = struct{}{}
	}

	if err := rows.Err(); err != nil {
		env.Log.ErrorContext(ctx, "ops.tidb_org_rows_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("iterate TiDB org IDs: %w", err)
	}

	return orgIDs, nil
}
