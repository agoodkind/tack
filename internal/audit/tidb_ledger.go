package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	tiDBDuplicateKey uint16 = 1062
	tiDBLockTimeout  uint16 = 1205
	tiDBDeadlock     uint16 = 1213
)

// projectTiDBBatch commits a Kafka position with its ledger events and heads.
func (c *Consumer) projectTiDBBatch(ctx context.Context, partition topicPartition, records []*kgo.Record) error {
	const maxAttempts = 8
	for attempt := 1; ; attempt++ {
		err := c.projectTiDBBatchOnce(ctx, partition, records)
		var mysqlError *mysql.MySQLError
		if attempt < maxAttempts && errors.As(err, &mysqlError) &&
			(mysqlError.Number == tiDBDeadlock || mysqlError.Number == tiDBLockTimeout) {
			continue
		}

		return err
	}
}

func (c *Consumer) projectTiDBBatchOnce(ctx context.Context, partition topicPartition, records []*kgo.Record) error {
	tx, err := c.tidbpool.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin audit partition %s/%d: %w", partition.Topic, partition.Partition, err)
	}
	defer func() { _ = tx.Rollback() }()

	next, err := lockTiDBConsumerOffset(ctx, tx, c.cfg.GroupID, partition)
	if err != nil {
		return err
	}

	for _, record := range records {
		if record.Offset < next {
			continue
		}
		if record.Offset != next {
			return fmt.Errorf("audit partition %s/%d is missing offset %d before %d",
				partition.Topic, partition.Partition, next, record.Offset)
		}
		if err := projectTiDBRecord(ctx, tx, record); err != nil {
			return err
		}
		next++
	}

	if _, err := tx.ExecContext(ctx, tiDBAdvanceOffset, next, c.cfg.GroupID, partition.Topic, partition.Partition); err != nil {
		return fmt.Errorf("advance audit offset %s/%d: %w", partition.Topic, partition.Partition, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit audit partition %s/%d: %w", partition.Topic, partition.Partition, err)
	}

	return nil
}

func projectTiDBRecord(ctx context.Context, tx *sql.Tx, record *kgo.Record) error {
	prepared, err := unmarshalRecord(ctx, record)
	if err == nil {
		err = ValidateEvent(prepared.Event)
		if err != nil {
			err = fmt.Errorf("%w: %w", errMalformedPayload, err)
		}
	}

	if errors.Is(err, errMalformedPayload) {
		return deadLetterTiDBRecord(ctx, tx, record, err)
	}
	if err != nil {
		return err
	}
	if err := appendTiDBEvent(ctx, tx, prepared); err != nil {
		return fmt.Errorf("append audit event %s at offset %d: %w", prepared.EventID, record.Offset, err)
	}

	return resolveTiDBDeadLetter(ctx, tx, record)
}

func appendTiDBEvent(ctx context.Context, tx *sql.Tx, prepared preparedEvent) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO audit.projected_events (event_id) VALUES (?)", prepared.EventID[:])
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) && mysqlError.Number == tiDBDuplicateKey {
		return nil
	}
	if err != nil {
		return fmt.Errorf("claim audit identity: %w", err)
	}

	event := prepared.Event
	if event.Outcome == "" && event.Context.AuditFormatVersion == AuditFormatLegacy {
		event.Outcome = OutcomeOK
	}
	sequence, previous, err := lockTiDBChainHead(ctx, tx, event.Context.OrgID[:], prepared.Shard)
	if err != nil {
		return err
	}
	sequence++
	hash, err := hashRowForEvent(rowHashInput{
		Event: event, EventID: prepared.EventID, Shard: prepared.Shard, Seq: sequence,
		PIIRef: prepared.PIIRef, ContextJSON: prepared.ContextJSON, DeltaJSON: prepared.DeltaJSON,
		LastHash: previous, Version: auditHashVersionCurrent,
	})
	if err != nil {
		return fmt.Errorf("hash TiDB audit event: %w", err)
	}

	var eventError []byte
	if event.Error != nil {
		eventError, err = json.Marshal(event.Error)
		if err != nil {
			return fmt.Errorf("encode TiDB audit event error: %w", err)
		}
	}
	eventTime := event.OccurredAt.UTC().Truncate(time.Microsecond)
	if _, err := tx.ExecContext(ctx, tiDBInsertEvent,
		event.Context.OrgID[:], prepared.Shard, eventTime, prepared.EventID[:], sequence,
		event.Actor.ID[:], actorKindCode(event.Actor.Type), event.Verb, event.Outcome,
		event.Entity.Type, event.Entity.ID[:], prepared.ContextJSON, prepared.DeltaJSON,
		nil, previous, hash, eventError, nullableJSON(event.Extra), auditHashVersionCurrent, event.IdempotencyKey,
	); err != nil {
		return fmt.Errorf("insert TiDB audit event: %w", err)
	}
	if _, err := tx.ExecContext(ctx, tiDBAdvanceHead, sequence, hash, event.Context.OrgID[:], prepared.Shard); err != nil {
		return fmt.Errorf("advance TiDB audit shard %d: %w", prepared.Shard, err)
	}

	return recordTiDBTokenUse(ctx, tx, event, eventTime)
}

func recordTiDBTokenUse(ctx context.Context, tx *sql.Tx, event Event, eventTime time.Time) error {
	if event.Verb != string(VerbAuthTokenUsed) {
		return nil
	}

	tokenID := event.Context.APITokenID
	if _, err := tx.ExecContext(ctx, `
		UPDATE tack.api_tokens SET last_used = ?
		 WHERE id = ? AND (last_used IS NULL OR last_used < ?)
	`, eventTime, tokenID[:], eventTime); err != nil {
		return fmt.Errorf("update last use for token %s: %w", tokenID, err)
	}

	return nil
}
