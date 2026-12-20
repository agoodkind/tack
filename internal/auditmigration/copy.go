package auditmigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/audit"
)

const copyTableWorkers = 3

var (
	errCopyConnections   = errors.New("TiDB audit copy requires at least two target connections")
	errCopySourcePending = errors.New("drain YugabyteDB audit work before copying")
	errCopyCounts        = errors.New("source and target row counts differ")
)

type sourcePool interface {
	BeginTx(ctx context.Context, txOptions pgx.TxOptions) (pgx.Tx, error)
}

type tableCopyJob struct {
	index int
	table copyTable
}

// TableCopy reports the source and target row counts for a copied table.
type TableCopy struct {
	Table  string `json:"table"`
	Source int64  `json:"source"`
	Target int64  `json:"target"`
}

// Copy previews or copies YugabyteDB accounts and audit history into TiDB.
//
// Callers must stop source and target writers before calling Copy. Copy reads
// each table from a read-only source snapshot and commits target pages
// concurrently.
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
	return copyLedger(ctx, source, target, execute)
}

func copyLedger(
	ctx context.Context,
	source sourcePool,
	target *sql.DB,
	execute bool,
) ([]TableCopy, error) {
	if err := requireDrainedSource(ctx, source); err != nil {
		return nil, err
	}

	var checkpoints map[string]tableCheckpoint

	if execute {
		lock, err := lockCopy(ctx, target)
		if err != nil {
			return nil, err
		}

		defer func() { _ = lock.Rollback() }()

		if err := ensureCheckpointTable(ctx, target); err != nil {
			return nil, err
		}

		checkpoints, err = loadCheckpoints(ctx, target)
		if err != nil {
			return nil, err
		}
	}

	tables := historicalTables()
	report := make([]TableCopy, len(tables))

	firstResult, err := copyTableRows(ctx, source, target, tables[0], execute, checkpoints)
	report[0] = firstResult
	if err != nil {
		return report, err
	}

	if err := copyRemainingTables(
		ctx,
		source,
		target,
		tables,
		report,
		execute,
		checkpoints,
	); err != nil {
		return report, err
	}

	if err := requireDrainedSource(ctx, source); err != nil {
		return report, err
	}

	if execute {
		if err := audit.VerifyTiDBChains(ctx, target); err != nil {
			return report, logCopyFailure(ctx, fmt.Errorf("verify the copied TiDB ledger: %w", err))
		}

		if err := clearCheckpointTable(ctx, target); err != nil {
			return report, err
		}
	}

	return report, nil
}

func copyRemainingTables(
	ctx context.Context,
	source sourcePool,
	target *sql.DB,
	tables []copyTable,
	report []TableCopy,
	execute bool,
	checkpoints map[string]tableCheckpoint,
) error {
	if len(tables) <= 1 {
		return nil
	}

	tableCtx, cancelTables := context.WithCancel(ctx)
	defer cancelTables()

	jobs := make(chan tableCopyJob, len(tables)-1)
	for index := 1; index < len(tables); index++ {
		jobs <- tableCopyJob{index: index, table: tables[index]}
	}

	close(jobs)

	workerCount := min(copyTableWorkers, len(tables)-1)

	var errOnce sync.Once
	var firstErr error
	var workers sync.WaitGroup

	for range workerCount {
		workers.Go(func() {
			for job := range jobs {
				if tableCtx.Err() != nil {
					return
				}

				result, err := copyTableRows(
					tableCtx,
					source,
					target,
					job.table,
					execute,
					checkpoints,
				)
				report[job.index] = result
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancelTables()
					})

					return
				}
			}
		})
	}

	workers.Wait()

	if firstErr != nil {
		return firstErr
	}

	if err := ctx.Err(); err != nil {
		return databaseFailure("copy TiDB ledger tables", err)
	}

	return nil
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

func requireDrainedSource(ctx context.Context, source sourcePool) error {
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
	source sourcePool,
	target *sql.DB,
	table copyTable,
	execute bool,
	checkpoints map[string]tableCheckpoint,
) (TableCopy, error) {
	resumed, ok, err := tryResumeTable(ctx, source, target, table, execute, checkpoints)
	if err != nil {
		return resumed, err
	}

	if ok {
		return resumed, nil
	}

	result := TableCopy{Table: table.target, Source: 0, Target: 0}

	sourceCount, err := readSourceTable(ctx, source, target, table, execute)
	if err != nil {
		return result, err
	}

	result.Source = sourceCount

	targetCount, err := countTargetTable(ctx, target, table)
	if err != nil {
		return result, err
	}

	result.Target = targetCount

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

	if execute {
		if err := saveCheckpoint(
			ctx,
			target,
			table.target,
			result.Source,
			result.Target,
		); err != nil {
			return result, err
		}

		slog.InfoContext(
			ctx,
			"audit.copy.table_completed",
			slog.String("table", table.target),
			slog.Int64("rows", result.Target),
		)
	}

	return result, nil
}

func countSourceTable(ctx context.Context, source sourcePool, table copyTable) (int64, error) {
	transaction, err := source.BeginTx(ctx, sourceSnapshotOptions())
	if err != nil {
		return 0, databaseFailure("open YugabyteDB read-only snapshot", err)
	}

	defer func() { _ = transaction.Rollback(ctx) }()

	var sourceCount int64
	if err := transaction.QueryRow(ctx, "SELECT count(*) FROM "+table.source).Scan(
		&sourceCount,
	); err != nil {
		return 0, databaseFailure("count YugabyteDB "+table.source, err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return sourceCount, databaseFailure("close YugabyteDB snapshot", err)
	}

	return sourceCount, nil
}

func countTargetTable(ctx context.Context, target *sql.DB, table copyTable) (int64, error) {
	var targetCount int64
	if err := target.QueryRowContext(ctx, "SELECT count(*) FROM "+table.target).Scan(
		&targetCount,
	); err != nil {
		return 0, databaseFailure("count TiDB "+table.target, err)
	}

	return targetCount, nil
}

func readSourceTable(
	ctx context.Context,
	source sourcePool,
	target *sql.DB,
	table copyTable,
	execute bool,
) (int64, error) {
	if !execute {
		return countSourceTable(ctx, source, table)
	}

	transaction, err := source.BeginTx(ctx, sourceSnapshotOptions())
	if err != nil {
		return 0, databaseFailure("open YugabyteDB read-only snapshot", err)
	}

	defer func() { _ = transaction.Rollback(ctx) }()

	sourceCount, err := copyPages(ctx, transaction, target, table)
	if err != nil {
		return 0, err
	}

	if err := transaction.Commit(ctx); err != nil {
		return sourceCount, databaseFailure("close YugabyteDB snapshot", err)
	}

	return sourceCount, nil
}
