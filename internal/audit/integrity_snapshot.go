package audit

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

var errTiDBChainVerification = errors.New("TiDB audit chain verification failed")

// VerifyTiDBChains checks each audit chain in a consistent TiDB snapshot.
//
// Use the ledger reader pool after an import or restore. Verification compares
// each event with its stored hash and predecessor and checks each final head.
//
// For example, verification rejects these incomplete imports:
//   - A chain contains sequences 1 and 3 but omits sequence 2.
//   - A chain ends at sequence 3 but its chain head records sequence 2.
func VerifyTiDBChains(ctx context.Context, pool *sql.DB) error {
	transaction, err := pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("open read-only TiDB ledger snapshot: %w", err),
		)
	}

	defer func() { _ = transaction.Rollback() }()

	heads, err := readTiDBChainHeads(ctx, transaction)
	if err != nil {
		return err
	}

	rows, err := transaction.QueryContext(
		ctx,
		`
		SELECT org_id, event_time, event_id, seq, shard, actor_id, actor_kind, action, outcome,
		       entity_kind, entity_id, context, delta, error, extra, pii_ref,
		       prev_hash, row_hash, hash_version, idempotency_key
		  FROM audit.events ORDER BY org_id, shard, seq
	`,
	)
	if err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("query TiDB audit events for verification: %w", err),
		)
	}

	defer func() { _ = rows.Close() }()

	if err := verifyTiDBChainRows(ctx, rows, heads); err != nil {
		return err
	}

	if err := transaction.Commit(); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("close read-only TiDB ledger snapshot: %w", err),
		)
	}

	return nil
}

type auditChainKey struct {
	organization uuid.UUID
	shard        int16
}

func readTiDBChainHeads(
	ctx context.Context,
	transaction *sql.Tx,
) (map[auditChainKey]chainHead, error) {
	rows, err := transaction.QueryContext(ctx, notarizerHeads)
	if err != nil {
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("query TiDB audit heads for verification: %w", err),
		)
	}

	defer func() { _ = rows.Close() }()

	heads := make(map[auditChainKey]chainHead)

	for rows.Next() {
		var organizationID uuid.UUID
		var head chainHead
		if err := rows.Scan(&organizationID, &head.shard, &head.seq, &head.hash); err != nil {
			return nil, logAuditStorageFailure(ctx, fmt.Errorf("read TiDB audit head: %w", err))
		}

		heads[auditChainKey{organization: organizationID, shard: head.shard}] = head
	}

	if err := rows.Err(); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("iterate TiDB audit heads: %w", err))
	}

	return heads, nil
}

func verifyTiDBChainRows(
	ctx context.Context,
	rows *sql.Rows,
	heads map[auditChainKey]chainHead,
) error {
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
				if err := compareTiDBHead(ctx, heads, current, last); err != nil {
					return err
				}
			}

			current = key
			last = chainHead{shard: row.Shard, seq: 0, hash: nil}
			haveCurrent = true
		}

		if row.Seq != last.seq+1 || !bytes.Equal(row.PrevHash, last.hash) {
			return logAuditStorageFailure(
				ctx,
				fmt.Errorf(
					"%w: event %s breaks the chain for org %s shard %d at sequence %d",
					errTiDBChainVerification,
					row.EventID,
					row.OrgID,
					row.Shard,
					row.Seq,
				),
			)
		}

		valid, reason, err := checkRowHash(row)
		if err != nil {
			return err
		}

		if !valid {
			return logAuditStorageFailure(
				ctx,
				fmt.Errorf("%w: event %s: %s", errTiDBChainVerification, row.EventID, reason),
			)
		}

		last = chainHead{shard: row.Shard, seq: row.Seq, hash: row.RowHash}
	}

	if err := rows.Err(); err != nil {
		return logAuditStorageFailure(ctx, fmt.Errorf("iterate TiDB audit events: %w", err))
	}

	if haveCurrent {
		if err := compareTiDBHead(ctx, heads, current, last); err != nil {
			return err
		}
	}

	if len(heads) != 0 {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w: %d chain heads lack events", errTiDBChainVerification, len(heads)),
		)
	}

	return nil
}

func compareTiDBHead(
	ctx context.Context,
	heads map[auditChainKey]chainHead,
	key auditChainKey,
	last chainHead,
) error {
	head, found := heads[key]
	if !found || head.seq != last.seq || !bytes.Equal(head.hash, last.hash) {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"%w: head for org %s shard %d differs from sequence %d",
				errTiDBChainVerification,
				key.organization,
				key.shard,
				last.seq,
			),
		)
	}

	delete(heads, key)

	return nil
}
