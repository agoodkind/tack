package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"log/slog"

	"github.com/google/uuid"
)

// TiDBOutboxGroupCount counts the groups that TiDB creates for publishers.
const TiDBOutboxGroupCount = 256

// TiDBOutboxGroup assigns every event in one org and shard to the same group.
//
// The publisher locks the returned group before it reads pending events.
//
//	group := TiDBOutboxGroup(orgID, shard)
func TiDBOutboxGroup(orgID uuid.UUID, shard int16) int16 {
	return int16((int64(crc32.ChecksumIEEE(orgID[:])) + int64(shard)) % TiDBOutboxGroupCount)
}

const insertTiDBEvent = "INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (?, ?, ?)"

// QueueTiDBEvent inserts an event inside an account change transaction.
//
// The caller commits the change and its audit event together.
//
//	err := QueueTiDBEvent(ctx, transaction, event)
func QueueTiDBEvent(ctx context.Context, transaction *sql.Tx, event Event) error {
	group, raw, err := prepareTiDBEvent(ctx, event)
	if err != nil {
		return err
	}

	if _, err := transaction.ExecContext(
		ctx,
		insertTiDBEvent,
		group,
		event.EventID[:],
		raw,
	); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.tidb_transaction_event_insert_failed",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return fmt.Errorf("insert TiDB pending event %s in group %d: %w", event.EventID, group, err)
	}

	return nil
}

// WriteTiDBEvent inserts one event without an account change.
//
// The caller records an attempt before it performs the audited operation.
//
//	err := WriteTiDBEvent(ctx, database, event)
func WriteTiDBEvent(ctx context.Context, database *sql.DB, event Event) error {
	group, raw, err := prepareTiDBEvent(ctx, event)
	if err != nil {
		return err
	}

	if _, err := database.ExecContext(
		ctx,
		insertTiDBEvent,
		group,
		event.EventID[:],
		raw,
	); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.tidb_event_insert_failed",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return fmt.Errorf("insert TiDB pending event %s in group %d: %w", event.EventID, group, err)
	}

	return nil
}

func prepareTiDBEvent(ctx context.Context, event Event) (int16, []byte, error) {
	if err := ValidateEvent(event); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.tidb_event_invalid",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return 0, nil, fmt.Errorf("validate TiDB pending event %s: %w", event.EventID, err)
	}

	raw, err := json.Marshal(event)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.tidb_event_encode_failed",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return 0, nil, fmt.Errorf("encode TiDB pending event %s: %w", event.EventID, err)
	}

	group := TiDBOutboxGroup(event.Context.OrgID, shardOf(event.Actor.ID, event.EventID))

	return group, raw, nil
}
