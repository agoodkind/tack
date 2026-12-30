package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	coreaudit "goodkind.io/tack/core/audit"
)

// DeliveryStore commits audit records and checkpoints in one transaction.
type DeliveryStore struct {
	pool  *sql.DB
	group string
}

// NewDeliveryStore opens a checkpoint store for one consumer group.
//
// The caller owns the pool. The store reads the next offset for each
// partition from the checkpoints that the group committed.
//
// Example:
//
//	"tack-audit-projector"
func NewDeliveryStore(
	ctx context.Context,
	pool *sql.DB,
	group string,
) (*DeliveryStore, error) {
	if err := pool.PingContext(ctx); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("connect TiDB audit consumer: %w", err))
	}

	return &DeliveryStore{pool: pool, group: group}, nil
}

// NextOffset reads the next record position for one partition.
//
// A partition without a checkpoint starts at offset zero.
//
// Example:
//
//	0
func (store *DeliveryStore) NextOffset(
	ctx context.Context,
	partition coreaudit.TopicPartition,
) (int64, error) {
	var next int64
	err := store.pool.QueryRowContext(
		ctx,
		"SELECT `offset` FROM audit.consumer_offsets WHERE consumer_group = ? AND topic = ? AND `partition` = ?",
		store.group,
		partition.Topic,
		partition.Partition,
	).Scan(
		&next,
	)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"load audit offset for %s/%d: %w",
				partition.Topic,
				partition.Partition,
				err,
			),
		)
	}

	return next, nil
}
