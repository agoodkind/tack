package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
)

type tiDBRelayOutbox struct {
	pool *sql.DB
}

// NewTiDBRelay creates a relay using a TiDB publisher pool and the configured
// FoundationDB outbox. The caller retains ownership of the TiDB pool.
func NewTiDBRelay(ctx context.Context, cfg RelayConfig, pool *sql.DB) (*Relay, error) {
	if err := pool.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("connect TiDB audit publisher: %w", err)
	}
	if _, ok := cfg.Recorder.(messageProducer); !ok {
		return nil, errRelayMessageProducer
	}
	return newRelay(cfg, &tiDBRelayOutbox{pool: pool})
}

func (r *Relay) tiDBLoop(ctx context.Context) {
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	for {
		start := int16(rand.IntN(TiDBOutboxGroupCount))
		_, err := r.tidb.claim(ctx, start, r.batchSize, r.produceTiDBEvent)
		if err != nil && !errors.Is(err, errRelayStopped) && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "audit.relay.tidb_claim_failed", slog.Any("err", err))
		}

		select {
		case <-ctx.Done():
			return
		case <-r.stop:
			return
		case <-ticker.C:
		}
	}
}

func (r *Relay) produceTiDBEvent(ctx context.Context, row tiDBPendingEvent) error {
	if err := r.produceMessage(ctx, kafkaPartitionKey(row.event), row.payload); err != nil {
		return fmt.Errorf("produce TiDB audit event %s: %w", row.event.EventID, err)
	}
	if r.stopAfterProduce(ctx, row.event.EventID) {
		return errRelayStopped
	}
	return nil
}

type tiDBPendingEvent struct {
	event   Event
	payload []byte
}

func (o *tiDBRelayOutbox) claim(
	ctx context.Context,
	start int16,
	limit int,
	publish func(context.Context, tiDBPendingEvent) error,
) (int, error) {
	group, err := nextTiDBPendingGroup(ctx, o.pool, start)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	tx, err := o.pool.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin TiDB relay group %d: %w", group, err)
	}
	defer func() { _ = tx.Rollback() }()

	var locked int16
	if err := tx.QueryRowContext(ctx,
		"SELECT group_id FROM audit.outbox_groups WHERE group_id = ? FOR UPDATE", group,
	).Scan(&locked); err != nil {
		return 0, fmt.Errorf("lock TiDB relay group %d: %w", group, err)
	}
	rows, err := readTiDBPendingEvents(ctx, tx, locked, limit)
	if err != nil {
		return 0, err
	}

	published := 0
	var publishError error
	for _, row := range rows {
		publishError = publish(ctx, row)
		if publishError != nil {
			break
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM audit.pending_events WHERE group_id = ? AND event_id = ?",
			locked, row.event.EventID[:],
		); err != nil {
			return 0, fmt.Errorf("delete published TiDB audit event %s: %w", row.event.EventID, err)
		}
		published++
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit TiDB relay group %d: %w", group, err)
	}
	return published, publishError
}

func nextTiDBPendingGroup(ctx context.Context, pool *sql.DB, start int16) (int16, error) {
	var group int16
	err := pool.QueryRowContext(ctx, `
		SELECT group_id FROM audit.pending_events WHERE group_id >= ? ORDER BY group_id LIMIT 1
	`, start).Scan(&group)
	if errors.Is(err, sql.ErrNoRows) && start != 0 {
		err = pool.QueryRowContext(ctx, `
			SELECT group_id FROM audit.pending_events WHERE group_id < ? ORDER BY group_id LIMIT 1
		`, start).Scan(&group)
	}
	if err != nil {
		return 0, fmt.Errorf("find pending TiDB relay group: %w", err)
	}
	return group, nil
}

func readTiDBPendingEvents(ctx context.Context, tx *sql.Tx, group int16, limit int) ([]tiDBPendingEvent, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT event_id, event FROM audit.pending_events WHERE group_id = ?
		 ORDER BY created_at, event_id LIMIT ? FOR UPDATE
	`, group, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending TiDB audit events in group %d: %w", group, err)
	}
	defer func() { _ = rows.Close() }()

	events := make([]tiDBPendingEvent, 0, limit)
	for rows.Next() {
		var row tiDBPendingEvent
		var eventID uuid.UUID
		if err := rows.Scan(&eventID, &row.payload); err != nil {
			return nil, fmt.Errorf("scan pending TiDB audit event in group %d: %w", group, err)
		}
		if err := json.Unmarshal(row.payload, &row.event); err != nil {
			return nil, fmt.Errorf("decode pending TiDB audit event %s: %w", eventID, err)
		}
		if row.event.EventID != eventID {
			return nil, fmt.Errorf("pending TiDB audit event %s has a mismatched ID", eventID)
		}
		events = append(events, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending TiDB audit events in group %d: %w", group, err)
	}
	return events, nil
}
