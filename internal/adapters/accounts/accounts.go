// Package accounts selects the SQL repositories for operator commands.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/domain/token"
	"goodkind.io/tack/internal/domain/user"
	"goodkind.io/tack/internal/telemetry"
)

var errUnsupportedBackend = errors.New("unsupported SQL backend")

// UserRepository reads accounts and creates an account with its audit event.
type UserRepository interface {
	user.Repository
	GetByIDIncludingInactive(ctx context.Context, userID uuid.UUID) (*user.User, error)
	GetByEmailIncludingInactive(ctx context.Context, email string) (*user.User, error)
	Create(ctx context.Context, record *user.User) (*user.User, error)
}

// TokenRepository reads credentials and records each change atomically.
type TokenRepository interface {
	GetByID(ctx context.Context, tokenID uuid.UUID) (*token.Token, error)
	List(ctx context.Context, userID uuid.UUID) ([]*token.Token, error)
	Create(ctx context.Context, orgID, userID uuid.UUID, raw, label string) (*token.Token, error)
	CreateWithID(
		ctx context.Context,
		orgID uuid.UUID,
		tokenID uuid.UUID,
		userID uuid.UUID,
		raw string,
		label string,
	) (*token.Token, error)
	Delete(ctx context.Context, orgID, tokenID uuid.UUID) error
}

// MemberRepository reads roles and records changes to membership atomically.
type MemberRepository interface {
	org.MemberRepository
	AddMember(ctx context.Context, member *org.Member) error
}

// Repositories gives these operator commands a shared SQL connection pool.
type Repositories struct {
	Users     UserRepository
	Tokens    TokenRepository
	Members   MemberRepository
	closePool func()
}

// Open connects to the SQL backend selected for the server.
//
// The returned repositories share one pool for the command.
//
// For these SQLBackend values:
//   - "tidb" opens Users, Tokens, and Members with TiDB repositories.
//   - "sqlite" returns an unsupported SQL backend error before connecting.
func Open(ctx context.Context, cfg *config.Config) (*Repositories, error) {
	switch cfg.SQLBackend {
	case config.SQLBackendTiDB:
		pool, err := tidb.NewPool(ctx, cfg.DatabaseURL)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"account.tidb_open_failed",
				slog.String("err", fmt.Sprintf("%T", err)),
			)

			return nil, fmt.Errorf("open TiDB operator accounts: %w", err)
		}

		return &Repositories{
			Users:     tidb.NewUserRepo(pool),
			Tokens:    tidb.NewTokenRepo(pool),
			Members:   tidb.NewOrgMemberRepo(pool),
			closePool: func() { _ = pool.Close() },
		}, nil
	case "", config.SQLBackendYugabyte:
		pool, err := postgres.NewPool(ctx, cfg.DatabaseURL, &telemetry.QueryTracer{})
		if err != nil {
			slog.ErrorContext(
				ctx,
				"account.yugabyte_open_failed",
				slog.String("err", fmt.Sprintf("%T", err)),
			)

			return nil, fmt.Errorf("open Yugabyte operator accounts: %w", err)
		}

		return NewYugabyte(pool), nil
	default:
		return nil, fmt.Errorf("%w: %q", errUnsupportedBackend, cfg.SQLBackend)
	}
}

// NewYugabyte builds operator repositories for an existing pool.
//
// The caller can release the pool through Repositories.Close.
//
//	repos := NewYugabyte(pool)
//	defer repos.Close() // Close also releases the supplied pool.
//	tokens, err := repos.Tokens.List(ctx, userID)
func NewYugabyte(pool *pgxpool.Pool) *Repositories {
	return &Repositories{
		Users:     postgres.NewUserRepo(pool),
		Tokens:    postgres.NewTokenRepo(pool),
		Members:   postgres.NewOrgMemberRepo(pool),
		closePool: pool.Close,
	}
}

// Close releases the account database connection pool.
//
// Each repository returned with this set uses the same pool.
//
// After a token command calls Close:
//   - Users, Tokens, and Members cannot start another database query.
//   - A later command must call Open to obtain a new pool.
func (repos *Repositories) Close() {
	repos.closePool()
}
