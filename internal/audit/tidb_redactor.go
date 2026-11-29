package audit

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

// NewTiDBRedactor opens the historical payload store with a TiDB redactor
// pool. On success the redactor owns the pool and releases it in Close.
func NewTiDBRedactor(ctx context.Context, pool *sql.DB) (*Redactor, error) {
	if pool == nil {
		return nil, errors.New("TiDB audit redactor requires a SQL pool")
	}
	if err := pool.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("connect TiDB audit redactor: %w", tiDBRedactionError(err))
	}
	return &Redactor{pool: nil, tidb: pool}, nil
}

func (r *Redactor) configured() bool {
	return r != nil && (r.pool != nil || r.tidb != nil)
}

func (r *Redactor) querySubjectRefs(ctx context.Context, organizationID, subjectID uuid.UUID) (ledgerRows, error) {
	const query = "SELECT pii_ref FROM audit.pii WHERE org_id = $1 AND subject_id = $2"
	if r.tidb == nil {
		return r.pool.Query(ctx, query, organizationID, subjectID)
	}

	bound, args := bindTiDBLedgerQuery(query, []any{organizationID, subjectID})
	rows, err := r.tidb.QueryContext(ctx, bound, args...)
	if err != nil {
		return nil, tiDBRedactionError(err)
	}
	return tiDBReaderRows{Rows: rows}, nil
}

func (r *Redactor) countTiDBPII(ctx context.Context, refs []uuid.UUID) (int64, error) {
	const query = "SELECT COUNT(*) FROM audit.pii WHERE redacted = FALSE AND pii_ref IN ("
	return r.tiDBRefBatches(ctx, refs, query, func(tx *sql.Tx, statement string, args []any) (int64, error) {
		var count int64
		err := tx.QueryRowContext(ctx, statement, args...).Scan(&count)
		return count, err
	})
}

func (r *Redactor) redactTiDBPII(ctx context.Context, refs []uuid.UUID) (int64, error) {
	const query = "UPDATE audit.pii SET payload = NULL, redacted = TRUE, redacted_at = UTC_TIMESTAMP(6) WHERE redacted = FALSE AND pii_ref IN ("
	return r.tiDBRefBatches(ctx, refs, query, func(tx *sql.Tx, statement string, args []any) (int64, error) {
		result, err := tx.ExecContext(ctx, statement, args...)
		if err != nil {
			return 0, err
		}
		return result.RowsAffected()
	})
}

func (r *Redactor) tiDBRefBatches(
	ctx context.Context,
	refs []uuid.UUID,
	query string,
	run func(*sql.Tx, string, []any) (int64, error),
) (int64, error) {
	const chunkSize = 1000
	tx, err := r.tidb.BeginTx(ctx, nil)
	if err != nil {
		return 0, tiDBRedactionError(err)
	}
	defer func() { _ = tx.Rollback() }()

	orderedRefs := uniqueRefs(refs)
	slices.SortFunc(orderedRefs, func(left, right uuid.UUID) int {
		return bytes.Compare(left[:], right[:])
	})
	var total int64
	for refs := range slices.Chunk(orderedRefs, chunkSize) {
		args := make([]any, len(refs))
		for index := range refs {
			args[index] = refs[index][:]
		}
		statement := query + strings.Repeat("?, ", len(refs)-1) + "?)"
		count, err := run(tx, statement, args)
		if err != nil {
			return 0, tiDBRedactionError(err)
		}
		total += count
	}

	if err := tx.Commit(); err != nil {
		return 0, tiDBRedactionError(err)
	}
	return total, nil
}

func tiDBRedactionError(err error) error {
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) {
		return fmt.Errorf("TiDB audit redactor failed (server code %d)", mysqlError.Number)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("TiDB audit redactor operation failed (%T)", err)
}
