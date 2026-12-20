package tidbcutover

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/tidb"
)

const (
	accessDeniedTableCode  = 1142
	accessDeniedColumnCode = 1143
)

var (
	errPrivilegeLeak = errors.New("TiDB role did not receive access denied")
	errPendingCount  = errors.New("unexpected audit.pending_events row count")
)

// verifyLeastPrivilege probes audit.pending_events with tack_app and
// tack_audit_reader and confirms denied statements fail with 1142 or 1143.
func verifyLeastPrivilege(
	ctx context.Context,
	adminPool *sql.DB,
	appLogin LoginSpec,
	readerLogin LoginSpec,
) error {
	appPool, err := tidb.NewPool(ctx, appLogin.DSN)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.app_pool_failed", slog.String("err", err.Error()))

		return fmt.Errorf("open TiDB app verification pool: %w", err)
	}

	defer func() { _ = appPool.Close() }()

	eventID := uuid.New()
	const insertProbe = "INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (0, ?, ?)"
	if _, err := appPool.ExecContext(ctx, insertProbe, eventID[:], []byte("{}")); err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.probe_insert_failed", slog.String("err", err.Error()))

		return fmt.Errorf("insert audit probe with tack_app: %w", err)
	}

	cleanedUp := false
	defer func() {
		if cleanedUp {
			return
		}

		cleanupCtx := context.WithoutCancel(ctx)
		if _, cleanupErr := adminPool.ExecContext(
			cleanupCtx,
			"DELETE FROM audit.pending_events WHERE event_id = ?",
			eventID[:],
		); cleanupErr != nil {
			slog.ErrorContext(
				cleanupCtx,
				"tidb.cutover.probe_cleanup_failed",
				slog.String("err", cleanupErr.Error()),
			)
		}
	}()

	if err := assertAppForbidden(ctx, appPool, eventID); err != nil {
		return err
	}

	if err := assertReaderIsolation(ctx, readerLogin); err != nil {
		return err
	}

	if _, err := adminPool.ExecContext(
		ctx,
		"DELETE FROM audit.pending_events WHERE event_id = ?",
		eventID[:],
	); err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.probe_delete_failed", slog.String("err", err.Error()))

		return fmt.Errorf("delete audit probe row: %w", err)
	}

	cleanedUp = true

	var remaining int
	if err := adminPool.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.pending_events").Scan(
		&remaining,
	); err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.probe_count_failed", slog.String("err", err.Error()))

		return fmt.Errorf("count remaining audit.pending_events rows: %w", err)
	}

	if remaining != 0 {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.probe_remaining_rows",
			slog.Int("remaining", remaining),
			slog.String("err", errPendingCount.Error()),
		)

		return fmt.Errorf("%w: got %d after probe cleanup, want 0", errPendingCount, remaining)
	}

	return nil
}

func assertAppForbidden(ctx context.Context, appPool *sql.DB, eventID uuid.UUID) error {
	queries := []string{
		"SELECT event FROM audit.pending_events WHERE event_id = ?",
		"UPDATE audit.pending_events SET event = '{}' WHERE event_id = ?",
		"DELETE FROM audit.pending_events WHERE event_id = ?",
		"INSERT INTO audit.events (event_id) VALUES (?)",
	}
	for _, query := range queries {
		_, err := appPool.ExecContext(ctx, query, eventID[:])
		if !isAccessDenied(err) {
			return logPrivilegeLeak(ctx, appRoleName, query, err)
		}
	}

	return nil
}

func assertReaderIsolation(ctx context.Context, readerLogin LoginSpec) error {
	readerPool, err := tidb.NewPool(ctx, readerLogin.DSN)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.reader_pool_failed", slog.String("err", err.Error()))

		return fmt.Errorf("open TiDB reader verification pool: %w", err)
	}

	defer func() { _ = readerPool.Close() }()

	var pendingCount int
	const countQuery = "SELECT COUNT(created_at) FROM audit.pending_events"
	if err := readerPool.QueryRowContext(ctx, countQuery).Scan(&pendingCount); err != nil {
		slog.ErrorContext(ctx, "tidb.cutover.reader_count_failed", slog.String("err", err.Error()))

		return fmt.Errorf("count pending events with tack_audit_reader: %w", err)
	}

	if pendingCount < 1 {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.reader_count_zero",
			slog.Int("pending_count", pendingCount),
			slog.String("err", errPendingCount.Error()),
		)

		return fmt.Errorf(
			"%w: tack_audit_reader saw %d pending rows, want at least 1",
			errPendingCount,
			pendingCount,
		)
	}

	const selectBody = "SELECT event FROM audit.pending_events"
	if _, err := readerPool.ExecContext(ctx, selectBody); !isAccessDenied(err) {
		return logPrivilegeLeak(ctx, auditReaderRoleName, selectBody, err)
	}

	return nil
}

func logPrivilegeLeak(ctx context.Context, role, query string, err error) error {
	slog.ErrorContext(
		ctx,
		"tidb.cutover.privilege_leak",
		slog.String("role", role),
		slog.String("query", query),
		slog.String("err", errPrivilegeLeak.Error()),
	)

	if err == nil {
		return fmt.Errorf("%w: %s %q succeeded", errPrivilegeLeak, role, query)
	}

	return fmt.Errorf("%w: %s %q: %w", errPrivilegeLeak, role, query, err)
}

func isAccessDenied(err error) bool {
	denied, ok := errors.AsType[*mysql.MySQLError](err)

	return ok &&
		(denied.Number == accessDeniedTableCode || denied.Number == accessDeniedColumnCode)
}
