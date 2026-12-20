package auditmigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	copyPageSize        = 1024
	copyPageWorkers     = 6
	maxPageAttempts     = 3
	progressLogInterval = 100
	firstRetryBackoff   = 100 * time.Millisecond
	secondRetryBackoff  = 250 * time.Millisecond
	copyCursor          = "audit_copy_cursor"
)

func copyPages(ctx context.Context, source pgx.Tx, target *sql.DB, table copyTable) (int64, error) {
	declareQuery := "DECLARE " + copyCursor + " NO SCROLL CURSOR FOR " + table.sourceSelect()
	if _, err := source.Exec(ctx, declareQuery, pgx.QueryExecModeSimpleProtocol); err != nil {
		return 0, databaseFailure("open YugabyteDB cursor for "+table.source, err)
	}

	fetchQuery := "FETCH FORWARD " + strconv.Itoa(copyPageSize) + " FROM " + copyCursor

	pageCtx, cancelPages := context.WithCancel(ctx)
	defer cancelPages()

	pages := make(chan [][]sql.NullString, copyPageWorkers)

	var errOnce sync.Once
	var firstErr error

	recordErr := func(err error) {
		errOnce.Do(func() {
			firstErr = err
			cancelPages()
		})
	}

	var workers sync.WaitGroup

	for range copyPageWorkers {
		workers.Go(func() {
			for page := range pages {
				if pageCtx.Err() != nil {
					return
				}

				if err := writeTargetPageWithRetry(pageCtx, target, table, page); err != nil {
					recordErr(err)

					return
				}
			}
		})
	}

	sourceCount := fetchPagesIntoQueue(ctx, pageCtx, source, table, fetchQuery, pages, recordErr)

	close(pages)
	workers.Wait()

	if firstErr != nil {
		return sourceCount, firstErr
	}

	if err := ctx.Err(); err != nil {
		return sourceCount, databaseFailure("read YugabyteDB "+table.source, err)
	}

	if _, err := source.Exec(
		ctx,
		"CLOSE "+copyCursor,
		pgx.QueryExecModeSimpleProtocol,
	); err != nil {
		return sourceCount, databaseFailure("close YugabyteDB cursor for "+table.source, err)
	}

	return sourceCount, nil
}

func fetchPagesIntoQueue(
	ctx context.Context,
	pageCtx context.Context,
	source pgx.Tx,
	table copyTable,
	fetchQuery string,
	pages chan<- [][]sql.NullString,
	recordErr func(error),
) int64 {
	var sourceCount int64
	var pageCount int64

	for {
		if pageCtx.Err() != nil {
			return sourceCount
		}

		page, err := readSourcePage(pageCtx, source, table, fetchQuery)
		if err != nil {
			recordErr(err)

			return sourceCount
		}

		if len(page) == 0 {
			return sourceCount
		}

		sourceCount += int64(len(page))
		pageCount++

		select {
		case pages <- page:
		case <-pageCtx.Done():
			return sourceCount
		}

		logTableProgress(ctx, table.target, pageCount, sourceCount)
	}
}

func logTableProgress(ctx context.Context, tableName string, pages, rows int64) {
	if pages%progressLogInterval != 0 {
		return
	}

	slog.InfoContext(
		ctx,
		"audit.copy.table_progress",
		slog.String("table", tableName),
		slog.Int64("pages", pages),
		slog.Int64("rows", rows),
	)
}

func readSourcePage(
	ctx context.Context,
	source pgx.Tx,
	table copyTable,
	fetchQuery string,
) ([][]sql.NullString, error) {
	rows, err := source.Query(ctx, fetchQuery, pgx.QueryExecModeSimpleProtocol)
	if err != nil {
		return nil, databaseFailure("read YugabyteDB "+table.source, err)
	}
	defer rows.Close()

	page := make([][]sql.NullString, 0, copyPageSize)

	for rows.Next() {
		values := make([]sql.NullString, len(table.columns))
		if err := scanCopyColumns(rows, "scan YugabyteDB "+table.source, values); err != nil {
			return nil, err
		}

		page = append(page, values)
	}

	if err := rows.Err(); err != nil {
		return nil, databaseFailure("read YugabyteDB "+table.source, err)
	}

	return page, nil
}

func writeTargetPageWithRetry(
	ctx context.Context,
	target *sql.DB,
	table copyTable,
	page [][]sql.NullString,
) error {
	var err error

	for attempt := 1; attempt <= maxPageAttempts; attempt++ {
		err = writeTargetPage(ctx, target, table, page)
		if err == nil || errors.Is(err, errCopyConflict) || ctx.Err() != nil {
			return err
		}

		if attempt == maxPageAttempts {
			return err
		}

		if waitErr := waitPageRetry(ctx, table.target, pageRetryBackoff(attempt)); waitErr != nil {
			return waitErr
		}
	}

	return err
}

