package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
	coreaudit "goodkind.io/tack/core/audit"
)

const (
	tiDBDuplicateKey uint16 = 1062
	tiDBLockTimeout  uint16 = 1205
	tiDBDeadlock     uint16 = 1213
)

var (
	errAuditOffsetGap       = errors.New("audit delivery offset gap")
	errLegacyAuditTransport = errors.New("legacy audit transport must finish before TiDB cutover")
)

// ProjectBatch commits a Kafka position with its ledger events and heads.
//
// The transaction advances the offset only after every record succeeds.
//
// Example:
//
//	TopicPartition{Topic: "audit.events.v1", Partition: 3}
func (c *tiDBDeliveryStore) ProjectBatch(
	ctx context.Context,
	partition coreaudit.TopicPartition,
	records []coreaudit.DeliveryRecord,
) error {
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

func (c *tiDBDeliveryStore) projectTiDBBatchOnce(
	ctx context.Context,
	partition coreaudit.TopicPartition,
	records []coreaudit.DeliveryRecord,
) error {
	transaction, err := c.pool.BeginTx(ctx, nil)
	if err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"begin audit partition %s/%d: %w",
				partition.Topic,
				partition.Partition,
				err,
			),
		)
	}

	defer func() { _ = transaction.Rollback() }()

	next, err := lockTiDBConsumerOffset(ctx, transaction, c.group, partition)
	if err != nil {
		return err
	}

	for _, record := range records {
		if record.Offset < next {
			continue
		}

		if record.Offset != next {
			return logAuditStorageFailure(
				ctx,
				fmt.Errorf(
					"%w: partition %s/%d is missing offset %d before %d",
					errAuditOffsetGap,
					partition.Topic,
					partition.Partition,
					next,
					record.Offset,
				),
			)
		}

		if err := projectTiDBRecord(ctx, transaction, record); err != nil {
			return err
		}

		next++
	}

	if _, err := transaction.ExecContext(
		ctx,
		tiDBAdvanceOffset,
		next,
		c.group,
		partition.Topic,
		partition.Partition,
	); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("advance audit offset %s/%d: %w", partition.Topic, partition.Partition, err),
		)
	}

	if err := transaction.Commit(); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"commit audit partition %s/%d: %w",
				partition.Topic,
				partition.Partition,
				err,
			),
		)
	}

	return nil
}

func projectTiDBRecord(
	ctx context.Context,
	transaction *sql.Tx,
	record coreaudit.DeliveryRecord,
) error {
	prepared, err := coreaudit.UnmarshalRecord(ctx, record)
	if err == nil {
		err = coreaudit.ValidateEvent(prepared.Event)
		if err != nil {
			err = fmt.Errorf("%w: %w", coreaudit.ErrMalformedPayload, err)
		}
	}

	if errors.Is(err, coreaudit.ErrMalformedPayload) {
		if _, multipart, transportErr := coreaudit.DecodeTransportMessage(
			record.Value,
		); multipart &&
			transportErr == nil {
			return logAuditStorageFailure(
				ctx,
				fmt.Errorf(
					"%w: %s/%d/%d",
					errLegacyAuditTransport,
					record.Topic,
					record.Partition,
					record.Offset,
				),
			)
		}

		return deadLetterTiDBRecord(ctx, transaction, record, err)
	}

	if err != nil {
		return err
	}

	if len(prepared.Event.Protected) != 0 {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"%w: event %s contains protected values",
				errLegacyAuditTransport,
				prepared.EventID,
			),
		)
	}

	if err := appendTiDBEvent(ctx, transaction, prepared); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"append audit event %s at offset %d: %w",
				prepared.EventID,
				record.Offset,
				err,
			),
		)
	}

	return resolveTiDBDeadLetter(ctx, transaction, record)
}
