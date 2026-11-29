package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
	"github.com/twmb/franz-go/pkg/kgo"
	"goodkind.io/tack/internal/telemetry"
)

func deadLetterTiDBRecord(
	ctx context.Context,
	transaction *sql.Tx,
	record *kgo.Record,
	cause error,
) error {
	origin, replaying := replayOrigin(ctx, record)
	if replaying {
		result, err := transaction.ExecContext(
			ctx,
			"UPDATE audit.events_dlq SET attempt_count = attempt_count + 1, last_attempt_at = UTC_TIMESTAMP(6), error = ? "+
				"WHERE topic = ? AND `partition` = ? AND `offset` = ? AND payload = ?",
			cause.Error(),
			origin.Topic,
			origin.Partition,
			origin.Offset,
			recordPayload(record),
		)
		if err != nil {
			return logAuditStorageFailure(
				ctx,
				fmt.Errorf("record TiDB dead-letter attempt %s: %w", origin, err),
			)
		}

		count, err := result.RowsAffected()
		if err != nil {
			return logAuditStorageFailure(
				ctx,
				fmt.Errorf("count recorded TiDB dead-letter attempts for %s: %w", origin, err),
			)
		}

		if count != 0 {
			return nil
		}
	}

	_, err := transaction.ExecContext(
		ctx,
		"INSERT INTO audit.events_dlq (received_at, topic, `partition`, `offset`, "+
			"payload, error, attempt_count, last_attempt_at) VALUES (UTC_TIMESTAMP(6), ?, ?, ?, ?, ?, 0, NULL)",
		record.Topic,
		record.Partition,
		record.Offset,
		recordPayload(record),
		cause.Error(),
	)
	var mysqlError *mysql.MySQLError
	if err != nil && (!errors.As(err, &mysqlError) || mysqlError.Number != tiDBDuplicateKey) {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"store TiDB dead letter %s/%d/%d: %w",
				record.Topic,
				record.Partition,
				record.Offset,
				err,
			),
		)
	}

	telemetry.IncAuditConsumerDeadLettered()

	return nil
}

func resolveTiDBDeadLetter(ctx context.Context, transaction *sql.Tx, record *kgo.Record) error {
	origin, replaying := replayOrigin(ctx, record)
	if !replaying {
		return nil
	}

	_, err := transaction.ExecContext(
		ctx,
		"DELETE FROM audit.events_dlq WHERE topic = ? AND `partition` = ? AND `offset` = ? AND payload = ?",
		origin.Topic,
		origin.Partition,
		origin.Offset,
		recordPayload(record),
	)
	if err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("resolve TiDB dead letter %s: %w", origin, err),
		)
	}

	return nil
}
