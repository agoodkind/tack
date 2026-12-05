package auditmigration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	safeSQLState    = regexp.MustCompile("^[0-9A-Z]{5}$")
	errCopyStorage  = errors.New("audit copy database operation failed")
	errCopyConflict = errors.New("TiDB row differs from the source")
)

// SQL errors can quote token hashes and protected record fields. Report only
// structured error codes and the table or operation where the failure occurred.
func databaseFailure(operation string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", operation, err)
	}

	slog.Error(
		"audit.copy.database_failed",
		slog.String("operation", operation),
		slog.String("err", fmt.Sprintf("%T", err)),
	)

	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && safeSQLState.MatchString(postgresError.Code) {
		return fmt.Errorf(
			"%s: %w (YugabyteDB SQLSTATE %s)",
			operation,
			errCopyStorage,
			postgresError.Code,
		)
	}

	if mysqlError, ok := errors.AsType[*mysql.MySQLError](err); ok {
		return fmt.Errorf(
			"%s: %w (TiDB server code %d)",
			operation,
			errCopyStorage,
			mysqlError.Number,
		)
	}

	return fmt.Errorf("%s: %w (%T)", operation, errCopyStorage, err)
}

func logCopyFailure(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "audit.copy.failed", slog.Any("err", err))

	return err
}
