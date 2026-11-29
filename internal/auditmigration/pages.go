package auditmigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
)

const duplicateKey uint16 = 1062

func copyPages(ctx context.Context, source pgx.Tx, target *sql.DB, table copyTable) error {
	var cursor []sql.NullString
	insert := table.targetInsert()
	verify := table.targetVerify()

	for {
		page, err := readSourcePage(ctx, source, table, cursor)
		if err != nil {
			return err
		}

		if len(page) == 0 {
			return nil
		}

		if err := writeTargetPage(ctx, target, table, insert, verify, page); err != nil {
			return err
		}

		if len(page) < copyPageSize {
			return nil
		}

		cursor = page[len(page)-1][:table.keys]
	}
}

func readSourcePage(
	ctx context.Context,
	source pgx.Tx,
	table copyTable,
	cursor []sql.NullString,
) ([][]sql.NullString, error) {
	cursorArgs := make([]any, len(cursor))
	for index, field := range cursor {
		cursorArgs[index] = field.String
	}

	rows, err := source.Query(ctx, table.sourcePage(len(cursor) > 0), cursorArgs...)
	if err != nil {
		return nil, databaseFailure("read YugabyteDB "+table.source, err)
	}
	defer rows.Close()

	page := make([][]sql.NullString, 0, copyPageSize)

	for rows.Next() {
		values := make([]sql.NullString, len(table.columns))
		if err := scanCopyColumns(rows, values); err != nil {
			return nil, databaseFailure("scan YugabyteDB "+table.source, err)
		}

		page = append(page, values)
	}

	if err := rows.Err(); err != nil {
		return nil, databaseFailure("read YugabyteDB "+table.source, err)
	}

	return page, nil
}

func writeTargetPage(
	ctx context.Context,
	target *sql.DB,
	table copyTable,
	insert string,
	verify string,
	page [][]sql.NullString,
) error {
	transaction, err := target.BeginTx(ctx, nil)
	if err != nil {
		return databaseFailure("open TiDB transaction for "+table.target, err)
	}

	defer func() { _ = transaction.Rollback() }()

	arguments := make([]any, len(table.columns))

	for _, sourceRow := range page {
		for index, field := range sourceRow {
			arguments[index] = field
		}

		_, err := transaction.ExecContext(ctx, insert, arguments...)
		mysqlError, databaseRejected := errors.AsType[*mysql.MySQLError](err)
		if err != nil && (!databaseRejected || mysqlError.Number != duplicateKey) {
			return databaseFailure("copy row into "+table.target, err)
		}

		if err := verifyTargetRow(ctx, transaction, table, verify, sourceRow); err != nil {
			return err
		}
	}

	if err := transaction.Commit(); err != nil {
		return databaseFailure("commit TiDB page for "+table.target, err)
	}

	return nil
}

func verifyTargetRow(
	ctx context.Context,
	transaction *sql.Tx,
	table copyTable,
	verify string,
	sourceRow []sql.NullString,
) error {
	targetRow := make([]sql.NullString, len(sourceRow))

	keyArguments := make([]any, table.keys)
	for index, field := range sourceRow[:table.keys] {
		keyArguments[index] = field
	}

	row := transaction.QueryRowContext(ctx, verify, keyArguments...)
	err := scanCopyColumns(row, targetRow)
	if errors.Is(err, sql.ErrNoRows) {
		return logCopyFailure(
			ctx,
			fmt.Errorf("%s: %w: matches another row's unique key", table.target, errCopyConflict),
		)
	}

	if err != nil {
		return databaseFailure("verify row in "+table.target, err)
	}

	if !slices.Equal(sourceRow, targetRow) {
		for index, actual := range targetRow {
			if actual != sourceRow[index] {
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
	}

	return nil
}

func scanCopyColumns(row pgx.Row, values []sql.NullString) error {
	args := make([]any, len(values))
	for index := range values {
		args[index] = &values[index]
	}

	if err := row.Scan(args...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return sql.ErrNoRows
		}

		return databaseFailure("scan audit migration columns", err)
	}

	return nil
}