func pageRetryBackoff(attempt int) time.Duration {
	if attempt == 1 {
		return firstRetryBackoff
	}

	return secondRetryBackoff
}

func waitPageRetry(ctx context.Context, table string, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return databaseFailure("retry TiDB page for "+table, ctx.Err())
	case <-timer.C:
		return nil
	}
}

func writeTargetPage(
	ctx context.Context,
	target *sql.DB,
	table copyTable,
	page [][]sql.NullString,
) error {
	transaction, err := target.BeginTx(ctx, nil)
	if err != nil {
		return databaseFailure("open TiDB transaction for "+table.target, err)
	}

	defer func() { _ = transaction.Rollback() }()

	targetRows, err := queryTargetRows(ctx, transaction, table, page)
	if err != nil {
		return err
	}

	if len(targetRows) < len(page) {
		arguments := make([]any, 0, len(page)*len(table.columns))
		for _, sourceRow := range page {
			for _, field := range sourceRow {
				arguments = append(arguments, field)
			}
		}

		if _, err := transaction.ExecContext(
			ctx,
			table.targetInsertBatch(len(page)),
			arguments...,
		); err != nil {
			return databaseFailure("copy row into "+table.target, err)
		}

		targetRows, err = queryTargetRows(ctx, transaction, table, page)
		if err != nil {
			return err
		}
	}

	if err := verifyPageRows(ctx, table, page, targetRows); err != nil {
		return err
	}

	if err := transaction.Commit(); err != nil {
		return databaseFailure("commit TiDB page for "+table.target, err)
	}

	return nil
}

func queryTargetRows(
	ctx context.Context,
	transaction *sql.Tx,
	table copyTable,
	page [][]sql.NullString,
) (map[string][]sql.NullString, error) {
	keyArguments := make([]any, 0, len(page)*table.keys)
	for _, sourceRow := range page {
		for _, field := range sourceRow[:table.keys] {
			keyArguments = append(keyArguments, field)
		}
	}

	rows, err := transaction.QueryContext(ctx, table.targetVerifyBatch(len(page)), keyArguments...)
	if err != nil {
		return nil, databaseFailure("verify row in "+table.target, err)
	}

	defer func() { _ = rows.Close() }()

	targetRows := make(map[string][]sql.NullString, len(page))

	for rows.Next() {
		values := make([]sql.NullString, len(table.columns))
		if err := scanCopyColumns(rows, "verify row in "+table.target, values); err != nil {
			return nil, err
		}

		targetRows[rowKey(values[:table.keys])] = values
	}

	if err := rows.Err(); err != nil {
		return nil, databaseFailure("verify row in "+table.target, err)
	}

	return targetRows, nil
}

func verifyPageRows(
	ctx context.Context,
	table copyTable,
	page [][]sql.NullString,
	targetRows map[string][]sql.NullString,
) error {
	for _, sourceRow := range page {
		targetRow, found := targetRows[rowKey(sourceRow[:table.keys])]
		if !found {
			return logCopyFailure(
				ctx,
				fmt.Errorf(
					"%s: %w: matches another row's unique key",
					table.target,
					errCopyConflict,
				),
			)
		}

		if err := compareCopyRow(ctx, table, sourceRow, targetRow); err != nil {
			return err
		}
	}

	return nil
}

func compareCopyRow(
	ctx context.Context,
	table copyTable,
	sourceRow []sql.NullString,
	targetRow []sql.NullString,
) error {
	if slices.Equal(sourceRow, targetRow) {
		return nil
	}

	for index, expected := range sourceRow {
		if index >= len(targetRow) || targetRow[index] != expected {
			return logCopyFailure(
				ctx,
				fmt.Errorf(
					"%s: %w in column %s",
					table.target,
					errCopyConflict,
					table.columns[index].name,
				),
			)
		}
	}

	return nil
}

func rowKey(fields []sql.NullString) string {
	var builder strings.Builder

	for _, field := range fields {
		if !field.Valid {
			builder.WriteString("N;")

			continue
		}

		builder.WriteString("V")
		builder.WriteString(strconv.Itoa(len(field.String)))
		builder.WriteByte(':')
		builder.WriteString(field.String)
		builder.WriteByte(';')
	}

	return builder.String()
}

func scanCopyColumns(row pgx.Row, operation string, values []sql.NullString) error {
	args := make([]any, len(values))
	for index := range values {
		args[index] = &values[index]
	}

	if err := row.Scan(args...); err != nil {
		return databaseFailure(operation, err)
	}

	return nil
}
