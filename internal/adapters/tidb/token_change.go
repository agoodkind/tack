package tidb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/token"
)

type tokenRevision struct {
	ID        uuid.UUID  `json:"id"`
	UserID    uuid.UUID  `json:"user_id"`
	Label     string     `json:"label"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func tokenRevisionFor(record *token.Token) *tokenRevision {
	return &tokenRevision{
		ID: record.ID, UserID: record.UserID, Label: record.Label,
		ExpiresAt: record.ExpiresAt, CreatedAt: record.CreatedAt,
	}
}

// Create stores the token digest and records the creation in one transaction.
func (repo *TokenRepo) Create(
	ctx context.Context, orgID, userID uuid.UUID, raw, label string,
) (*token.Token, error) {
	return repo.CreateWithID(ctx, orgID, uuid.Must(uuid.NewV7()), userID, raw, label)
}

// CreateWithID stores the token digest and records creation for a supplied token ID.
func (repo *TokenRepo) CreateWithID(
	ctx context.Context, orgID, id, userID uuid.UUID, raw, label string,
) (*token.Token, error) {
	return repo.insertToken(ctx, orgID, id, userID, raw, label, nil)
}

// CreateExpiring stores a token digest with an expiry and records its creation.
func (repo *TokenRepo) CreateExpiring(
	ctx context.Context, orgID, userID uuid.UUID, raw, label string, expiresAt time.Time,
) (*token.Token, error) {
	expiresAt = expiresAt.UTC()
	return repo.insertToken(ctx, orgID, uuid.Must(uuid.NewV7()), userID, raw, label, &expiresAt)
}

func (repo *TokenRepo) insertToken(
	ctx context.Context, orgID, id, userID uuid.UUID, raw, label string, expiresAt *time.Time,
) (*token.Token, error) {
	operation, err := accountOperation(ctx, audit.VerbAuthTokenCreate, orgID)
	if err != nil {
		return nil, err
	}

	digest := sha256.Sum256([]byte(raw))
	var stored *token.Token
	err = changeTransaction(ctx, repo.db, func(tx *sql.Tx) error {
		const insert = "INSERT INTO tack.api_tokens (id, user_id, token_hash, label, expires_at) VALUES (?, ?, ?, ?, ?)"
		if _, err := tx.ExecContext(ctx, insert, id[:], userID[:], digest[:], label, expiresAt); err != nil {
			return err
		}

		const query = "SELECT " + tokenColumns + " FROM tack.api_tokens WHERE id = ?"
		record, err := readToken(tx.QueryRowContext(ctx, query, id[:]))
		if err != nil {
			return err
		}

		stored = record
		return queueAccountChange(ctx, tx, operation, postgres.TokenTarget(id, ""), nil, tokenRevisionFor(record))
	})
	if err != nil {
		return nil, fmt.Errorf("create TiDB token %s: %w", id, err)
	}

	return stored, nil
}

// Delete revokes a token and records the revocation in one transaction.
func (repo *TokenRepo) Delete(ctx context.Context, orgID, id uuid.UUID) error {
	operation, err := accountOperation(ctx, audit.VerbAuthTokenRevoke, orgID)
	if err != nil {
		return err
	}

	err = changeTransaction(ctx, repo.db, func(tx *sql.Tx) error {
		const query = "SELECT " + tokenColumns + " FROM tack.api_tokens WHERE id = ? FOR UPDATE"
		record, err := readToken(tx.QueryRowContext(ctx, query, id[:]))
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}

		const deleteQuery = "DELETE FROM tack.api_tokens WHERE id = ?"
		if _, err := tx.ExecContext(ctx, deleteQuery, id[:]); err != nil {
			return err
		}

		return queueAccountChange(ctx, tx, operation, postgres.TokenTarget(id, ""), tokenRevisionFor(record), nil)
	})
	if err != nil {
		return fmt.Errorf("delete TiDB token %s: %w", id, err)
	}
	return nil
}
