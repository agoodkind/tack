package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/crc32"

	"github.com/google/uuid"
)

// TiDBOutboxGroupCount is the number of publisher groups seeded by the
// TiDB schema.
const TiDBOutboxGroupCount = 256

// TiDBOutboxGroup assigns all pending events for an organization and shard
// to the same publisher group.
func TiDBOutboxGroup(orgID uuid.UUID, shard int16) int16 {
	return int16((crc32.ChecksumIEEE(orgID[:]) + uint32(shard)) % TiDBOutboxGroupCount)
}

// QueueTiDBEvent inserts one event in the same transaction as its account change.
func QueueTiDBEvent(ctx context.Context, tx *sql.Tx, event Event) error {
	return WriteTiDBEvent(ctx, tx, event)
}

// WriteTiDBEvent inserts an audited attempt or completed change into the
// publisher queue using the caller's database or transaction.
func WriteTiDBEvent(
	ctx context.Context,
	executor interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	},
	event Event,
) error {
	if err := ValidateEvent(event); err != nil {
		return fmt.Errorf("validate TiDB pending event %s: %w", event.EventID, err)
	}

	raw, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode TiDB pending event %s: %w", event.EventID, err)
	}

	group := TiDBOutboxGroup(event.Context.OrgID, shardOf(event.Actor.ID, event.EventID))
	const insert = "INSERT INTO audit.pending_events (group_id, event_id, event) VALUES (?, ?, ?)"
	if _, err := executor.ExecContext(ctx, insert, group, event.EventID[:], raw); err != nil {
		return fmt.Errorf("insert TiDB pending event %s in group %d: %w", event.EventID, group, err)
	}

	return nil
}
