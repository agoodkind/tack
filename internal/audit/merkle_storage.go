package audit

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"

	"github.com/google/uuid"
)

const notarizerHeads = `
	SELECT org_id, shard, last_seq, last_hash
	  FROM audit.chain_heads ORDER BY org_id, shard
`

func newTiDBNotarizer(pool *sql.DB, cfg ConsumerConfig) (*Notarizer, error) {
	key, keyID, err := loadEd25519Key(cfg.SigningKeyPath)
	if err != nil {
		return nil, err
	}

	return &Notarizer{
		tidb:    pool,
		signer:  key,
		keyID:   keyID,
		host:    cfg.SigningHost,
		period:  cfg.NotarizerPeriod,
		stop:    make(chan struct{}),
		stopped: make(chan struct{}),
		lastAt:  atomic.Int64{},
	}, nil
}

func (n *Notarizer) readHeads(ctx context.Context) (map[uuid.UUID][]chainHead, error) {
	rows, err := n.tidb.QueryContext(ctx, notarizerHeads)
	if err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("query TiDB chain heads: %w", err))
	}

	defer func() { _ = rows.Close() }()

	heads, err := collectNotarizerHeads(ctx, rows)
	if err != nil {
		return nil, err
	}

	if err := rows.Err(); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("read TiDB chain heads: %w", err))
	}

	return heads, nil
}

func collectNotarizerHeads(
	ctx context.Context,
	rows *sql.Rows,
) (map[uuid.UUID][]chainHead, error) {
	heads := make(map[uuid.UUID][]chainHead)

	for rows.Next() {
		var organizationID uuid.UUID
		var head chainHead
		if err := rows.Scan(&organizationID, &head.shard, &head.seq, &head.hash); err != nil {
			return nil, logAuditStorageFailure(ctx, fmt.Errorf("scan chain head: %w", err))
		}

		heads[organizationID] = append(heads[organizationID], head)
	}

	if err := rows.Err(); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("iterate chain heads: %w", err))
	}

	return heads, nil
}

func (n *Notarizer) writeNotarization(
	ctx context.Context,
	organizationID uuid.UUID,
	root []byte,
	manifest []byte,
	signature []byte,
) error {
	_, err := n.tidb.ExecContext(
		ctx,
		`
		INSERT INTO audit.notarizations (
			org_id, notarized_at, merkle_root, shard_heads, signature, signing_key, signing_host
		) VALUES (?, UTC_TIMESTAMP(6), ?, ?, ?, ?, ?)
	`,
		organizationID[:],
		root,
		manifest,
		signature,
		n.keyID,
		n.host,
	)
	if err != nil {
		return logAuditStorageFailure(ctx, fmt.Errorf("write TiDB notarization: %w", err))
	}

	return nil
}
