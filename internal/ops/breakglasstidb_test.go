package ops

import (
	"database/sql/driver"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"goodkind.io/tack/internal/config"
)

func TestBuildTiDBBreakGlassConfigEnforcesReadOnlySingleStatement(t *testing.T) {
	t.Parallel()

	dsn := "tack_ops:secret@tcp(127.0.0.1:4000)/tack" +
		"?multiStatements=true&transaction_read_only=0&parseTime=true"
	connConfig, err := buildTiDBBreakGlassConfig(dsn)
	if err != nil {
		t.Fatalf("buildTiDBBreakGlassConfig: %v", err)
	}

	if connConfig.MultiStatements {
		t.Fatal("MultiStatements = true, want false")
	}

	if connConfig.ParseTime {
		t.Fatal("ParseTime = true, want false")
	}

	if connConfig.DBName != "" {
		t.Fatalf("DBName = %q, want empty", connConfig.DBName)
	}

	if connConfig.Params["transaction_read_only"] != "1" {
		t.Fatalf("transaction_read_only = %q, want 1", connConfig.Params["transaction_read_only"])
	}

	if connConfig.Params["time_zone"] != "'+00:00'" {
		t.Fatalf("time_zone = %q, want '+00:00'", connConfig.Params["time_zone"])
	}
}

func TestRunDBStatementTiDBRejectsInvalidDSN(t *testing.T) {
	t.Parallel()

	_, err := runDBStatement(
		t.Context(),
		config.SQLBackendTiDB,
		"postgres://user:pass@localhost:5432/tack",
		"SELECT 1",
	)
	if err == nil || !strings.Contains(err.Error(), "parse the database address") {
		t.Fatalf("err = %v, want DSN parse error", err)
	}
}

func TestExecuteTiDBReadOnlyQueryRowsAndNulls(t *testing.T) {
	t.Parallel()

	stub := &stubSQLDriver{
		requireReadOnly: true,
		onQuery: func(string) (*stubSQLRows, error) {
			return &stubSQLRows{
				columns: []string{"answer", "answer", "empty", "gone"},
				rows: [][]driver.Value{
					{int64(42), "glass", "", nil},
				},
				index: 0,
			}, nil
		},
	}

	database := openStubSQLDB(stub)
	defer func() { _ = database.Close() }()

	result, err := executeTiDBReadOnlyQuery(
		t.Context(),
		database,
		"SELECT 42 AS answer, 'glass' AS answer, '' AS empty, NULL AS gone",
	)
	if err != nil {
		t.Fatalf("executeTiDBReadOnlyQuery: %v", err)
	}

	if !stub.sawReadOnlyTx || !stub.rolledBack {
		t.Fatalf(
			"sawReadOnlyTx=%v rolledBack=%v, want both true",
			stub.sawReadOnlyTx,
			stub.rolledBack,
		)
	}

	if result.Tag != "SELECT 1" || result.Truncated || len(result.Columns) != 4 ||
		len(result.Rows) != 1 {
		t.Fatalf("result = %+v, want SELECT 1 with 4 columns and 1 row", result)
	}

	row := result.Rows[0]
	if row[0] == nil || *row[0] != "42" ||
		row[1] == nil || *row[1] != "glass" ||
		row[2] == nil || *row[2] != "" ||
		row[3] != nil {
		t.Fatalf("row = %v, want [42 glass '' nil]", row)
	}
}

func TestExecuteTiDBReadOnlyQueryTruncatesAtLimit(t *testing.T) {
	t.Parallel()

	rows := make([][]driver.Value, dbBreakGlassRowLimit+5)
	for i := range rows {
		rows[i] = []driver.Value{strconv.Itoa(i)}
	}

	database := openStubSQLDB(&stubSQLDriver{
		requireReadOnly: true,
		onQuery: func(string) (*stubSQLRows, error) {
			return &stubSQLRows{columns: []string{"n"}, rows: rows, index: 0}, nil
		},
	})
	defer func() { _ = database.Close() }()

	result, err := executeTiDBReadOnlyQuery(t.Context(), database, "SELECT n FROM seq")
	if err != nil {
		t.Fatalf("executeTiDBReadOnlyQuery: %v", err)
	}

	if len(result.Rows) != dbBreakGlassRowLimit || !result.Truncated {
		t.Fatalf(
			"rows=%d truncated=%v, want %d truncated=true",
			len(result.Rows),
			result.Truncated,
			dbBreakGlassRowLimit,
		)
	}
}

func TestTiDBBreakGlassErrorMappingAndTarget(t *testing.T) {
	t.Parallel()

	readOnlyErr := &mysql.MySQLError{
		Number:   mysqlErrReadOnlyTransaction,
		SQLState: [5]byte{'2', '5', '0', '0', '6'},
		Message:  "Cannot execute statement in a READ ONLY transaction.",
	}
	wrapped := dbStatementError(t.Context(), readOnlyErr)
	if !errors.Is(wrapped, errDBStatementWrites) {
		t.Fatalf("dbStatementError(1792) = %v, want errDBStatementWrites", wrapped)
	}

	if !dbStatementDenied(wrapped) {
		t.Fatal("dbStatementDenied(wrapped read-only) = false, want true")
	}

	optionErr := &mysql.MySQLError{
		Number:  mysqlErrOptionPreventsStatement,
		Message: "read-only option",
	}
	if !errors.Is(dbStatementError(t.Context(), optionErr), errDBStatementWrites) {
		t.Fatal("dbStatementError(1290) did not map to errDBStatementWrites")
	}

	for _, code := range []uint16{
		mysqlErrDBAccessDenied,
		mysqlErrTableAccessDenied,
		mysqlErrColumnAccessDenied,
		mysqlErrSpecificAccessDenied,
	} {
		denied := &mysql.MySQLError{Number: code, Message: "denied"}
		if !dbStatementDenied(denied) {
			t.Fatalf("dbStatementDenied(%d) = false, want true", code)
		}
	}

	syntaxErr := &mysql.MySQLError{Number: 1064, Message: "syntax error"}
	if dbStatementDenied(syntaxErr) {
		t.Fatal("dbStatementDenied(1064) = true, want false")
	}

	if got := dbBreakGlassTarget(config.SQLBackendTiDB); got != "tidb/database" {
		t.Fatalf("dbBreakGlassTarget(tidb) = %q, want tidb/database", got)
	}

	if got := dbBreakGlassTarget(config.SQLBackendYugabyte); got != "yugabyte/database" {
		t.Fatalf("dbBreakGlassTarget(yugabyte) = %q, want yugabyte/database", got)
	}
}
