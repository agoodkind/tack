package audit

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

type auditChainKey struct {
	organization uuid.UUID
	shard        int16
}

func sortedTiDBChainKeys(heads map[auditChainKey]coreaudit.ChainHead) []auditChainKey {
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
) (map[auditChainKey]coreaudit.ChainHead, error) {
	rows, err := transaction.QueryContext(ctx, notarizerHeads)
	if err != nil {
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("query TiDB audit heads for verification: %w", err),
		)
	}

	defer func() { _ = rows.Close() }()

	heads := make(map[auditChainKey]coreaudit.ChainHead)

	for rows.Next() {
		var organizationID uuid.UUID
		var head coreaudit.ChainHead
		if err := rows.Scan(&organizationID, &head.Shard, &head.Seq, &head.Hash); err != nil {
			return nil, logAuditStorageFailure(ctx, fmt.Errorf("read TiDB audit head: %w", err))
		}

		heads[auditChainKey{organization: organizationID, shard: head.Shard}] = head
	}

	if err := rows.Err(); err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("iterate TiDB audit heads: %w", err))
	}

	return heads, nil
}

func compareTiDBHead(
	ctx context.Context,
	heads map[auditChainKey]coreaudit.ChainHead,
	key auditChainKey,
	last coreaudit.ChainHead,
) error {
	head, found := heads[key]
	if !found || head.Seq != last.Seq || !bytes.Equal(head.Hash, last.Hash) {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"%w: head for org %s shard %d differs from sequence %d",
				errTiDBChainVerification,
				key.organization,
				key.shard,
				last.Seq,
			),
		)
	}

	delete(heads, key)

	return nil
}
