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
//	tokens := NewTokenRepo(database)
func NewTokenRepo(db *sql.DB) *TokenRepo {
	return &TokenRepo{db: db}
}

const authFields = "id, user_id, label, last_used, expires_at, created_at"

// Validate checks whether a bearer token exists and has not expired.
//
// The lookup uses the token's SHA-256 digest.
//
//	record, err := tokens.Validate(ctx, raw)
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
//	record, orgIDs, err := tokens.ValidateWithOrgs(ctx, raw)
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

// List returns a user's tokens with newer tokens first.
//
// Each record contains token metadata without the bearer value.
//
//	records, err := tokens.List(ctx, userID)
func (repo *TokenRepo) List(ctx context.Context, userID uuid.UUID) ([]*token.Token, error) {
	const query = "SELECT " + authFields + " FROM tack.api_tokens WHERE user_id = ? ORDER BY created_at DESC"
	rows, err := repo.db.QueryContext(ctx, query, userID[:])
	if err != nil {
		slog.ErrorContext(ctx, "tidb.token_list_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("list TiDB tokens for user %s: %w", userID, err)
	}

	defer func() { _ = rows.Close() }()

	var records []*token.Token

	for rows.Next() {
		record := new(token.Token)
		if err := rows.Scan(
			&record.ID,
			&record.UserID,
			&record.Label,
			&record.LastUsed,
			&record.ExpiresAt,
			&record.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("read TiDB token for user %s: %w", userID, err)
		}

		records = append(records, record)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list TiDB tokens for user %s: %w", userID, err)
	}

	return records, nil
}

// GetByID reads one token by ID.
//
// The read leaves the last used timestamp unchanged.
//
//	record, err := tokens.GetByID(ctx, tokenID)
func (repo *TokenRepo) GetByID(ctx context.Context, tokenID uuid.UUID) (*token.Token, error) {
	const query = "SELECT " + authFields + " FROM tack.api_tokens WHERE id = ?"
	record, err := readToken(ctx, repo.db.QueryRowContext(ctx, query, tokenID[:]))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("get TiDB token %s: %w", tokenID, domain.ErrNotFound)
	}

	if err != nil {
		slog.ErrorContext(ctx, "tidb.token_get_failed", slog.String("err", databaseErrorKind(err)))

		return nil, fmt.Errorf("get TiDB token %s: %w", tokenID, err)
	}

	return record, nil
}

func readToken(ctx context.Context, row *sql.Row) (*token.Token, error) {
	record := new(token.Token)
	if err := row.Scan(
		&record.ID,
		&record.UserID,
		&record.Label,
		&record.LastUsed,
		&record.ExpiresAt,
		&record.CreatedAt,
	); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.ErrorContext(
				ctx,
				"tidb.token_scan_failed",
				slog.String("err", databaseErrorKind(err)),
			)
		}

		return nil, fmt.Errorf("scan TiDB token: %w", err)
	}

	return record, nil
}
