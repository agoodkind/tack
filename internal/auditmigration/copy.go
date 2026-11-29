package auditmigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/audit"
)

const copyPageSize = 128

// TableCopy reports the source and target row counts for a copied table.
type TableCopy struct {
	Table  string `json:"table"`
	Source int64  `json:"source"`
	Target int64  `json:"target"`
}

// Copy previews or copies a stopped source into a quiescent TiDB database.
// It reads from a consistent source snapshot and commits each target page.
// Retrying verifies existing rows and inserts missing rows. The copy fails on
// a conflict, a changed value, an extra target row, or an undelivered SQL event.
func Copy(ctx context.Context, source *pgxpool.Pool, target *sql.DB, execute bool) ([]TableCopy, error) {
	tx, err := source.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, databaseFailure("open YugabyteDB read-only snapshot", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := requireDrainedSource(ctx, tx); err != nil {
		return nil, err
	}

	if execute {
		lock, err := lockCopy(ctx, target)
		if err != nil {
			return nil, err
		}
		defer func() { _ = lock.Rollback() }()
	}

	var report []TableCopy
	for _, table := range historicalTables() {
		result, err := copyTableRows(ctx, tx, target, table, execute)
		if err != nil {
			return report, err
		}
		report = append(report, result)
	}
	if execute {
		if err := audit.VerifyTiDBChains(ctx, target); err != nil {
			return report, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return report, databaseFailure("close YugabyteDB snapshot", err)
	}
	return report, nil
}

func lockCopy(ctx context.Context, target *sql.DB) (*sql.Tx, error) {
	// The first outbox lock also serializes concurrent import attempts.
	// Other target connections commit the copy pages while this lock is held.
	if limit := target.Stats().MaxOpenConnections; limit == 1 {
		return nil, errors.New("TiDB audit copy requires at least two target connections")
	}
	tx, err := target.BeginTx(ctx, nil)
	if err != nil {
		return nil, databaseFailure("start TiDB copy lock", err)
	}

	var group int16
	if err := tx.QueryRowContext(ctx, "SELECT group_id FROM audit.outbox_groups WHERE group_id = 0 FOR UPDATE").Scan(&group); err != nil {
		_ = tx.Rollback()
		return nil, databaseFailure("lock TiDB audit copy", err)
	}
	return tx, nil
}

func requireDrainedSource(ctx context.Context, source pgx.Tx) error {
	const query = `
		SELECT
			EXISTS (SELECT 1 FROM public.ops_outbox),
			EXISTS (SELECT 1 FROM public.ops_outbox_parts),
			EXISTS (SELECT 1 FROM public.ops_read_state WHERE outcome IS NULL OR published_at IS NULL),
			EXISTS (SELECT 1 FROM audit.event_assemblies),
			EXISTS (SELECT 1 FROM audit.event_assembly_parts)
	`
	var queue, parts, reads, assemblies, assemblyParts bool
	if err := source.QueryRow(ctx, query).Scan(&queue, &parts, &reads, &assemblies, &assemblyParts); err != nil {
		return databaseFailure("check YugabyteDB audit drain", err)
	}
	if queue || parts || reads || assemblies || assemblyParts {
		return errors.New("drain the YugabyteDB audit queue, pending reads, and incomplete event assemblies before copying")
	}
	return nil
}

func copyTableRows(ctx context.Context, source pgx.Tx, target *sql.DB, table copyTable, execute bool) (TableCopy, error) {
	result := TableCopy{Table: table.target, Source: 0, Target: 0}
	if err := source.QueryRow(ctx, "SELECT count(*) FROM "+table.source).Scan(&result.Source); err != nil {
		return result, databaseFailure("count YugabyteDB "+table.source, err)
	}
	if execute {
		if err := copyPages(ctx, source, target, table); err != nil {
			return result, err
		}
	}
	if err := target.QueryRowContext(ctx, "SELECT count(*) FROM "+table.target).Scan(&result.Target); err != nil {
		return result, databaseFailure("count TiDB "+table.target, err)
	}
	if result.Target > result.Source || execute && result.Target != result.Source {
		return result, fmt.Errorf("%s has %d source rows and %d target rows", table.target, result.Source, result.Target)
	}
	return result, nil
}

var safeSQLState = regexp.MustCompile("^[0-9A-Z]{5}$")

// SQL errors can quote token hashes and protected record fields. Report only
// structured error codes and the table or operation where the failure occurred.
func databaseFailure(operation string, err error) error {
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && safeSQLState.MatchString(postgresError.Code) {
		return fmt.Errorf("%s: YugabyteDB rejected the request (SQLSTATE %s)", operation, postgresError.Code)
	}
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) {
		return fmt.Errorf("%s: TiDB rejected the request (server code %d)", operation, mysqlError.Number)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%s: database operation failed (%T)", operation, err)
}
