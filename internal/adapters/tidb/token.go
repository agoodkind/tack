package tidb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/token"
)

// TokenRepo stores token digests and reads token authorization in TiDB.
type TokenRepo struct {
	db *sql.DB
}

// NewTokenRepo creates a TiDB token repository.
//
// The caller owns and closes the supplied pool.
//
// Example:
//
//	defer database.Close()
//	tokens := NewTokenRepo(database)
//	record, err := tokens.Validate(ctx, rawToken)
//	if err != nil {
//		return err
//	}
//	fmt.Println(record.ID)
func NewTokenRepo(db *sql.DB) *TokenRepo {
	return &TokenRepo{db: db}
}

const authFields = "id, user_id, label, last_used, expires_at, created_at"

// Validate checks whether a bearer token exists and has not expired.
//
// The lookup uses the token's SHA-256 digest.
//
// At 10:00 UTC, a matching token has these results:
//   - A token that expires at 10:01 UTC authenticates.
//   - A token that expires at 10:00 UTC returns domain.ErrUnauthenticated.
func (repo *TokenRepo) Validate(ctx context.Context, raw string) (*token.Token, error) {
	const query = "SELECT " + authFields + " FROM tack.api_tokens WHERE token_hash = ?" +
		" AND (expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6))"
	digest := sha256.Sum256([]byte(raw))
	record, err := readToken(ctx, repo.db.QueryRowContext(ctx, query, digest[:]))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrUnauthenticated
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.token_validation_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("validate TiDB token: %w", err)
	}

	return record, nil
}

// ValidateWithOrgs reads the token and its holder's membership IDs.
//
// The query reads both records in one statement.
//
// For a valid token belonging to a user in organizations A and B:
//   - The result contains the token and both organization IDs.
//   - After removing both memberships, the result still contains the token
//     and an empty organization list.
func (repo *TokenRepo) ValidateWithOrgs(
	ctx context.Context,
	raw string,
) (*token.Token, []uuid.UUID, error) {
	const query = `
		SELECT token.id, token.user_id, token.label, token.last_used, token.expires_at, token.created_at,
		       membership.org_id
		FROM tack.api_tokens AS token
		LEFT JOIN tack.org_members AS membership ON membership.user_id = token.user_id
		WHERE token.token_hash = ? AND (token.expires_at IS NULL OR token.expires_at > UTC_TIMESTAMP(6))`
	digest := sha256.Sum256([]byte(raw))
	rows, err := repo.db.QueryContext(ctx, query, digest[:])
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.token_membership_query_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, nil, fmt.Errorf("validate TiDB token and memberships: %w", err)
	}

	defer func() { _ = rows.Close() }()

	record := new(token.Token)
	orgIDs := []uuid.UUID{}
	found := false

	for rows.Next() {
		found = true
		var orgID uuid.NullUUID
		if err := rows.Scan(
			&record.ID,
			&record.UserID,
			&record.Label,
			&record.LastUsed,
			&record.ExpiresAt,
			&record.CreatedAt,
			&orgID,
		); err != nil {
			return nil, nil, fmt.Errorf("read TiDB token and memberships: %w", err)
		}

		if orgID.Valid {
			orgIDs = append(orgIDs, orgID.UUID)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read TiDB token and memberships: %w", err)
	}

	if !found {
		return nil, nil, domain.ErrUnauthenticated
	}

	return record, orgIDs, nil
}
