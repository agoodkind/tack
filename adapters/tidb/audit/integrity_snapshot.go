package audit

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"

	coreaudit "goodkind.io/tack/core/audit"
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

	var totalEvents int64
	if err := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit.events").Scan(
		&totalEvents,
	); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("count TiDB audit events for verification: %w", err),
		)
	}

	sortedKeys := sortedTiDBChainKeys(heads)

	var verifiedEvents int64

	for _, key := range sortedKeys {
		chainEvents, err := verifyTiDBChain(ctx, transaction, heads, key)
		if err != nil {
			return err
		}

		verifiedEvents += chainEvents
	}

	if len(heads) != 0 {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w: %d chain heads lack events", errTiDBChainVerification, len(heads)),
		)
	}

	if verifiedEvents != totalEvents {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"%w: verified %d events across chain heads, found %d stored events",
				errTiDBChainVerification,
				verifiedEvents,
				totalEvents,
			),
		)
	}

	if err := transaction.Commit(); err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("close read-only TiDB ledger snapshot: %w", err),
		)
	}

	return nil
}

func verifyTiDBChain(
	ctx context.Context,
	transaction *sql.Tx,
	heads map[auditChainKey]coreaudit.ChainHead,
	key auditChainKey,
) (int64, error) {
	rows, err := transaction.QueryContext(
		ctx,
		`
		SELECT org_id, event_time, event_id, seq, shard, actor_id, actor_kind, action, outcome,
		       entity_kind, entity_id, context, delta, error, extra, pii_ref,
		       prev_hash, row_hash, hash_version, idempotency_key
		  FROM audit.events
		 WHERE org_id = ? AND shard = ?
		 ORDER BY seq
	`,
		key.organization[:],
		key.shard,
	)
	if err != nil {
		return 0, logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"query TiDB audit events for org %s shard %d verification: %w",
				key.organization,
				key.shard,
				err,
			),
		)
	}

	defer func() { _ = rows.Close() }()

	return verifyTiDBChainRows(ctx, rows, heads, key)
}

func verifyTiDBChainRows(
	ctx context.Context,
	rows *sql.Rows,
	heads map[auditChainKey]coreaudit.ChainHead,
	key auditChainKey,
) (int64, error) {
	last := coreaudit.ChainHead{Shard: key.shard, Seq: 0, Hash: nil}
	var verifiedEvents int64

	for rows.Next() {
		row, err := readAuditRow(rows)
		if err != nil {
			return verifiedEvents, err
		}

		if row.OrgID != key.organization || row.Shard != key.shard ||
			row.Seq != last.Seq+1 || !bytes.Equal(row.PrevHash, last.Hash) {
			return verifiedEvents, logAuditStorageFailure(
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

		valid, reason, err := coreaudit.CheckRowHash(row)
		if err != nil {
			return verifiedEvents, logAuditStorageFailure(
				ctx,
				fmt.Errorf("verify audit event %s: %w", row.EventID, err),
			)
		}

		if !valid {
			return verifiedEvents, logAuditStorageFailure(
				ctx,
				fmt.Errorf("%w: event %s: %s", errTiDBChainVerification, row.EventID, reason),
			)
		}

		last = coreaudit.ChainHead{Shard: row.Shard, Seq: row.Seq, Hash: row.RowHash}
		verifiedEvents++
	}

	if err := rows.Err(); err != nil {
		return verifiedEvents, logAuditStorageFailure(
			ctx,
			fmt.Errorf("iterate TiDB audit events: %w", err),
		)
	}

	if verifiedEvents > 0 {
		if err := compareTiDBHead(ctx, heads, key, last); err != nil {
			return verifiedEvents, err
		}
	}

	return verifiedEvents, nil
}
