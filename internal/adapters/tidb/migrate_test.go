package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

func TestConnectionConfigClearsDefaultDatabase(t *testing.T) {
	t.Parallel()

	config, err := connectionConfig(
		"tack_audit_publisher:fixture_secret_01@tcp(tack-tidb:4000)/tack?tls=false",
	)
	if err != nil {
		t.Fatal(err)
	}

	if config.DBName != "" {
		t.Fatalf("DBName = %q, want empty", config.DBName)
	}

	if !config.ParseTime {
		t.Fatal("ParseTime = false, want true")
	}

	if got := config.Params["time_zone"]; got != "'+00:00'" {
		t.Fatalf("time_zone = %q, want %q", got, "'+00:00'")
	}

	if got := config.Params["tidb_txn_mode"]; got != "'pessimistic'" {
		t.Fatalf("tidb_txn_mode = %q, want %q", got, "'pessimistic'")
	}
}

func TestTiDBMigrateAndRestrictApplication(t *testing.T) {
	dsn := os.Getenv("TACK_TEST_TIDB_DSN")
	if dsn == "" {
		t.Skip("set TACK_TEST_TIDB_DSN to a disposable TiDB instance")
	}

	ctx := t.Context()
	if err := Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}

	if err := Migrate(ctx, dsn); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}

	present, version, err := AppliedVersion(ctx, dsn)
	if err != nil || !present || version != 5 {
		t.Fatalf("migration history = %t, %d, %v", present, version, err)
	}

	admin, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = admin.Close() })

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

	parsedDSN.DBName = accountDatabase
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
	config, err := connectionConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}

	admin, err := openPool(ctx, config)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = admin.Close() })

	name := "qa_" + uuid.New().String()[:8]
	password := uuid.NewString()
	identity := fmt.Sprintf("'%s'@'%%'", name)
	create := fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, password)
	if _, err := admin.ExecContext(ctx, create); err != nil {
		t.Fatal("create disposable SQL login")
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

	config.User, config.Passwd = name, password
	app, err := openPool(ctx, config)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = app.Close() })

	return app
}
