package servercli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/auth"
	"goodkind.io/tack/internal/config"
)

const mysqlTableDoesNotExist = 1146

// userIDNamespace separates user IDs based on email from node IDs.
// Development bearer authentication uses the same user ID after each
// database reset.
var userIDNamespace = uuid.MustParse("0a6f7572-cafe-dead-beef-000000000003")

// userIDForEmail derives a deterministic UUID from a lowercased email.
// Email case differences do not change the seed user's identity.
func userIDForEmail(email string) uuid.UUID {
	return uuid.NewSHA1(userIDNamespace, []byte(strings.ToLower(email)))
}

// generateToken returns a fresh random bearer token in the format every
// issuer uses.
func generateToken() (string, error) {
	raw, err := auth.NewBearerToken()
	if err != nil {
		slog.Error("seed.token_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("seed: generate token: %w", err)
	}

	return raw, nil
}

// orgsExist checks SQL membership records because FoundationDB stores
// the organization nodes. It returns false if migrations have not
// created org_members.
func orgsExist(ctx context.Context, cfg *config.Config) (bool, error) {
	return tiDBOrgsExist(ctx, cfg.DatabaseURL)
}

func tiDBOrgsExist(ctx context.Context, dsn string) (bool, error) {
	database, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"seed.tidb_orgs_exist_open_failed",
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return false, fmt.Errorf("open TiDB to check for existing organizations: %w", err)
	}

	defer func() { _ = database.Close() }()

	return tiDBOrgsExistInDB(ctx, database)
}

func tiDBOrgsExistInDB(ctx context.Context, database *sql.DB) (bool, error) {
	const query = "SELECT EXISTS(SELECT 1 FROM tack.org_members LIMIT 1)"
	var exists bool
	if err := database.QueryRowContext(ctx, query).Scan(&exists); err != nil {
		if isMySQLMissingTableError(err) {
			return false, nil
		}

		slog.ErrorContext(
			ctx,
			"seed.tidb_org_check_failed",
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return false, fmt.Errorf("check TiDB organizations after running server migrate: %w", err)
	}

	return exists, nil
}

func isMySQLMissingTableError(err error) bool {
	databaseError, ok := errors.AsType[*mysql.MySQLError](err)

	return ok && databaseError.Number == mysqlTableDoesNotExist
}
