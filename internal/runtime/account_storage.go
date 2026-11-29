package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/auth"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/domain/user"
	"goodkind.io/tack/internal/telemetry"
)

var errAccountBackend = errors.New("unsupported SQL backend")

type accountRuntime struct {
	users        user.Repository
	tokens       auth.TokenValidator
	members      org.MemberRepository
	databaseName string
	postgresPool *pgxpool.Pool
	ping         func(context.Context) error
	close        func()
}

func buildAccounts(ctx context.Context, cfg *config.Config) (accountRuntime, error) {
	switch cfg.SQLBackend {
	case config.SQLBackendTiDB:
		return buildTiDBAccounts(ctx, cfg.DatabaseURL)
	case "", config.SQLBackendYugabyte:
		return buildYugabyteAccounts(ctx, cfg.DatabaseURL)
	default:
		err := fmt.Errorf("SQL backend %q: %w", cfg.SQLBackend, errAccountBackend)
		slog.ErrorContext(ctx, "server.account_backend_invalid", slog.Any("err", err))

		return accountRuntime{}, err
	}
}

func buildYugabyteAccounts(ctx context.Context, dsn string) (accountRuntime, error) {
	pool, err := postgres.NewPool(
		ctx,
		dsn,
		&telemetry.CountingQueryTracer{Next: &telemetry.QueryTracer{}},
	)
	if err != nil {
		slog.ErrorContext(ctx, "server.yugabyte_accounts_failed", slog.Any("err", err))

		return accountRuntime{}, fmt.Errorf("open Yugabyte accounts: %w", err)
	}

	return accountRuntime{
		users:        postgres.NewUserRepo(pool),
		tokens:       postgres.NewTokenRepo(pool),
		members:      postgres.NewOrgMemberRepo(pool),
		databaseName: config.SQLBackendYugabyte,
		postgresPool: pool,
		ping: func(ctx context.Context) error {
			return postgres.PingFreshConnection(ctx, pool)
		},
		close: pool.Close,
	}, nil
}

func buildTiDBAccounts(ctx context.Context, dsn string) (accountRuntime, error) {
	pool, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(ctx, "server.tidb_accounts_failed", slog.Any("err", err))

		return accountRuntime{}, fmt.Errorf("open TiDB accounts: %w", err)
	}

	return accountRuntime{
		users:        tidb.NewUserRepo(pool),
		tokens:       tidb.NewTokenRepo(pool),
		members:      tidb.NewOrgMemberRepo(pool),
		databaseName: config.SQLBackendTiDB,
		postgresPool: nil,
		ping:         func(ctx context.Context) error { return tidb.PingFreshConnection(ctx, dsn) },
		close:        func() { _ = pool.Close() },
	}, nil
}

func (accounts accountRuntime) readRecovery(productReads audit.ReadLifecycle) *auditReadRecovery {
	if accounts.postgresPool == nil {
		return newAuditReadRecovery(productReads)
	}

	return newAuditReadRecovery(productReads, audit.NewPoolReadLifecycle(accounts.postgresPool))
}

func (accounts accountRuntime) cachedPrincipals(
	cfg *config.Config,
	members *auth.CachedMembers,
) (*auth.CachedTokenValidator, *auth.CachedUsers) {
	tokens := auth.NewCachedTokenValidator(
		accounts.tokens,
		cfg.AuthTokenCacheLifetime,
		cfg.AuthTokenCacheSize,
	)
	users := auth.NewCachedUsers(accounts.users, cfg.AuthUserCacheLifetime, cfg.AuthUserCacheSize)
	// A cold request reads the token and its holder's org set in one query.
	tokens.PrimeMembers(members)

	return tokens, users
}

func buildAuthMiddleware(
	cfg *config.Config,
	tokenRepo auth.TokenValidator,
	orgMembers auth.OrgLister,
	recorder audit.Recorder,
) func(http.Handler) http.Handler {
	if cfg.Env == "development" {
		slog.Warn("dev_auth.enabled")

		return auth.DevBearer(orgMembers, recorder)
	}

	return auth.Bearer(tokenRepo, orgMembers, recorder)
}
