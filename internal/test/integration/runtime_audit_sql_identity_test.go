package integration_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/datagen"
	"goodkind.io/tack/internal/domain/user"
	"goodkind.io/tack/internal/testenv"
)

// sqlAuditScaleName is the datagen scale of the SQL audit identities.
const sqlAuditScaleName = "small"

// sqlAuditConfig loads the server configuration for the test TiDB engine and
// FoundationDB cluster and sets its DATABASE_URL to dsn.
func sqlAuditConfig(t *testing.T, dsn string) *config.Config {
	t.Helper()
	t.Setenv("TACK_SQL_BACKEND", config.SQLBackendTiDB)
	t.Setenv("DATABASE_URL", testenv.TiDB(t))
	t.Setenv("FDB_CLUSTER_FILE", testenv.FoundationDB(t))
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load error = %v, want nil", err)
	}

	cfg.SQLBackend = config.SQLBackendTiDB
	cfg.DatabaseURL = dsn

	return cfg
}

func sqlAuditScale(t *testing.T) datagen.Scale {
	t.Helper()
	scale, err := datagen.ParseScale(sqlAuditScaleName)
	if err != nil {
		t.Fatalf("datagen.ParseScale(%q) error = %v, want nil", sqlAuditScaleName, err)
	}

	return scale
}

// bootstrapSQLAuditIdentities runs datagen.BootstrapIdentities for seed with
// ctx against the TiDB database at dsn and returns the identities.
func bootstrapSQLAuditIdentities(
	t *testing.T,
	ctx context.Context,
	dsn string,
	seed int64,
) datagen.Identities {
	t.Helper()
	identities, err := datagen.BootstrapIdentities(
		ctx,
		sqlAuditConfig(t, dsn),
		seed,
		sqlAuditScale(t),
	)
	if err != nil {
		t.Fatalf("datagen.BootstrapIdentities for seed %d error = %v, want nil", seed, err)
	}

	return identities
}

// plannedSQLAuditIdentities returns the identities that
// datagen.BootstrapIdentities creates for seed, without writing them.
func plannedSQLAuditIdentities(t *testing.T, seed int64) datagen.Identities {
	t.Helper()
	return datagen.PlanIdentities(sqlAuditConfig(t, testenv.TiDB(t)), seed, sqlAuditScale(t))
}

// createSQLAuditUser runs datagen.BootstrapIdentities for a new seed with an
// operation of principal against the test TiDB database. It returns the stored
// user of the first actor.
func createSQLAuditUser(
	t *testing.T,
	pool *sql.DB,
	principal audit.OperatorPrincipal,
) *user.User {
	t.Helper()
	ctx, _ := sqlAuditContext(t, principal)
	identities := bootstrapSQLAuditIdentities(t, ctx, testenv.TiDB(t), clock.Now().UnixNano())
	holderID := identities.Workspaces[0].Actors[0].UserID
	holder, err := tidb.NewUserRepo(pool).GetByID(t.Context(), holderID)
	if err != nil {
		t.Fatalf("UserRepo.GetByID(%s) error = %v, want nil", holderID, err)
	}

	return holder
}

// actorUserIDs returns the user ID of every actor in identities.
func actorUserIDs(identities datagen.Identities) []uuid.UUID {
	userIDs := make([]uuid.UUID, 0)

	for _, workspace := range identities.Workspaces {
		for _, actor := range workspace.Actors {
			userIDs = append(userIDs, actor.UserID)
		}
	}

	return userIDs
}

