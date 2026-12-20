// Package accounts selects the SQL repositories for operator commands.
package accounts

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/domain/token"
	"goodkind.io/tack/internal/domain/user"
)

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

// Open connects to the TiDB account database.
//
// The returned repositories share one pool for the command, and callers release
// that pool with Close when the command finishes.
//
//	repos, err := accounts.Open(ctx, cfg)
//	if err != nil {
//		return err
//	}
//	defer repos.Close()
func Open(ctx context.Context, cfg *config.Config) (*Repositories, error) {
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
