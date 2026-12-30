// Package audit implements the TiDB ledger and Kafka transport.
package audit

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

//go:embed read_sql/*.sql
var readStatements embed.FS

// readStatement returns the embedded SQL statement identified by name.
func readStatement(name string) string {
	statement, err := readStatements.ReadFile("read_sql/" + name + ".sql")
	if err != nil {
		slog.Error(
			"audit.read_lifecycle.statement_missing",
			slog.String("name", name),
			slog.String("err", err.Error()),
		)

		return ""
	}

	return string(statement)
}

// Reader queries audit.events using read-only grants that prohibit
// data changes.
type Reader struct {
	tidb *sql.DB
}

// Close releases the ledger reader's connection pool.
//
// Command cleanup can call Close after successful or incomplete initialization.
//
//   - After NewTiDBReader succeeds, Close closes the supplied SQL pool.
//   - If initialization leaves the reader nil, Close returns without a panic.
func (r *Reader) Close() {
	if r != nil && r.tidb != nil {
		_ = r.tidb.Close()
	}
}

// checkQueryFilter checks reader configuration and shared filter validation
// for Query and StreamQuery.
func (r *Reader) checkQueryFilter(f coreaudit.QueryFilter) error {
	if !r.configured() {
		return errReaderMissing
	}

	if err := f.Validate(); err != nil {
		slog.Error("audit.query.invalid", slog.String("err", err.Error()))

		return fmt.Errorf("validate ledger filter: %w", err)
	}

	return nil
}

// Query collects matching events in descending time order for a page. The
// caller must cap the limit; whole-range reads must use StreamQuery instead.
func (r *Reader) Query(ctx context.Context, f coreaudit.QueryFilter) ([]coreaudit.Row, error) {
	ctx, span := telemetry.StartSpan(
		ctx,
		"audit.query",
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(
			attribute.String("org.id", f.OrgID.String()),
			attribute.Int("audit.limit", f.Limit),
		),
	)
	defer span.End()
	ctx = telemetry.WithTraceLogger(ctx, slog.String("org_id", f.OrgID.String()))
	if err := r.checkQueryFilter(f); err != nil {
		return nil, err
	}

	if f.Limit <= 0 {
		f.Limit = coreaudit.DefaultQueryPageLimit
	}

	q, args := buildAuditQuery(f)

	rows, err := r.queryLedger(ctx, q, args...)
	if err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("audit query: %w", err))
	}
	defer rows.Close()
	var out []coreaudit.Row

	for rows.Next() {
		row, err := readAuditRow(rows.Rows)
		if err != nil {
			return nil, err
		}

		out = append(out, row)
	}

	if err := rows.Err(); err != nil {
		return out, logAuditStorageFailure(ctx, fmt.Errorf("read audit query rows: %w", err))
	}

	return out, nil
}

// GetByID reads an event without org filtering. The caller must authorize
// access to its org before returning the row to a user.
func (r *Reader) GetByID(ctx context.Context, eventID uuid.UUID) (*coreaudit.Row, error) {
	ctx, span := telemetry.StartSpan(
		ctx,
		"audit.get_by_id",
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.String("audit.event_id", eventID.String())),
	)
	defer span.End()
	ctx = telemetry.WithTraceLogger(ctx, slog.String("event_id", eventID.String()))
	if !r.configured() {
		return nil, errReaderMissing
	}

	rows, err := r.queryLedger(
		ctx,
		`
		SELECT org_id, event_time, event_id, seq, shard,
		       actor_id, actor_kind, action, outcome, entity_kind, entity_id,
		       context, delta, error, extra, pii_ref, prev_hash, row_hash, hash_version,
		       idempotency_key
		FROM audit.events
		WHERE event_id = $1
		LIMIT 1
	`,
		sql.Named("", eventID),
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.get_query_failed",
			slog.String("event_id", eventID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("audit get %s: %w", eventID, err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.get_rows_failed",
				slog.String("event_id", eventID.String()),
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("audit get %s: %w", eventID, err)
		}

		return nil, sql.ErrNoRows
	}

	row, err := readAuditRow(rows.Rows)
	if err != nil {
		return nil, err
	}

	return &row, nil
}

// outcomeFromColumn reports historical SQL NULL as unrecorded, not success.
func outcomeFromColumn(stored *string) coreaudit.Outcome {
	if stored == nil {
		return coreaudit.OutcomeUnrecorded
	}

	return coreaudit.Outcome(*stored)
}
