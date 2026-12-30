package tidb_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
)

const testAccountDatabase = "tack"

func TestTiDBMigrateAndRestrictApplication(t *testing.T) {
	dsn := tidbtest.Engine.TiDB(t)
	ctx := t.Context()
	if err := tidbmigration.Migrate(ctx, dsn); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}

	present, version, err := tidbmigration.AppliedVersion(ctx, dsn)
	if err != nil || !present || version != 5 {
		t.Fatalf("migration history = %t, %d, %v", present, version, err)
	}

	admin := tidbtest.Engine.TiDBPool(t, dsn)

	var groupCount int
	if err := admin.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.outbox_groups").Scan(
		&groupCount,
	); err != nil {
		t.Fatal(err)
	}

	if groupCount != 256 {
		t.Fatalf("outbox group count = %d, want 256", groupCount)
	}

	app := integrationRoleLogin(t, dsn, "tack_app")
	eventID := uuid.New()
	if _, err := app.ExecContext(
		ctx,
		"INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (0, ?, ?)",
		eventID[:],
		[]byte("{}"),
	); err != nil {
		t.Fatalf("enqueue with app role: %v", err)
	}

	t.Cleanup(func() {
		if _, err := admin.ExecContext(
			context.WithoutCancel(ctx),
			"DELETE FROM audit.pending_events WHERE event_id = ?",
			eventID[:],
		); err != nil {
			t.Error(err)
		}
	})

	for _, query := range []string{
		"SELECT event FROM audit.pending_events WHERE event_id = ?",
		"UPDATE audit.pending_events SET event = '{}' WHERE event_id = ?",
		"DELETE FROM audit.pending_events WHERE event_id = ?",
		"INSERT INTO audit.events (event_id) VALUES (?)",
	} {
		_, err := app.ExecContext(ctx, query, eventID[:])
		if !accessDenied(err) {
			t.Errorf("app role %s: got %v, want access denied", query, err)
		}
	}

	parsedDSN, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}

	parsedDSN.DBName = testAccountDatabase
	dsnWithTackDB := parsedDSN.FormatDSN()

	reader := integrationRoleLogin(t, dsnWithTackDB, "tack_audit_reader")
	var pending int
	const count = "SELECT COUNT(created_at) FROM audit.pending_events"
	if err := reader.QueryRowContext(ctx, count).Scan(&pending); err != nil || pending == 0 {
		t.Fatalf("reader count of pending events = %d, %v", pending, err)
	}

	if _, err := reader.ExecContext(ctx, "SELECT event FROM audit.pending_events"); !accessDenied(
		err,
	) {
		t.Fatalf("reader query for pending event bodies: got %v, want access denied", err)
	}

	publisher := integrationRoleLogin(t, dsnWithTackDB, "tack_audit_publisher")
	var publisherGroups int
	if err := publisher.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.outbox_groups").Scan(
		&publisherGroups,
	); err != nil || publisherGroups != 256 {
		t.Fatalf("publisher outbox group count = %d, %v", publisherGroups, err)
	}
}

func accessDenied(err error) bool {
	var denied *mysql.MySQLError

	return errors.As(err, &denied) && (denied.Number == 1142 || denied.Number == 1143)
}

func integrationRoleLogin(t *testing.T, dsn, role string) *sql.DB {
	t.Helper()

	return integrationLogin(
		t,
		dsn,
		func(identity string) []string {
			return []string{
				"GRANT '" + role + "' TO " + identity,
				"SET DEFAULT ROLE '" + role + "' TO " + identity,
			}
		},
	)
}

func integrationLogin(t *testing.T, dsn string, grants func(string) []string) *sql.DB {
	t.Helper()
	ctx := t.Context()
	admin := tidbtest.Engine.TiDBPool(t, dsn)

	name := "qa_" + uuid.New().String()[:8]
	password := uuid.NewString()
	identity := fmt.Sprintf("'%s'@'%%'", name)
	create := fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, password)
	if _, err := admin.ExecContext(ctx, create); err != nil {
		t.Fatalf("create disposable SQL login: %v", err)
	}

	t.Cleanup(func() {
		if _, err := admin.ExecContext(
			context.WithoutCancel(ctx),
			"DROP USER "+identity,
		); err != nil {
			t.Error(err)
		}
	})

	for _, query := range grants(identity) {
		if _, err := admin.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}

	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}

	parsed.User, parsed.Passwd = name, password

	return tidbtest.Engine.TiDBPool(t, parsed.FormatDSN())
}
