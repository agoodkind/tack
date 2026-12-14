package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain"
)

// Delete revokes a token and records the revocation together.
//
// A missing token returns domain.ErrNotFound.
//
// For an existing token labeled "CI":
//   - A successful commit deletes the token and queues auth.token_revoke.
//   - If the audit insert fails, the transaction restores the token row.
func (repo *TokenRepo) Delete(ctx context.Context, orgID, tokenID uuid.UUID) error {
	operation, err := accountOperation(ctx, audit.VerbAuthTokenRevoke, orgID)
	if err != nil {
		return err
	}

	err = changeTransaction(
		ctx,
		repo.db,
		func(transaction *sql.Tx) error {
			const query = "SELECT " + authFields + " FROM tack.api_tokens WHERE id = ? FOR UPDATE"
			record, err := readToken(ctx, transaction.QueryRowContext(ctx, query, tokenID[:]))
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}

			if err != nil {
				return err
			}

			const deleteQuery = "DELETE FROM tack.api_tokens WHERE id = ?"
			if _, err := transaction.ExecContext(ctx, deleteQuery, tokenID[:]); err != nil {
				slog.ErrorContext(
					ctx,
					"tidb.token_delete_failed",
					slog.String("err", databaseErrorKind(err)),
				)

				return fmt.Errorf("delete TiDB token row %s: %w", tokenID, err)
			}

			return queueAccountChange(
				ctx,
				transaction,
				operation,
				postgres.TokenTarget(tokenID, ""),
				tokenRevisionFor(record),
				nil,
			)
		},
	)
	if err != nil {
		return fmt.Errorf("delete TiDB token %s: %w", tokenID, err)
	}

	return nil
}
