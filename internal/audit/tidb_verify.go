package audit

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
)

// VerifyTiDBChains verifies every event hash, predecessor, and final head in a
// consistent TiDB snapshot. Run it with the ledger reader after importing or
// restoring a database.
func VerifyTiDBChains(ctx context.Context, pool *sql.DB) error {
	tx, err := pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("open read-only TiDB ledger snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	heads, err := readTiDBChainHeads(ctx, tx)
	if err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT org_id, event_time, event_id, seq, shard, actor_id, actor_kind, action, outcome,
		       entity_kind, entity_id, context, delta, error, extra, pii_ref,
		       prev_hash, row_hash, hash_version, idempotency_key
		  FROM audit.events ORDER BY org_id, shard, seq
	`)
	if err != nil {
		return fmt.Errorf("query TiDB audit events for verification: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if err := verifyTiDBChainRows(rows, heads); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("close read-only TiDB ledger snapshot: %w", err)
	}
	return nil
}

type auditChainKey struct {
	organization uuid.UUID
	shard        int16
}

func readTiDBChainHeads(ctx context.Context, tx *sql.Tx) (map[auditChainKey]chainHead, error) {
	rows, err := tx.QueryContext(ctx, notarizerHeads)
	if err != nil {
		return nil, fmt.Errorf("query TiDB audit heads for verification: %w", err)
	}
	defer func() { _ = rows.Close() }()

	heads := make(map[auditChainKey]chainHead)
	for rows.Next() {
		var organizationID uuid.UUID
		var head chainHead
		if err := rows.Scan(&organizationID, &head.shard, &head.seq, &head.hash); err != nil {
			return nil, fmt.Errorf("read TiDB audit head: %w", err)
		}
		heads[auditChainKey{organization: organizationID, shard: head.shard}] = head
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate TiDB audit heads: %w", err)
	}
	return heads, nil
}

func verifyTiDBChainRows(rows *sql.Rows, heads map[auditChainKey]chainHead) error {
	var current auditChainKey
	var last chainHead
	haveCurrent := false

	for rows.Next() {
		row, err := readAuditRow(rows)
		if err != nil {
			return err
		}

		key := auditChainKey{organization: row.OrgID, shard: row.Shard}
		if !haveCurrent || key != current {
			if haveCurrent {
				if err := compareTiDBHead(heads, current, last); err != nil {
					return err
				}
			}

			current = key
			last = chainHead{shard: row.Shard, seq: 0, hash: nil}
			haveCurrent = true
		}

		if row.Seq != last.seq+1 || !bytes.Equal(row.PrevHash, last.hash) {
			return fmt.Errorf("event %s breaks the audit chain for org %s shard %d at sequence %d",
				row.EventID, row.OrgID, row.Shard, row.Seq)
		}
		valid, reason, err := checkRowHash(row)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("verify TiDB audit event %s: %s", row.EventID, reason)
		}

		last = chainHead{shard: row.Shard, seq: row.Seq, hash: row.RowHash}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate TiDB audit events: %w", err)
	}
	if haveCurrent {
		if err := compareTiDBHead(heads, current, last); err != nil {
			return err
		}
	}
	if len(heads) != 0 {
		return fmt.Errorf("TiDB contains %d audit chain heads without events", len(heads))
	}

	return nil
}

func compareTiDBHead(heads map[auditChainKey]chainHead, key auditChainKey, last chainHead) error {
	head, found := heads[key]
	if !found || head.seq != last.seq || !bytes.Equal(head.hash, last.hash) {
		return fmt.Errorf("TiDB audit head for org %s shard %d differs from sequence %d", key.organization, key.shard, last.seq)
	}
	delete(heads, key)
	return nil
}