// sqlRows returns the sorted users, api_tokens, and org_members rows of
// userIDs as canonical text strings. The api_tokens rows omit token_hash.
func sqlRows(t *testing.T, pool *sql.DB, userIDs []uuid.UUID) []string {
	t.Helper()
	if len(userIDs) == 0 {
		return nil
	}

	placeholders := strings.Repeat("?,", len(userIDs)-1) + "?"

	args := make([]any, 0, len(userIDs))
	for _, userID := range userIDs {
		args = append(args, userID[:])
	}

	stored := make([]string, 0)

	userRows, err := pool.QueryContext(
		t.Context(),
		"SELECT HEX(id), email, display_name, is_active FROM tack.users WHERE id IN ("+placeholders+")",
		args...,
	)
	if err != nil {
		t.Fatalf("query tack.users for %v: got error %v, want nil", userIDs, err)
	}

	defer func() { _ = userRows.Close() }()

	for userRows.Next() {
		var idHex, email, displayName string
		var active bool
		if err := userRows.Scan(&idHex, &email, &displayName, &active); err != nil {
			t.Fatalf("scan tack.users row: got error %v, want nil", err)
		}

		stored = append(stored, fmt.Sprintf("users %s %s %s %t", idHex, email, displayName, active))
	}

	if err := userRows.Err(); err != nil {
		t.Fatalf("iterate tack.users rows: got error %v, want nil", err)
	}

	tokenRows, err := pool.QueryContext(
		t.Context(),
		"SELECT HEX(id), HEX(user_id), label, expires_at FROM tack.api_tokens WHERE user_id IN ("+placeholders+")",
		args...,
	)
	if err != nil {
		t.Fatalf("query tack.api_tokens for %v: got error %v, want nil", userIDs, err)
	}

	defer func() { _ = tokenRows.Close() }()

	for tokenRows.Next() {
		var idHex, userIDHex, label string
		var expiresAt sql.NullTime
		if err := tokenRows.Scan(&idHex, &userIDHex, &label, &expiresAt); err != nil {
			t.Fatalf("scan tack.api_tokens row: got error %v, want nil", err)
		}

		expiry := ""
		if expiresAt.Valid {
			expiry = expiresAt.Time.UTC().Format(time.RFC3339Nano)
		}

		stored = append(
			stored,
			fmt.Sprintf("api_tokens %s %s %s %s", idHex, userIDHex, label, expiry),
		)
	}

	if err := tokenRows.Err(); err != nil {
		t.Fatalf("iterate tack.api_tokens rows: got error %v, want nil", err)
	}

	memberRows, err := pool.QueryContext(
		t.Context(),
		"SELECT HEX(id), HEX(org_id), HEX(user_id), role FROM tack.org_members WHERE user_id IN ("+placeholders+")",
		args...,
	)
	if err != nil {
		t.Fatalf("query tack.org_members for %v: got error %v, want nil", userIDs, err)
	}

	defer func() { _ = memberRows.Close() }()

	for memberRows.Next() {
		var idHex, orgIDHex, userIDHex string
		var role int
		if err := memberRows.Scan(&idHex, &orgIDHex, &userIDHex, &role); err != nil {
			t.Fatalf("scan tack.org_members row: got error %v, want nil", err)
		}

		stored = append(
			stored,
			fmt.Sprintf("org_members %s %s %s %d", idHex, orgIDHex, userIDHex, role),
		)
	}

	if err := memberRows.Err(); err != nil {
		t.Fatalf("iterate tack.org_members rows: got error %v, want nil", err)
	}

	slices.Sort(stored)

	return stored
}

// requireSQLUnchanged requires the users, api_tokens, and org_members rows of
// userIDs to equal before. It requires the operator outbox to hold zero
// events with operationID as their operation ID.
func requireSQLUnchanged(
	t *testing.T,
	pool *sql.DB,
	userIDs []uuid.UUID,
	before []string,
	operationID uuid.UUID,
) {
	t.Helper()
	after := sqlRows(t, pool, userIDs)
	if !slices.Equal(after, before) {
		t.Fatalf(
			"stored rows after the failed audit write = %v, want the rows before it %v",
			after,
			before,
		)
	}

	if events := sqlOutboxEvents(t, pool, operationID); len(events) != 0 {
		t.Fatalf("outbox events for operation %s = %+v, want none", operationID, events)
	}
}
