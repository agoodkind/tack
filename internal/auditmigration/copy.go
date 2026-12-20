package auditmigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/audit"
)

var (
	errCopyConnections   = errors.New("TiDB audit copy requires at least two target connections")
	errCopySourcePending = errors.New("drain YugabyteDB audit work before copying")
	errCopyCounts        = errors.New("source and target row counts differ")
)

// TableCopy reports the source and target row counts for a copied table.
type TableCopy struct {
	Table  string `json:"table"`
	Source int64  `json:"source"`
	Target int64  `json:"target"`
}

// Copy previews or copies YugabyteDB accounts and audit history into TiDB.
//
// Callers must stop source and target writers before calling Copy. Copy reads
// each table from a read-only source snapshot and commits one target page at a
// time.
//
//   - With execute=false and 200 source rows versus 128 target rows, Copy
//     reports both counts without inserting the remaining rows.
//   - With execute=true, Copy verifies the existing 128 rows and inserts the
//     remaining 72 rows. It rejects an existing row that differs from
//     the source.
func Copy(
	ctx context.Context,
	source *pgxpool.Pool,
	target *sql.DB,
	execute bool,
) ([]TableCopy, error) {
	if err := requireDrainedSource(ctx, source); err != nil {
		return nil, err
	}

	if execute {
		lock, err := lockCopy(ctx, target)
		if err != nil {
			return nil, err
		}

		defer func() { _ = lock.Rollback() }()
	}

	tables := historicalTables()
	report := make([]TableCopy, 0, len(tables))

	for _, table := range tables {
		result, err := copyTableRows(ctx, source, target, table, execute)
		if err != nil {
			return report, err
		}

		report = append(report, result)
	}

	if err := requireDrainedSource(ctx, source); err != nil {
		return report, err
	}

	if execute {
		if err := audit.VerifyTiDBChains(ctx, target); err != nil {
			return report, logCopyFailure(ctx, fmt.Errorf("verify the copied TiDB ledger: %w", err))
		}
	}

	return report, nil
}

func sourceSnapshotOptions() pgx.TxOptions {
	return pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
}

func lockCopy(ctx context.Context, target *sql.DB) (*sql.Tx, error) {
	// The first outbox lock also serializes concurrent import attempts.
	// Other target connections commit the copy pages while this lock is held.
	if limit := target.Stats().MaxOpenConnections; limit == 1 {
		return nil, errCopyConnections
	}

	transaction, err := target.BeginTx(ctx, nil)
	if err != nil {
		return nil, databaseFailure("start TiDB copy lock", err)
	}

	var group int16
	if err := transaction.QueryRowContext(
		ctx,
		"SELECT group_id FROM audit.outbox_groups WHERE group_id = 0 FOR UPDATE",
	).Scan(
		&group,
	); err != nil {
		_ = transaction.Rollback()

		return nil, databaseFailure("lock TiDB audit copy", err)
	}

	return transaction, nil
}

func requireDrainedSource(ctx context.Context, source *pgxpool.Pool) error {
	const query = `
		SELECT
			EXISTS (SELECT 1 FROM public.ops_outbox)
			OR EXISTS (SELECT 1 FROM public.ops_outbox_parts)
			OR EXISTS (SELECT 1 FROM public.ops_read_state WHERE outcome IS NULL OR published_at IS NULL)
			OR EXISTS (SELECT 1 FROM audit.event_assemblies)
			OR EXISTS (SELECT 1 FROM audit.event_assembly_parts)
	`
	transaction, err := source.BeginTx(ctx, sourceSnapshotOptions())
	if err != nil {
		return databaseFailure("open YugabyteDB read-only snapshot", err)
	}

	defer func() { _ = transaction.Rollback(ctx) }()

	var pending bool
	if err := transaction.QueryRow(ctx, query).Scan(&pending); err != nil {
		return databaseFailure("check YugabyteDB audit drain", err)
	}

	if pending {
		return errCopySourcePending
	}

	if err := transaction.Commit(ctx); err != nil {
		return databaseFailure("close YugabyteDB snapshot", err)
	}

	return nil
}

func copyTableRows(
	ctx context.Context,
	source *pgxpool.Pool,
	target *sql.DB,
	table copyTable,
	execute bool,
) (TableCopy, error) {
	result := TableCopy{Table: table.target, Source: 0, Target: 0}
	sourceCount, err := readSourceTable(ctx, source, target, table, execute)
	if err != nil {
		return result, err
	}

	result.Source = sourceCount
	if err := target.QueryRowContext(ctx, "SELECT count(*) FROM "+table.target).Scan(
		&result.Target,
	); err != nil {
		return result, databaseFailure("count TiDB "+table.target, err)
	}

	if result.Target > result.Source || execute && result.Target != result.Source {
		return result, logCopyFailure(
			ctx,
			fmt.Errorf(
				"%w: %s has %d source rows and %d target rows",
				errCopyCounts,
				table.target,
				result.Source,
				result.Target,
			),
		)
	}

	return result, nil
}

func readSourceTable(
	ctx context.Context,
	source *pgxpool.Pool,
	target *sql.DB,
	table copyTable,
	execute bool,
) (int64, error) {
	transaction, err := source.BeginTx(ctx, sourceSnapshotOptions())
	if err != nil {
		return 0, databaseFailure("open YugabyteDB read-only snapshot", err)
	}

	defer func() { _ = transaction.Rollback(ctx) }()

	var sourceCount int64
	if execute {
		sourceCount, err = copyPages(ctx, transaction, target, table)
		if err != nil {
			return 0, err
		}
	} else if err := transaction.QueryRow(ctx, "SELECT count(*) FROM "+table.source).Scan(
		&sourceCount,
	); err != nil {
		return 0, databaseFailure("count YugabyteDB "+table.source, err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return sourceCount, databaseFailure("close YugabyteDB snapshot", err)
	}

	return sourceCount, nil
}
