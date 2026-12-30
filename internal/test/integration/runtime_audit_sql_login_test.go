package integration_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"

	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
)

const sqlAuditLoginPrefix = "tack_test_change_"

// changeOnlyPool opens a TiDB pool on the DSN from changeOnlyDSN. Test cleanup
// closes the pool and drops the login.
func changeOnlyPool(t *testing.T, admin *sql.DB) *sql.DB {
	t.Helper()
	return tidbtest.Engine.TiDBPool(t, changeOnlyDSN(t, admin))
}

// changeOnlyDSN creates a TiDB user that can read and change tack.users,
// tack.api_tokens, and tack.org_members but cannot insert into
// audit.pending_events. Test cleanup drops the user.
func changeOnlyDSN(t *testing.T, admin *sql.DB) string {
	t.Helper()

	return createTiDBUserDSN(
		t,
		admin,
		tidbtest.Engine.TiDB(t),
		sqlAuditLoginPrefix,
		[]string{
			"GRANT SELECT, INSERT, UPDATE, DELETE ON tack.users TO %s",
			"GRANT SELECT, INSERT, UPDATE, DELETE ON tack.api_tokens TO %s",
			"GRANT SELECT, INSERT, UPDATE, DELETE ON tack.org_members TO %s",
		},
	)
}

// createTiDBUserDSN creates a disposable TiDB user, runs each grant statement
// formatted with the user identity, registers cleanup to drop the user, and
// returns adminDSN rewritten with the new user's credentials.
func createTiDBUserDSN(
	t *testing.T,
	admin *sql.DB,
	adminDSN string,
	prefix string,
	grants []string,
) string {
	t.Helper()
	suffix := make([]byte, 4)
	secret := make([]byte, 16)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatalf("generate login suffix: got error %v, want nil", err)
	}

	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("generate login password: got error %v, want nil", err)
	}

	login := prefix + hex.EncodeToString(suffix)
	password := hex.EncodeToString(secret)
	identity := fmt.Sprintf("'%s'@'%%'", login)
	ctx := t.Context()

	if _, err := admin.ExecContext(
		ctx,
		fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, password),
	); err != nil {
		t.Fatalf("create TiDB user %s: got error %v, want nil", login, err)
	}

	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.WithoutCancel(ctx), "DROP USER IF EXISTS "+identity)
	})

	for _, grant := range grants {
		if _, err := admin.ExecContext(ctx, fmt.Sprintf(grant, identity)); err != nil {
			t.Fatalf("grant privileges to %s: got error %v, want nil", login, err)
		}
	}

	parsed, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse TiDB connection string: got error %v, want nil", err)
	}

	parsed.User = login
	parsed.Passwd = password

	return parsed.FormatDSN()
}
