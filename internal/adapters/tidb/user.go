package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/user"
)

// UserRepo reads and creates Tack user accounts in TiDB.
type UserRepo struct {
	db *sql.DB
}

// NewUserRepo creates a TiDB user repository.
func NewUserRepo(db *sql.DB) *UserRepo {
	return &UserRepo{db: db}
}

const userColumns = "id, email, display_name, created_at, updated_at"

type userRevision struct {
	*user.User
	IsActive bool `json:"is_active"`
}

// Create inserts a user and its audit event in one transaction.
func (repo *UserRepo) Create(ctx context.Context, record *user.User) (*user.User, error) {
	id := record.ID
	if id == uuid.Nil {
		id = uuid.Must(uuid.NewV7())
	}

	operation, err := accountOperation(ctx, audit.VerbUserCreate, audit.SystemOrgID())
	if err != nil {
		return nil, err
	}

	stored := new(user.User)
	err = changeTransaction(ctx, repo.db, func(tx *sql.Tx) error {
		const insert = "INSERT INTO tack.users (id, email, display_name) VALUES (?, ?, ?)"
		if _, err := tx.ExecContext(ctx, insert, id[:], record.Email, record.DisplayName); err != nil {
			return err
		}

		const query = "SELECT " + userColumns + ", is_active FROM tack.users WHERE id = ?"
		var active bool
		if err := tx.QueryRowContext(ctx, query, id[:]).Scan(
			&stored.ID, &stored.Email, &stored.DisplayName, &stored.CreatedAt, &stored.UpdatedAt, &active,
		); err != nil {
			return err
		}

		current := &userRevision{User: stored, IsActive: active}
		return queueAccountChange(ctx, tx, operation, postgres.UserTarget(id), nil, current)
	})
	if err != nil {
		return nil, fmt.Errorf("create TiDB user %s: %w", id, err)
	}

	record.ID, record.CreatedAt, record.UpdatedAt = id, stored.CreatedAt, stored.UpdatedAt
	return record, nil
}

// GetByID reads an active user by ID.
func (repo *UserRepo) GetByID(ctx context.Context, id uuid.UUID) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE id = ? AND is_active"
	record, err := readUser(repo.db.QueryRowContext(ctx, query, id[:]))
	if err != nil {
		return nil, fmt.Errorf("get active TiDB user %s: %w", id, err)
	}
	return record, nil
}

// GetByIDIncludingInactive reads a user by ID regardless of account state.
func (repo *UserRepo) GetByIDIncludingInactive(ctx context.Context, id uuid.UUID) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE id = ?"
	record, err := readUser(repo.db.QueryRowContext(ctx, query, id[:]))
	if err != nil {
		return nil, fmt.Errorf("get TiDB user %s: %w", id, err)
	}
	return record, nil
}

// GetByEmail reads an active user by exact email.
func (repo *UserRepo) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE email = ? AND is_active"
	record, err := readUser(repo.db.QueryRowContext(ctx, query, email))
	if err != nil {
		return nil, fmt.Errorf("get active TiDB user by email: %w", err)
	}
	return record, nil
}

// GetByEmailIncludingInactive reads a user by exact email regardless of account state.
func (repo *UserRepo) GetByEmailIncludingInactive(ctx context.Context, email string) (*user.User, error) {
	const query = "SELECT " + userColumns + " FROM tack.users WHERE email = ?"
	record, err := readUser(repo.db.QueryRowContext(ctx, query, email))
	if err != nil {
		return nil, fmt.Errorf("get TiDB user by email: %w", err)
	}
	return record, nil
}

func readUser(row scanner) (*user.User, error) {
	record := new(user.User)
	err := row.Scan(&record.ID, &record.Email, &record.DisplayName, &record.CreatedAt, &record.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return record, nil
}
