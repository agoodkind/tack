package audit

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

type auditChainKey struct {
	organization uuid.UUID
	shard        int16
}

func sortedTiDBChainKeys(heads map[auditChainKey]chainHead) []auditChainKey {
	keys := make([]auditChainKey, 0, len(heads))
	for key := range heads {
		keys = append(keys, key)
	}

	slices.SortFunc(
		keys,
		func(left, right auditChainKey) int {
			if order := bytes.Compare(left.organization[:], right.organization[:]); order != 0 {
				return order
			}

			return cmp.Compare(left.shard, right.shard)
		},
	)

	return keys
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
