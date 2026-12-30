package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	coreaudit "goodkind.io/tack/core/audit"
)

var errReaderNotConfigured = errors.New("audit reader not configured")

// ListDeadLetters reads the records with the fewest replay attempts first.
//
// The reader orders ties by receipt time and Kafka position.
//
// Example:
//
//	DeadLetter{Key: DeadLetterKey{Topic: "audit", Partition: 1, Offset: 3}}
func (r *Reader) ListDeadLetters(ctx context.Context, limit int) ([]coreaudit.DeadLetter, error) {
	if !r.configured() {
		return nil, errReaderNotConfigured
	}

	rows, err := r.queryLedger(
		ctx,
		`
		SELECT topic, partition, "offset", received_at, payload, error, attempt_count, last_attempt_at
		  FROM audit.events_dlq
		 ORDER BY attempt_count ASC, received_at ASC, topic ASC, partition ASC, "offset" ASC
		 LIMIT $1
	`,
		sql.Named("", limit),
	)
	if err != nil {
		slog.ErrorContext(ctx, "audit.dlq.list_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("list dead letters: %w", err)
	}
	defer rows.Close()
	out := make([]coreaudit.DeadLetter, 0)

	for rows.Next() {
		var row coreaudit.DeadLetter
		if err := rows.Scan(
			&row.Key.Topic,
			&row.Key.Partition,
			&row.Key.Offset,
			&row.ReceivedAt,
			&row.Payload,
			&row.Error,
			&row.AttemptCount,
			&row.LastAttemptAt,
		); err != nil {
			slog.ErrorContext(ctx, "audit.dlq.scan_failed", slog.String("err", err.Error()))

			return nil, fmt.Errorf("scan dead letter: %w", err)
		}

		out = append(out, row)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(ctx, "audit.dlq.rows_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("read dead letters: %w", err)
	}

	return out, nil
}

// SummarizeDeadLetters groups the dead-letter table by failure text.
//
// Each distinct failure produces one summary.
//
//	[]DeadLetterSummary{}
func (r *Reader) SummarizeDeadLetters(ctx context.Context) ([]coreaudit.DeadLetterSummary, error) {
	if !r.configured() {
		return nil, errReaderNotConfigured
	}

	rows, err := r.queryLedger(
		ctx,
		`
		SELECT error, count(*), min(received_at), max(received_at)
		  FROM audit.events_dlq
		 GROUP BY error
		 ORDER BY count(*) DESC, error ASC
	`,
	)
	if err != nil {
		slog.ErrorContext(ctx, "audit.dlq.summary_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("summarize dead letters: %w", err)
	}
	defer rows.Close()
	out := make([]coreaudit.DeadLetterSummary, 0)

	for rows.Next() {
		var row coreaudit.DeadLetterSummary
		if err := rows.Scan(&row.Error, &row.Count, &row.Oldest, &row.Newest); err != nil {
			slog.ErrorContext(ctx, "audit.dlq.summary_scan_failed", slog.String("err", err.Error()))

			return nil, fmt.Errorf("scan dead-letter summary: %w", err)
		}

		out = append(out, row)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(ctx, "audit.dlq.summary_rows_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("read dead-letter summary: %w", err)
	}

	return out, nil
}
