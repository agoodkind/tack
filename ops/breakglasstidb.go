package ops

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	// mysqlErrReadOnlyTransaction is ER_CANT_EXECUTE_IN_READ_ONLY_TRANSACTION.
	mysqlErrReadOnlyTransaction = 1792
	// mysqlErrOptionPreventsStatement is ER_OPTION_PREVENTS_STATEMENT.
	mysqlErrOptionPreventsStatement = 1290
	// mysqlErrDBAccessDenied is ER_DBACCESS_DENIED_ERROR.
	mysqlErrDBAccessDenied = 1044
	// mysqlErrTableAccessDenied is ER_TABLEACCESS_DENIED_ERROR.
	mysqlErrTableAccessDenied = 1142
	// mysqlErrColumnAccessDenied is ER_COLUMNACCESS_DENIED_ERROR.
	mysqlErrColumnAccessDenied = 1143
	// mysqlErrSpecificAccessDenied is ER_SPECIFIC_ACCESS_DENIED_ERROR.
	mysqlErrSpecificAccessDenied = 1227
)

func buildTiDBBreakGlassConfig(dsn string) (*mysql.Config, error) {
	connConfig, err := mysql.ParseDSN(dsn)
	if err != nil {
		slog.Error("db.break_glass.dsn_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("parse TiDB break-glass DSN: %w", err)
	}

	connConfig.DBName = ""
	connConfig.MultiStatements = false
	connConfig.ParseTime = false
	connConfig.Loc = time.UTC
	if connConfig.Params == nil {
		connConfig.Params = make(map[string]string)
	}

	connConfig.Params["time_zone"] = "'+00:00'"
	connConfig.Params["transaction_read_only"] = "1"

	return connConfig, nil
}

// runTiDBStatement runs one read-only SQL statement against TiDB. Disabling
// MultiStatements enforces the one-statement contract on the server side, and
// setting transaction_read_only with a read-only transaction prevents writes.
func runTiDBStatement(ctx context.Context, dsn, statement string) (dbStatementResult, error) {
	none := dbStatementResult{Tag: "", Columns: nil, Rows: nil, Truncated: false}
	connConfig, err := buildTiDBBreakGlassConfig(dsn)
	if err != nil {
		slog.ErrorContext(ctx, "db.break_glass.dsn_failed", slog.String("err", err.Error()))

		return none, fmt.Errorf("parse the database address for the break-glass statement: %w", err)
	}

	connector, err := mysql.NewConnector(connConfig)
	if err != nil {
		slog.ErrorContext(ctx, "db.break_glass.connect_failed", slog.String("err", err.Error()))

		return none, fmt.Errorf("open the database for the break-glass statement: %w", err)
	}

	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	defer func() { _ = database.Close() }()

	return executeTiDBReadOnlyQuery(ctx, database, statement)
}

func executeTiDBReadOnlyQuery(
	ctx context.Context,
	database *sql.DB,
	statement string,
) (dbStatementResult, error) {
	none := dbStatementResult{Tag: "", Columns: nil, Rows: nil, Truncated: false}
	transaction, err := database.BeginTx(
		ctx,
		&sql.TxOptions{Isolation: sql.LevelDefault, ReadOnly: true},
	)
	if err != nil {
		slog.ErrorContext(ctx, "db.break_glass.connect_failed", slog.String("err", err.Error()))

		return none, fmt.Errorf("open the database for the break-glass statement: %w", err)
	}

	defer func() { _ = transaction.Rollback() }()

	rows, err := transaction.QueryContext(ctx, statement)
	if err != nil {
		return none, dbStatementError(ctx, err)
	}

	defer func() { _ = rows.Close() }()

	return scanSQLRows(ctx, rows, statement)
}

func scanSQLRows(
	ctx context.Context,
	rows *sql.Rows,
	statement string,
) (dbStatementResult, error) {
	none := dbStatementResult{Tag: "", Columns: nil, Rows: nil, Truncated: false}
	columns, err := rows.Columns()
	if err != nil {
		return none, dbStatementError(ctx, err)
	}

	outcome := dbStatementResult{Tag: "", Columns: nil, Rows: nil, Truncated: false}
	if len(columns) > 0 {
		outcome.Columns = columns
	}

	values := make([]sql.NullString, len(columns))
	destinations := make([]any, len(columns))

	for i := range values {
		destinations[i] = &values[i]
	}

	for rows.Next() {
		if len(outcome.Rows) == dbBreakGlassRowLimit {
			outcome.Truncated = true

			break
		}

		if err := rows.Scan(destinations...); err != nil {
			return none, dbStatementError(ctx, err)
		}

		outcome.Rows = append(outcome.Rows, nullStringCells(values))
	}

	if err := rows.Close(); err != nil {
		return none, dbStatementError(ctx, err)
	}

	if err := rows.Err(); err != nil {
		return none, dbStatementError(ctx, err)
	}

	outcome.Tag = fmt.Sprintf("%s %d", dbStatementOperation(statement), len(outcome.Rows))

	return outcome, nil
}

func nullStringCells(values []sql.NullString) []*string {
	cells := make([]*string, 0, len(values))
	for _, value := range values {
		if !value.Valid {
			cells = append(cells, nil)

			continue
		}

		text := value.String
		cells = append(cells, &text)
	}

	return cells
}

const (
	dbReadOnlySQLState = "25006"
)

func isTiDBReadOnlyError(err error) bool {
	mysqlErr, ok := errors.AsType[*mysql.MySQLError](err)
	if !ok {
		return false
	}

	return string(mysqlErr.SQLState[:]) == dbReadOnlySQLState ||
		mysqlErr.Number == mysqlErrReadOnlyTransaction ||
		mysqlErr.Number == mysqlErrOptionPreventsStatement
}

func isTiDBAccessDeniedError(err error) bool {
	mysqlErr, ok := errors.AsType[*mysql.MySQLError](err)
	if !ok {
		return false
	}

	switch mysqlErr.Number {
	case mysqlErrDBAccessDenied,
		mysqlErrTableAccessDenied,
		mysqlErrColumnAccessDenied,
		mysqlErrSpecificAccessDenied:
		return true
	default:
		return false
	}
}
