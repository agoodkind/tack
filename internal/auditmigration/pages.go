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
	var cursor []any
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
		cursor = rowArguments(page[len(page)-1][:table.keys])
	}
}

func readSourcePage(ctx context.Context, source pgx.Tx, table copyTable, cursor []any) ([][]sql.NullString, error) {
	rows, err := source.Query(ctx, table.sourcePage(len(cursor) > 0), cursor...)
	if err != nil {
		return nil, databaseFailure("read YugabyteDB "+table.source, err)
	}
	defer rows.Close()

	page := make([][]sql.NullString, 0, copyPageSize)
	for rows.Next() {
		values := make([]sql.NullString, len(table.columns))
		if err := rows.Scan(scanArguments(values)...); err != nil {
			return nil, databaseFailure("scan YugabyteDB "+table.source, err)
		}
		page = append(page, values)
	}
	if err := rows.Err(); err != nil {
		return nil, databaseFailure("read YugabyteDB "+table.source, err)
	}
	return page, nil
}

func writeTargetPage(ctx context.Context, target *sql.DB, table copyTable, insert, verify string, page [][]sql.NullString) error {
	tx, err := target.BeginTx(ctx, nil)
	if err != nil {
		return databaseFailure("open TiDB transaction for "+table.target, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, sourceRow := range page {
		_, err := tx.ExecContext(ctx, insert, rowArguments(sourceRow)...)
		var mysqlError *mysql.MySQLError
		if err != nil && (!errors.As(err, &mysqlError) || mysqlError.Number != duplicateKey) {
			return databaseFailure("copy row into "+table.target, err)
		}
		if err := verifyTargetRow(ctx, tx, table, verify, sourceRow); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return databaseFailure("commit TiDB page for "+table.target, err)
	}
	return nil
}

func verifyTargetRow(ctx context.Context, tx *sql.Tx, table copyTable, verify string, sourceRow []sql.NullString) error {
	targetRow := make([]sql.NullString, len(sourceRow))
	err := tx.QueryRowContext(ctx, verify, rowArguments(sourceRow[:table.keys])...).Scan(scanArguments(targetRow)...)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s has a unique key conflict with a different row", table.target)
	}
	if err != nil {
		return databaseFailure("verify row in "+table.target, err)
	}
	if !slices.Equal(sourceRow, targetRow) {
		for index, actual := range targetRow {
			if actual != sourceRow[index] {
				return fmt.Errorf("%s row differs from the source in column %s", table.target, table.columns[index].name)
			}
		}
	}
	return nil
}

func scanArguments(values []sql.NullString) []any {
	args := make([]any, len(values))
	for index := range values {
		args[index] = &values[index]
	}
	return args
}

func rowArguments(values []sql.NullString) []any {
	args := make([]any, len(values))
	for index, field := range values {
		if field.Valid {
			args[index] = field.String
		}
	}
	return args
}
