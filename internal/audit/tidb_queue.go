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
// A publisher locks the returned group before reading pending events.
//
//   - Two events with the same organization and shard use the same lock.
//   - Different organizations can share a group; a group does not identify
//     one organization.
func TiDBOutboxGroup(orgID uuid.UUID, shard int16) int16 {
	return int16((int64(crc32.ChecksumIEEE(orgID[:])) + int64(shard)) % TiDBOutboxGroupCount)
}

const insertTiDBEvent = "INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (?, ?, ?)"

// QueueTiDBEvent inserts an event inside an account change transaction.
//
// QueueTiDBEvent does not commit the transaction; the caller decides whether
// to save the account change and its event.
//
//   - Committing a token creation transaction saves the token and its
//     pending event.
//   - Rolling back that transaction discards both inserts.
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
// Callers record an attempt before performing the audited operation.
//
//   - A valid event inserts one row into audit.pending_events.
//   - An event that fails validation returns an error before issuing
//     the insert.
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
