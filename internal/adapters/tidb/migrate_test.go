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
	if err != nil || !present || version != 4 {
		t.Fatalf("migration history = %t, %d, %v", present, version, err)
	}

	admin, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })

	var groupCount int
	if err := admin.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.outbox_groups").Scan(&groupCount); err != nil {
		t.Fatal(err)
	}
	if groupCount != 256 {
		t.Fatalf("outbox group count = %d, want 256", groupCount)
	}

	app := integrationUser(t, dsn)
	eventID := uuid.New()
	if _, err := app.ExecContext(ctx,
		"INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (0, ?, ?)",
		eventID[:], []byte("{}"),
	); err != nil {
		t.Fatalf("enqueue with app role: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.WithoutCancel(ctx), "DELETE FROM audit.pending_events WHERE event_id = ?", eventID[:]); err != nil {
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
		var denied *mysql.MySQLError
		if !errors.As(err, &denied) || (denied.Number != 1142 && denied.Number != 1143) {
			t.Errorf("app role %s: got %v, want access denied", query, err)
		}
	}
}

func integrationUser(t *testing.T, dsn string) *sql.DB {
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
		t.Fatal("create disposable app login")
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.WithoutCancel(ctx), "DROP USER "+identity); err != nil {
			t.Error(err)
		}
	})

	for _, query := range []string{
		"GRANT 'tack_app' TO " + identity,
		"SET DEFAULT ROLE 'tack_app' TO " + identity,
	} {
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
