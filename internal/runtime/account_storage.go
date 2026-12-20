package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/auth"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/domain/user"
)

const databaseProbeName = "tidb"

type accountRuntime struct {
	users        user.Repository
	tokens       auth.TokenValidator
	members      org.MemberRepository
	databaseName string
	ping         func(context.Context) error
	close        func()
}

func buildAccounts(ctx context.Context, cfg *config.Config) (accountRuntime, error) {
	pool, err := tidb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.ErrorContext(ctx, "server.tidb_accounts_failed", slog.Any("err", err))

		return accountRuntime{}, fmt.Errorf("open TiDB accounts: %w", err)
	}

	return accountRuntime{
		users:        tidb.NewUserRepo(pool),
		tokens:       tidb.NewTokenRepo(pool),
		members:      tidb.NewOrgMemberRepo(pool),
		databaseName: databaseProbeName,
		ping: func(ctx context.Context) error {
			return tidb.PingFreshConnection(ctx, cfg.DatabaseURL)
		},
		close: func() { _ = pool.Close() },
	}, nil
}

func (accounts accountRuntime) readRecovery(productReads audit.ReadLifecycle) *auditReadRecovery {
	return newAuditReadRecovery(productReads)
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
