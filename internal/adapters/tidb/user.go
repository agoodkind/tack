package tidb

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain/user"
)

// UserRepo reads and creates Tack user accounts in TiDB.
type UserRepo struct {
	db *sql.DB
}

// NewUserRepo creates a TiDB user repository.
//
// The caller owns and closes the supplied pool.
//
// Example:
//
//	defer database.Close()
//	users := NewUserRepo(database)
//	created, err := users.Create(ctx, record)
//	if err != nil {
//		return err
//	}
//	fmt.Println(created.ID)
func NewUserRepo(db *sql.DB) *UserRepo {
	return &UserRepo{db: db}
}

const userColumns = "id, email, display_name, created_at, updated_at"

type userRevision struct {
	*user.User

	IsActive bool `json:"is_active"`
}

// Create inserts a user and its audit event together.
//
// The repository generates a UUIDv7 if the caller omits the user ID.
//
// For a new account registered as alex@example.test:
//   - A successful commit stores the account and queues user.create.
//   - If the audit insert fails, the transaction rolls back the account insert.
func (repo *UserRepo) Create(ctx context.Context, record *user.User) (*user.User, error) {
	userID := record.ID
	if userID == uuid.Nil {
		userID = uuid.Must(uuid.NewV7())
	}

	operation, err := accountOperation(ctx, audit.VerbUserCreate, audit.SystemOrgID())
	if err != nil {
		return nil, err
	}

	stored := new(user.User)
	err = changeTransaction(
		ctx,
		repo.db,
		func(transaction *sql.Tx) error {
			const insert = "INSERT INTO tack.users (id, email, display_name) VALUES (?, ?, ?)"
			if _, err := transaction.ExecContext(
				ctx,
				insert,
				userID[:],
				record.Email,
				record.DisplayName,
			); err != nil {
				slog.ErrorContext(
					ctx,
					"tidb.user_create_failed",
					slog.String("err", databaseErrorKind(err)),
				)

				return fmt.Errorf("insert TiDB user %s: %w", userID, err)
			}

			const query = "SELECT " + userColumns + ", is_active FROM tack.users WHERE id = ?"
			var active bool
			if err := transaction.QueryRowContext(ctx, query, userID[:]).Scan(
				&stored.ID,
				&stored.Email,
				&stored.DisplayName,
				&stored.CreatedAt,
				&stored.UpdatedAt,
				&active,
			); err != nil {
				return fmt.Errorf("read created TiDB user %s: %w", userID, err)
			}

			current := &userRevision{User: stored, IsActive: active}

			return queueAccountChange(
				ctx,
				transaction,
				operation,
				postgres.UserTarget(userID),
				nil,
				current,
			)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create TiDB user %s: %w", userID, err)
	}

	record.ID, record.CreatedAt, record.UpdatedAt = userID, stored.CreatedAt, stored.UpdatedAt

	return record, nil
}
