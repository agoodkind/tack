package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"log/slog"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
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
func QueueTiDBEvent(ctx context.Context, transaction *sql.Tx, event coreaudit.Event) error {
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
func WriteTiDBEvent(ctx context.Context, database *sql.DB, event coreaudit.Event) error {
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

func prepareTiDBEvent(ctx context.Context, event coreaudit.Event) (int16, []byte, error) {
	if err := coreaudit.ValidateEvent(event); err != nil {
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

	group := TiDBOutboxGroup(event.Context.OrgID, coreaudit.ShardOf(event.Actor.ID, event.EventID))

	return group, raw, nil
}

// TiDBOutbox writes operator audit events to audit.pending_events in TiDB.
type TiDBOutbox struct {
	pool *sql.DB
}

// NewTiDBOutbox returns an OutboxWriter backed by audit.pending_events on pool.
//
// The caller retains ownership of pool and closes it when done.
//
//   - WriteOutbox inserts one event into audit.pending_events.
//   - WriteOutboxIfAbsent ignores duplicate event IDs and reports whether a row
//     was inserted.
func NewTiDBOutbox(pool *sql.DB) *TiDBOutbox {
	return &TiDBOutbox{pool: pool}
}

// WriteOutbox inserts event into audit.pending_events on its own connection.
//
// Each call delegates to WriteTiDBEvent so callers do not need to manage a
// separate transaction for standalone operator audit records.
//
// Example:
//
//	outbox := audit.NewTiDBOutbox(pool)
//	if err := outbox.WriteOutbox(ctx, event); err != nil {
//		return err
//	}
func (o *TiDBOutbox) WriteOutbox(ctx context.Context, event coreaudit.Event) error {
	return WriteTiDBEvent(ctx, o.pool, event)
}

// WriteOutboxIfAbsent inserts event into audit.pending_events unless its
// event_id is already pending.
//
// Duplicate key errors return false and a nil error so retries remain
// idempotent, while any other database error returns false and the wrapped
// error.
//
// Example:
//
//	inserted, err := outbox.WriteOutboxIfAbsent(ctx, event)
//	if err != nil {
//		return err
//	}
//	fmt.Println(inserted) // true on first insert, false on duplicate
func (o *TiDBOutbox) WriteOutboxIfAbsent(ctx context.Context, event coreaudit.Event) (bool, error) {
	err := WriteTiDBEvent(ctx, o.pool, event)
	if isTiDBOutboxDuplicate(err) {
		return false, nil
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.tidb_outbox.idempotent_write_failed",
			slog.String("event_id", event.EventID.String()),
			slog.String("err", fmt.Sprintf("%T", err)),
		)

		return false, fmt.Errorf("write idempotent TiDB outbox event %s: %w", event.EventID, err)
	}

	return true, nil
}

func isTiDBOutboxDuplicate(err error) bool {
	var mysqlError *mysql.MySQLError

	return errors.As(err, &mysqlError) && mysqlError.Number == tiDBDuplicateKey
}
