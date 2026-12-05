package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

type tiDBPendingEvent struct {
	event   Event
	payload []byte
}

var errTiDBPendingIdentity = errors.New("TiDB pending event ID differs from its payload ID")

func (o *tiDBRelayOutbox) claim(
	ctx context.Context,
	start int16,
	limit int,
	publish func(context.Context, tiDBPendingEvent) error,
) (int, int16, error) {
	group, err := nextTiDBPendingGroup(ctx, o.pool, start)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, start, nil
	}

	if err != nil {
		return 0, start, err
	}

	next := (group + 1) % TiDBOutboxGroupCount
	transaction, err := o.pool.BeginTx(ctx, nil)
	if err != nil {
		return 0, next, logAuditStorageFailure(
			ctx,
			fmt.Errorf("begin TiDB relay group %d: %w", group, err),
		)
	}

	defer func() { _ = transaction.Rollback() }()

	var locked int16
	if err := transaction.QueryRowContext(
		ctx,
		"SELECT group_id FROM audit.outbox_groups WHERE group_id = ? FOR UPDATE",
		group,
	).Scan(
		&locked,
	); err != nil {
		return 0, next, logAuditStorageFailure(
			ctx,
			fmt.Errorf("lock TiDB relay group %d: %w", group, err),
		)
	}

	rows, err := readTiDBPendingEvents(ctx, transaction, locked, limit)
	if err != nil {
		return 0, next, err
	}

	published := 0
	var publishError error

	for _, row := range rows {
		publishError = publish(ctx, row)
		if publishError != nil {
			break
		}

		if _, err := transaction.ExecContext(
			ctx,
			"DELETE FROM audit.pending_events WHERE group_id = ? AND event_id = ?",
			locked,
			row.event.EventID[:],
		); err != nil {
			return 0, next, logAuditStorageFailure(
				ctx,
				fmt.Errorf("delete published TiDB audit event %s: %w", row.event.EventID, err),
			)
		}

		published++
	}

	if err := transaction.Commit(); err != nil {
		return 0, next, logAuditStorageFailure(
			ctx,
			fmt.Errorf("commit TiDB relay group %d: %w", group, err),
		)
	}

	return published, next, publishError
}

func nextTiDBPendingGroup(ctx context.Context, pool *sql.DB, start int16) (int16, error) {
	var group int16
	err := pool.QueryRowContext(
		ctx,
		`
		SELECT group_id FROM audit.pending_events WHERE group_id >= ? ORDER BY group_id LIMIT 1
	`,
		start,
	).Scan(
		&group,
	)
	if errors.Is(err, sql.ErrNoRows) && start != 0 {
		err = pool.QueryRowContext(
			ctx,
			`
			SELECT group_id FROM audit.pending_events WHERE group_id < ? ORDER BY group_id LIMIT 1
		`,
			start,
		).Scan(
			&group,
		)
	}

	if errors.Is(err, sql.ErrNoRows) {
		return 0, sql.ErrNoRows
	}

	if err != nil {
		return 0, logAuditStorageFailure(ctx, fmt.Errorf("find pending TiDB relay group: %w", err))
	}

	return group, nil
}

func readTiDBPendingEvents(
	ctx context.Context,
	transaction *sql.Tx,
	group int16,
	limit int,
) ([]tiDBPendingEvent, error) {
	rows, err := transaction.QueryContext(
		ctx,
		`
		SELECT event_id, event FROM audit.pending_events WHERE group_id = ?
		 ORDER BY created_at, event_id LIMIT ? FOR UPDATE
	`,
		group,
		limit,
	)
	if err != nil {
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("query pending TiDB audit events in group %d: %w", group, err),
		)
	}

	defer func() { _ = rows.Close() }()

	events := make([]tiDBPendingEvent, 0, limit)

	for rows.Next() {
		var row tiDBPendingEvent
		var eventID uuid.UUID
		if err := rows.Scan(&eventID, &row.payload); err != nil {
			return nil, logAuditStorageFailure(
				ctx,
				fmt.Errorf("scan pending TiDB audit event in group %d: %w", group, err),
			)
		}

		if err := json.Unmarshal(row.payload, &row.event); err != nil {
			return nil, logAuditStorageFailure(
				ctx,
				fmt.Errorf("decode pending TiDB audit event %s: %w", eventID, err),
			)
		}

		if row.event.EventID != eventID {
			return nil, logAuditStorageFailure(
				ctx,
				fmt.Errorf("%w: event %s", errTiDBPendingIdentity, eventID),
			)
		}

		events = append(events, row)
	}

	if err := rows.Err(); err != nil {
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("iterate pending TiDB audit events in group %d: %w", group, err),
		)
	}

	return events, nil
}
