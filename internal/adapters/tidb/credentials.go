package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/token"
)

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
