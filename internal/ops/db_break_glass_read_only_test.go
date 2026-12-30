package ops

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
)

// TestDBBreakGlassRefusesWrites connects as the engine administrator (TACK-554).
func TestDBBreakGlassRefusesWrites(t *testing.T) {
	tidbDSN := tidbtest.Engine.TiDB(t)
	mail := mailpitFor(t)
	pool := tidbtest.Engine.TiDBPool(t, tidbDSN)
	reason := "TACK-554 proof " + uuid.NewString()[:8]
	deps := breakGlassDeps(t, pool, tidbDSN, "alarm@example.test", mail.Msmtprc)

	refused := []struct {
		name      string
		statement string
		absent    string
	}{
		{
			name:      "create table",
			statement: "CREATE TABLE tack.tack554_refused (id INT)",
			absent: "SELECT COUNT(*) = 0 FROM information_schema.tables " +
				"WHERE table_schema = 'tack' AND table_name = 'tack554_refused'",
		},
		{
			name:      "alter table",
			statement: "ALTER TABLE tack.users ADD COLUMN tack554_refused INT",
			absent: "SELECT COUNT(*) = 0 FROM information_schema.columns " +
				"WHERE table_schema = 'tack' AND table_name = 'users' AND column_name = 'tack554_refused'",
		},
		{
			name:      "insert",
			statement: "INSERT INTO tack.tack554_rows VALUES (1)",
			absent:    "SELECT COUNT(*) = 0 FROM tack.tack554_rows",
		},
	}
	if _, err := pool.ExecContext(
		t.Context(),
		"CREATE TABLE IF NOT EXISTS tack.tack554_rows (id INT)",
	); err != nil {
		t.Fatalf("create the insert target: %v", err)
	}

	t.Cleanup(func() { dropBreakGlassTestTables(t, pool) })

	for _, attempt := range refused {
		_, err := runBreakGlass(t, deps, attempt.statement, reason)
		if !errors.Is(err, errDBStatementWrites) {
			t.Fatalf("%s: err = %v, want the read-only refusal", attempt.name, err)
		}

		var unchanged bool
		if err := pool.QueryRowContext(t.Context(), attempt.absent).Scan(&unchanged); err != nil {
			t.Fatalf("%s: read the database after the refusal: %v", attempt.name, err)
		}

		if !unchanged {
			t.Fatalf("%s: the refused statement changed the database", attempt.name)
		}
	}

	turnsReadOnlyOff := []string{
		"COMMIT; SET SESSION transaction_read_only = 0; BEGIN; CREATE TABLE tack.tack554_refused (id INT); COMMIT",
		"SET TRANSACTION READ WRITE; CREATE TABLE tack.tack554_refused (id INT)",
	}
	for _, statement := range turnsReadOnlyOff {
		if _, err := runBreakGlass(t, deps, statement, reason); err == nil {
			t.Fatalf("%q: err = nil, want refusal", statement)
		}

		var absent bool
		if err := pool.QueryRowContext(t.Context(), refused[0].absent).Scan(&absent); err != nil ||
			!absent {
			t.Fatalf("%q created its table: absent = %v, err = %v", statement, absent, err)
		}
	}

	rows := breakGlassRows(t, pool, reason)
	wantRows := 2*len(refused) + len(turnsReadOnlyOff)
	if len(rows) != wantRows {
		t.Fatalf("ledger rows = %d, want attempts and access denials (%d)", len(rows), wantRows)
	}

	for i := 1; i < 2*len(refused); i += 2 {
		if rows[i].Outcome != audit.OutcomeRefused || rows[i].Error == nil {
			t.Fatalf(
				"ledger row %d = %+v, want the error outcome of a refused statement",
				i,
				rows[i],
			)
		}
	}

	result, err := runBreakGlass(t, deps, "SELECT @@transaction_read_only", reason)
	if err != nil {
		t.Fatalf("a SELECT must run: %v", err)
	}

	if result.RowsReturned != 1 || *result.Rows[0][0] != "1" {
		t.Fatalf("transaction_read_only = %v, want 1", result.Rows)
	}
}
