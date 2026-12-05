package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/user"
)

// GetByID reads an active user by ID.
//
// A missing or inactive account returns domain.ErrNotFound.
//
// When an operator deactivates an existing account:
//   - GetByID returns domain.ErrNotFound for its ID.
//   - GetByIDIncludingInactive still returns the account.
func (repo *UserRepo) GetByID(ctx context.Context, userID uuid.UUID) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE id = ? AND is_active"
	record, err := readUser(ctx, repo.db.QueryRowContext(ctx, query, userID[:]))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		slog.ErrorContext(ctx, "tidb.user_get_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("get active TiDB user %s: %w", userID, err)
	}

	return record, nil
}

// GetByIDIncludingInactive reads a user in any account state.
//
// Token revocation uses this lookup for inactive accounts.
//
// For a token owned by an inactive account:
//   - GetByIDIncludingInactive returns the account for a revocation check.
//   - GetByID returns domain.ErrNotFound instead.
func (repo *UserRepo) GetByIDIncludingInactive(
	ctx context.Context,
	userID uuid.UUID,
) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE id = ?"
	record, err := readUser(ctx, repo.db.QueryRowContext(ctx, query, userID[:]))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.user_get_any_state_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("get TiDB user %s: %w", userID, err)
	}

	return record, nil
}

// GetByEmail reads an active user by exact email.
//
// TiDB compares the email bytes without case folding.
//
// For an active account registered as alex@example.test:
//   - Looking up alex@example.test returns the account.
//   - Looking up Alex@example.test returns domain.ErrNotFound.
func (repo *UserRepo) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE email = ? AND is_active"
	record, err := readUser(ctx, repo.db.QueryRowContext(ctx, query, email))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.user_email_lookup_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("get active TiDB user by email: %w", err)
	}

	return record, nil
}

// GetByEmailIncludingInactive reads a user by exact email in any state.
//
// Operators can list credentials for inactive accounts.
//
// After deactivating the account registered as alex@example.test:
//   - This lookup still returns the account for alex@example.test.
//   - GetByEmail returns domain.ErrNotFound for that address.
func (repo *UserRepo) GetByEmailIncludingInactive(
	ctx context.Context,
	email string,
) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE email = ?"
	record, err := readUser(ctx, repo.db.QueryRowContext(ctx, query, email))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.user_email_lookup_any_state_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("get TiDB user by email: %w", err)
	}

	return record, nil
}

func readUser(ctx context.Context, row *sql.Row) (*user.User, error) {
	record := new(user.User)
	err := row.Scan(
		&record.ID,
		&record.Email,
		&record.DisplayName,
		&record.CreatedAt,
		&record.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		slog.ErrorContext(ctx, "tidb.user_scan_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("scan TiDB user: %w", err)
	}

	return record, nil
}
