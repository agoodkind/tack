package tidb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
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
		ID:        record.ID,
		UserID:    record.UserID,
		Label:     record.Label,
		ExpiresAt: record.ExpiresAt,
		CreatedAt: record.CreatedAt,
	}
}

// Create stores a token digest and its audit event together.
//
// The repository assigns a new UUIDv7 to the token.
//
//	record, err := tokens.Create(ctx, orgID, userID, raw, label)
func (repo *TokenRepo) Create(
	ctx context.Context,
	orgID uuid.UUID,
	userID uuid.UUID,
	raw string,
	label string,
) (*token.Token, error) {
	return repo.CreateWithID(ctx, orgID, uuid.Must(uuid.NewV7()), userID, raw, label)
}

// CreateWithID stores a token digest for a supplied ID.
//
// The caller can use this ID to reconcile an uncertain commit.
//
//	record, err := tokens.CreateWithID(ctx, orgID, tokenID, userID, raw, label)
func (repo *TokenRepo) CreateWithID(
	ctx context.Context,
	orgID uuid.UUID,
	tokenID uuid.UUID,
	userID uuid.UUID,
	raw string,
	label string,
) (*token.Token, error) {
	return repo.insertToken(ctx, orgID, tokenID, userID, raw, label, nil)
}

// CreateExpiring stores a token digest with an expiry.
//
// The repository converts the expiry to UTC before storing it.
//
//	record, err := tokens.CreateExpiring(ctx, orgID, userID, raw, label, expiry)
func (repo *TokenRepo) CreateExpiring(
	ctx context.Context,
	orgID uuid.UUID,
	userID uuid.UUID,
	raw string,
	label string,
	expiresAt time.Time,
) (*token.Token, error) {
	expiresAt = expiresAt.UTC()

	return repo.insertToken(ctx, orgID, uuid.Must(uuid.NewV7()), userID, raw, label, &expiresAt)
}

func (repo *TokenRepo) insertToken(
	ctx context.Context,
	orgID uuid.UUID,
	tokenID uuid.UUID,
	userID uuid.UUID,
	raw string,
	label string,
	expiresAt *time.Time,
) (*token.Token, error) {
	operation, err := accountOperation(ctx, audit.VerbAuthTokenCreate, orgID)
	if err != nil {
		return nil, err
	}

	digest := sha256.Sum256([]byte(raw))
	var stored *token.Token
	err = changeTransaction(
		ctx,
		repo.db,
		func(transaction *sql.Tx) error {
			const insert = "INSERT INTO tack.api_tokens (id, user_id, token_hash, label, expires_at) VALUES (?, ?, ?, ?, ?)"
			if _, err := transaction.ExecContext(
				ctx,
				insert,
				tokenID[:],
				userID[:],
				digest[:],
				label,
				expiresAt,
			); err != nil {
				slog.ErrorContext(
					ctx,
					"tidb.token_insert_failed",
					slog.String("err", databaseErrorKind(err)),
				)

				return fmt.Errorf("insert TiDB token %s: %w", tokenID, err)
			}

			const query = "SELECT " + authFields + " FROM tack.api_tokens WHERE id = ?"
			record, err := readToken(ctx, transaction.QueryRowContext(ctx, query, tokenID[:]))
			if err != nil {
				return err
			}

			stored = record

			return queueAccountChange(
				ctx,
				transaction,
				operation,
				postgres.TokenTarget(tokenID, ""),
				nil,
				tokenRevisionFor(record),
			)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create TiDB token %s: %w", tokenID, err)
	}

	return stored, nil
}
