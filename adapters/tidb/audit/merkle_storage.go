package audit

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

const notarizerHeads = `
	SELECT org_id, shard, last_seq, last_hash
	  FROM audit.chain_heads ORDER BY org_id, shard
`

// NewTiDBNotarizer loads the signing key for periodic ledger checkpoints.
//
// The caller owns the pool and starts the notarizer.
//
// Example:
//
//	NotarizerConfig{SigningKeyPath: "audit-signing.pem", Period: time.Minute}
func NewTiDBNotarizer(pool *sql.DB, cfg NotarizerConfig) (*Notarizer, error) {
	if cfg.Period <= 0 {
		cfg.Period = time.Minute
	}

	key, keyID, err := coreaudit.LoadEd25519Key(cfg.SigningKeyPath)
	if err != nil {
		slog.Error("audit.notarizer.key_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("load notarizer key: %w", err)
	}

	return &Notarizer{
		tidb:    pool,
		signer:  key,
		keyID:   keyID,
		host:    cfg.SigningHost,
		period:  cfg.Period,
		stop:    make(chan struct{}),
		stopped: make(chan struct{}),
		lastAt:  atomic.Int64{},
	}, nil
}

func (n *Notarizer) readHeads(ctx context.Context) (map[uuid.UUID][]coreaudit.ChainHead, error) {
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
) (map[uuid.UUID][]coreaudit.ChainHead, error) {
	heads := make(map[uuid.UUID][]coreaudit.ChainHead)

	for rows.Next() {
		var organizationID uuid.UUID
		var head coreaudit.ChainHead
		if err := rows.Scan(&organizationID, &head.Shard, &head.Seq, &head.Hash); err != nil {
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
