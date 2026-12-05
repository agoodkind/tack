package audit

import (
	"context"
	"errors"
	"log/slog"

	"github.com/go-sql-driver/mysql"
)

func logAuditStorageFailure(ctx context.Context, err error) error {
	if serverError, ok := errors.AsType[*mysql.MySQLError](err); ok {
		slog.ErrorContext(
			ctx,
			"audit.storage.failed",
			slog.String("err", "TiDB rejected the audit operation"),
			slog.Int("server_code", int(serverError.Number)),
		)

		return err
	}

	slog.ErrorContext(ctx, "audit.storage.failed", slog.Any("err", err))

	return err
}
