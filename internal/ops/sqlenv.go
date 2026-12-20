package ops

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
)

type envSQLRepos struct {
	users   actAsUserFinder
	members org.MemberRepository
}

// openEnvSQL opens the TiDB SQL pool for an ops environment.
func openEnvSQL(ctx context.Context, cfg *config.Config) (*sql.DB, error) {
	database, err := tidb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.ErrorContext(ctx, "ops.tidb_open_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("tidb: %w", err)
	}

	return database, nil
}

func closeEnvSQL(tidbPool *sql.DB) {
	if tidbPool != nil {
		_ = tidbPool.Close()
	}
}

func (e *Env) sqlRepos() envSQLRepos {
	return envSQLRepos{
		users:   tidb.NewUserRepo(e.TiDB),
		members: tidb.NewOrgMemberRepo(e.TiDB),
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
