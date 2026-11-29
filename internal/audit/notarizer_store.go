package audit

import (
	"context"
	"database/sql"
	"fmt"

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
		pool: nil, tidb: pool, signer: key, keyID: keyID, host: cfg.SigningHost,
		period: cfg.NotarizerPeriod, stop: make(chan struct{}), stopped: make(chan struct{}),
	}, nil
}

func (n *Notarizer) readHeads(ctx context.Context) (map[uuid.UUID][]chainHead, error) {
	if n.tidb != nil {
		rows, err := n.tidb.QueryContext(ctx, notarizerHeads)
		if err != nil {
			return nil, fmt.Errorf("query TiDB chain heads: %w", err)
		}
		defer func() { _ = rows.Close() }()
		return collectNotarizerHeads(rows)
	}

	rows, err := n.pool.Query(ctx, notarizerHeads)
	if err != nil {
		return nil, fmt.Errorf("query YugabyteDB chain heads: %w", err)
	}
	defer rows.Close()
	return collectNotarizerHeads(rows)
}

type notarizationRows interface {
	Next() bool
	Scan(...any) error
	Err() error
}

func collectNotarizerHeads(rows notarizationRows) (map[uuid.UUID][]chainHead, error) {
	heads := make(map[uuid.UUID][]chainHead)
	for rows.Next() {
		var organizationID uuid.UUID
		var head chainHead
		if err := rows.Scan(&organizationID, &head.shard, &head.seq, &head.hash); err != nil {
			return nil, fmt.Errorf("scan chain head: %w", err)
		}
		heads[organizationID] = append(heads[organizationID], head)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chain heads: %w", err)
	}
	return heads, nil
}

func (n *Notarizer) writeNotarization(ctx context.Context, organizationID uuid.UUID, root, manifest, signature []byte) error {
	if n.tidb != nil {
		_, err := n.tidb.ExecContext(ctx, `
			INSERT INTO audit.notarizations (
				org_id, notarized_at, merkle_root, shard_heads, signature, signing_key, signing_host
			) VALUES (?, UTC_TIMESTAMP(6), ?, ?, ?, ?, ?)
		`, organizationID[:], root, manifest, signature, n.keyID, n.host)
		if err != nil {
			return fmt.Errorf("write TiDB notarization: %w", err)
		}
		return nil
	}

	_, err := n.pool.Exec(ctx, `
		INSERT INTO audit.notarizations (
			org_id, notarized_at, merkle_root, shard_heads, signature, signing_key, signing_host
		) VALUES ($1, now(), $2, $3, $4, $5, $6)
	`, organizationID, root, manifest, signature, n.keyID, n.host)
	if err != nil {
		return fmt.Errorf("write YugabyteDB notarization: %w", err)
	}
	return nil
}
