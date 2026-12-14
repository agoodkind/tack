package audit

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

var (
	errTiDBRedactorPool = errors.New("TiDB audit redactor requires a SQL pool")
	errTiDBRedactor     = errors.New("TiDB audit redactor operation failed")
	errRedactorMissing  = errors.New("audit redactor not configured")
)

// NewTiDBRedactor opens the historical payload store with a TiDB redactor pool.
//
// Redactor.Close closes the supplied pool after successful initialization.
// Callers must close the pool themselves if the startup ping fails.
//
//	redactor, err := NewTiDBRedactor(ctx, pool)
//	if err != nil {
//		_ = pool.Close()
//		return err
//	}
//	defer redactor.Close()
func NewTiDBRedactor(ctx context.Context, pool *sql.DB) (*Redactor, error) {
	if pool == nil {
		return nil, errTiDBRedactorPool
	}

	if err := pool.PingContext(ctx); err != nil {
		return nil, tiDBRedactionError(err)
	}

	return &Redactor{pool: nil, tidb: pool}, nil
}

func (r *Redactor) configured() bool {
	return r != nil && (r.pool != nil || r.tidb != nil)
}

func (r *Redactor) querySubjectRefs(
	ctx context.Context,
	organizationID uuid.UUID,
	subjectID uuid.UUID,
) (*ledgerRows, error) {
	if r.tidb == nil {
		const query = "SELECT pii_ref FROM audit.pii WHERE org_id = $1 AND subject_id = $2"
		rows, err := r.pool.Query(ctx, query, organizationID, subjectID)
		if err != nil {
			return nil, logAuditStorageFailure(
				ctx,
				fmt.Errorf("query YugabyteDB subject references: %w", err),
			)
		}

		return &ledgerRows{Row: rows, postgres: rows, tidb: nil}, nil
	}

	const query = "SELECT pii_ref FROM audit.pii WHERE org_id = ? AND subject_id = ?"
	rows, err := r.tidb.QueryContext(ctx, query, organizationID[:], subjectID[:])
	if err != nil {
		return nil, tiDBRedactionError(err)
	}

	if err := rows.Err(); err != nil {
		defer func() { _ = rows.Close() }()

		return nil, tiDBRedactionError(err)
	}

	return &ledgerRows{Row: rows, postgres: nil, tidb: rows}, nil
}

func (r *Redactor) tiDBRefBatches(
	ctx context.Context,
	refs []uuid.UUID,
	erase bool,
) (int64, error) {
	const chunkSize = 1000
	transaction, err := r.tidb.BeginTx(ctx, nil)
	if err != nil {
		return 0, tiDBRedactionError(err)
	}

	defer func() { _ = transaction.Rollback() }()

	orderedRefs := uniqueRefs(refs)
	slices.SortFunc(
		orderedRefs,
		func(left, right uuid.UUID) int {
			return bytes.Compare(left[:], right[:])
		},
	)

	var total int64

	for refs := range slices.Chunk(orderedRefs, chunkSize) {
		count, err := runTiDBRefBatch(ctx, transaction, refs, erase)
		if err != nil {
			return 0, tiDBRedactionError(err)
		}

		total += count
	}

	if err := transaction.Commit(); err != nil {
		return 0, tiDBRedactionError(err)
	}

	return total, nil
}

func runTiDBRefBatch(
	ctx context.Context,
	transaction *sql.Tx,
	refs []uuid.UUID,
	erase bool,
) (int64, error) {
	const countPII = "SELECT COUNT(*) FROM audit.pii"
	const erasePII = "UPDATE audit.pii SET payload = NULL, redacted = TRUE, redacted_at = UTC_TIMESTAMP(6)"

	references := make([]any, len(refs))
	for index := range refs {
		references[index] = refs[index][:]
	}

	where := " WHERE redacted = FALSE AND pii_ref IN (" + strings.Repeat("?, ", len(refs)-1) + "?)"
	if !erase {
		var count int64
		if err := transaction.QueryRowContext(ctx, countPII+where, references...).Scan(
			&count,
		); err != nil {
			return 0, logAuditStorageFailure(ctx, fmt.Errorf("count TiDB payloads: %w", err))
		}

		return count, nil
	}

	result, err := transaction.ExecContext(ctx, erasePII+where, references...)
	if err != nil {
		return 0, logAuditStorageFailure(ctx, fmt.Errorf("clear TiDB payloads: %w", err))
	}

	count, err := result.RowsAffected()
	if err != nil {
		return 0, logAuditStorageFailure(ctx, fmt.Errorf("count erased TiDB payloads: %w", err))
	}

	return count, nil
}

func tiDBRedactionError(err error) error {
	if mysqlError, ok := errors.AsType[*mysql.MySQLError](err); ok {
		slog.Error(
			"audit.redactor.tidb_failed",
			slog.Any("err", errTiDBRedactor),
			slog.Int("server_code", int(mysqlError.Number)),
		)

		return fmt.Errorf("%w (server code %d)", errTiDBRedactor, mysqlError.Number)
	}

	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	slog.Error("audit.redactor.tidb_failed", slog.String("err", fmt.Sprintf("%T", err)))

	return fmt.Errorf("%w (%T)", errTiDBRedactor, err)
}
