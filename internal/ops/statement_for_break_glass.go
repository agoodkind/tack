package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
)

// dbStatementResult is the output of one statement.
type dbStatementResult struct {
	Tag       string
	Columns   []string
	Rows      [][]*string
	Truncated bool
}

var errDBStatementWrites = errors.New(
	"ops db sql is read-only and the statement changes data or schema; " +
		"a database write needs a migration or a reviewed ops command",
)

// runDBStatement runs one read-only SQL statement against TiDB. Every cell is
// returned as the server's text rendering.
func runDBStatement(
	ctx context.Context,
	dsn string,
	statement string,
) (dbStatementResult, error) {
	return runTiDBStatement(ctx, dsn, statement)
}

func dbStatementError(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "db.break_glass.query_failed", slog.String("err", err.Error()))
	if isTiDBReadOnlyError(err) {
		return fmt.Errorf("%w: %w", errDBStatementWrites, err)
	}

	return fmt.Errorf("run the break-glass statement: %w", err)
}

func dbStatementDenied(err error) bool {
	if errors.Is(err, errDBStatementWrites) {
		return true
	}

	return isTiDBAccessDeniedError(err)
}
