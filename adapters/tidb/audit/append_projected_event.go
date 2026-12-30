package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

func appendTiDBEvent(
	ctx context.Context,
	transaction *sql.Tx,
	prepared coreaudit.PreparedEvent,
) error {
	_, err := transaction.ExecContext(
		ctx,
		"INSERT INTO audit.projected_events (event_id) VALUES (?)",
		prepared.EventID[:],
	)
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) && mysqlError.Number == tiDBDuplicateKey {
		return nil
	}

	if err != nil {
		return logAuditStorageFailure(ctx, fmt.Errorf("claim audit identity: %w", err))
	}

	event := prepared.Event
	if event.Outcome == "" && event.Context.AuditFormatVersion == coreaudit.AuditFormatLegacy {
		event.Outcome = coreaudit.OutcomeOK
	}

	sequence, previous, err := lockTiDBChainHead(
		ctx,
		transaction,
		event.Context.OrgID[:],
		prepared.Shard,
	)
	if err != nil {
		return err
	}

	sequence++
	hash, err := coreaudit.HashRowForEvent(coreaudit.RowHashInput{
		Event:       event,
		EventID:     prepared.EventID,
		Shard:       prepared.Shard,
		Seq:         sequence,
		PIIRef:      uuid.Nil,
		ContextJSON: prepared.ContextJSON,
		DeltaJSON:   prepared.DeltaJSON,
		LastHash:    previous,
		Version:     coreaudit.AuditHashVersionCurrent,
	})
	if err != nil {
		return logAuditStorageFailure(ctx, fmt.Errorf("hash TiDB audit event: %w", err))
	}

	var eventError []byte
	if event.Error != nil {
		eventError, err = json.Marshal(event.Error)
		if err != nil {
			return logAuditStorageFailure(ctx, fmt.Errorf("encode TiDB audit event error: %w", err))
		}
	}

	eventTime := event.OccurredAt.UTC().Truncate(time.Microsecond)
	if _, err := transaction.ExecContext(
		ctx,
		tiDBInsertEvent,
		event.Context.OrgID[:],
		prepared.Shard,
		eventTime,
		prepared.EventID[:],
		sequence,
		event.Actor.ID[:],
		coreaudit.ActorKindCode(event.Actor.Type),
		event.Verb,
		event.Outcome,
		event.Entity.Type,
		event.Entity.ID[:],
		prepared.ContextJSON,
		prepared.DeltaJSON,
		nil,
		previous,
		hash,
		eventError,
		nullableJSON(event.Extra),
		coreaudit.AuditHashVersionCurrent,
		event.IdempotencyKey,
	); err != nil {
		return logAuditStorageFailure(ctx, fmt.Errorf("insert TiDB audit event: %w", err))
	}

	if _, err := transaction.ExecContext(
		ctx,
		tiDBAdvanceHead,
		sequence,
		hash,
		event.Context.OrgID[:],
		prepared.Shard,
	); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("advance TiDB audit shard %d: %w", prepared.Shard, err),
		)
	}

	return recordTiDBTokenUse(ctx, transaction, event, eventTime)
}

func recordTiDBTokenUse(
	ctx context.Context,
	transaction *sql.Tx,
	event coreaudit.Event,
	eventTime time.Time,
) error {
	if event.Verb != string(coreaudit.VerbAuthTokenUsed) {
		return nil
	}

	tokenID := event.Context.APITokenID
	if _, err := transaction.ExecContext(
		ctx,
		`
		UPDATE tack.api_tokens SET last_used = ?
		 WHERE id = ? AND (last_used IS NULL OR last_used < ?)
	`,
		eventTime,
		tokenID[:],
		eventTime,
	); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("update last use for token %s: %w", tokenID, err),
		)
	}

	return nil
}

func nullableJSON(value json.RawMessage) []byte {
	if len(value) == 0 {
		return nil
	}

	return value
}
