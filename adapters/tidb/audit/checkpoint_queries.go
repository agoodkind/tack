package audit

import (
	"context"
	"database/sql"
	"fmt"

	coreaudit "goodkind.io/tack/core/audit"
)

const tiDBAdvanceOffset = "UPDATE audit.consumer_offsets SET `offset` = ?, updated_at = UTC_TIMESTAMP(6) " +
	"WHERE consumer_group = ? AND topic = ? AND `partition` = ?"

const tiDBAdvanceHead = "UPDATE audit.chain_heads SET last_seq = ?, last_hash = ?, updated_at = UTC_TIMESTAMP(6) " +
	"WHERE org_id = ? AND shard = ?"

const tiDBInsertEvent = `
	INSERT INTO audit.events (
		org_id, shard, event_time, event_id, seq, actor_id, actor_kind, action, outcome,
		entity_kind, entity_id, context, delta, pii_ref, prev_hash, row_hash, error, extra,
		hash_version, idempotency_key
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`

func lockTiDBConsumerOffset(
	ctx context.Context,
	transaction *sql.Tx,
	group string,
	partition coreaudit.TopicPartition,
) (int64, error) {
	if _, err := transaction.ExecContext(
		ctx,
		"INSERT INTO audit.consumer_offsets (consumer_group, topic, `partition`, `offset`, updated_at) "+
			"VALUES (?, ?, ?, 0, UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE `offset` = `offset`",
		group,
		partition.Topic,
		partition.Partition,
	); err != nil {
		return 0, logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"initialize audit offset %s/%d: %w",
				partition.Topic,
				partition.Partition,
				err,
			),
		)
	}

	var next int64
	if err := transaction.QueryRowContext(
		ctx,
		"SELECT `offset` FROM audit.consumer_offsets WHERE consumer_group = ? AND topic = ? AND `partition` = ? FOR UPDATE",
		group,
		partition.Topic,
		partition.Partition,
	).Scan(
		&next,
	); err != nil {
		return 0, logAuditStorageFailure(
			ctx,
			fmt.Errorf("lock audit offset %s/%d: %w", partition.Topic, partition.Partition, err),
		)
	}

	return next, nil
}

func lockTiDBChainHead(
	ctx context.Context,
	transaction *sql.Tx,
	organizationID []byte,
	shard int16,
) (int64, []byte, error) {
	if _, err := transaction.ExecContext(
		ctx,
		`
		INSERT INTO audit.chain_heads (org_id, shard, last_seq, last_hash, updated_at)
		VALUES (?, ?, 0, X'', UTC_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE last_seq = last_seq
	`,
		organizationID,
		shard,
	); err != nil {
		return 0, nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("initialize TiDB chain head for shard %d: %w", shard, err),
		)
	}

	var sequence int64
	var hash []byte
	if err := transaction.QueryRowContext(
		ctx,
		`
		SELECT last_seq, last_hash FROM audit.chain_heads WHERE org_id = ? AND shard = ? FOR UPDATE
	`,
		organizationID,
		shard,
	).Scan(
		&sequence,
		&hash,
	); err != nil {
		return 0, nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("lock TiDB chain head for shard %d: %w", shard, err),
		)
	}

	if sequence == 0 {
		hash = []byte{}
	}

	return sequence, hash, nil
}
