package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/telemetry"
)

// maxViewBatch bounds the number of node IDs read inside one FoundationDB
// read transaction by ViewStore.GetBatch.
const maxViewBatch = 100

// GetBatch resolves and fetches views for nodeIDs in bounded FoundationDB
// read transactions.
//
// Duplicate and zero UUIDs are skipped before reading. Each chunk of at most
// 100 unique IDs executes one read transaction that issues all resolve reads
// before awaiting any view read. Missing nodes are omitted from the result.
//
// Example returned map layout:
//
//	{
//	  "019dc5ad-0469-71e0-9e73-711bbcc0e93d": {"id": "...", "name": "Issue"}
//	}
func (s *ViewStore) GetBatch(
	ctx context.Context,
	nodeIDs []uuid.UUID,
) (map[uuid.UUID]*node.NodeView, error) {
	var opErr error
	defer telemetry.FDBOp(ctx, "store.view.get_batch")(&opErr)

	uniqueIDs := uniqueNodeIDs(nodeIDs)
	views := make(map[uuid.UUID]*node.NodeView, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return views, nil
	}

	for start := 0; start < len(uniqueIDs); start += maxViewBatch {
		end := min(start+maxViewBatch, len(uniqueIDs))
		chunk := uniqueIDs[start:end]
		batchViews := make([]*node.NodeView, len(chunk))
		readErr := runNodeReadTransaction(
			ctx,
			s.db,
			"read view batch",
			func(tr fdb.Transaction) error {
				return readSummaryViews(tr, chunk, batchViews)
			},
		)
		if readErr != nil {
			classified := classifyStorageTimeout(readErr)
			opErr = fmt.Errorf("view get batch (%d nodes): %w", len(uniqueIDs), classified)
			slog.ErrorContext(
				ctx,
				"store.view.get_batch_failed",
				slog.Int("node_count", len(uniqueIDs)),
				slog.String("err", opErr.Error()),
			)

			return nil, opErr
		}

		for position, nodeID := range chunk {
			if batchViews[position] != nil {
				views[nodeID] = batchViews[position]
			}
		}
	}

	return views, nil
}

// uniqueNodeIDs returns non-zero node IDs in first-seen order without
// duplicates.
func uniqueNodeIDs(nodeIDs []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(nodeIDs))
	unique := make([]uuid.UUID, 0, len(nodeIDs))

	for _, nodeID := range nodeIDs {
		if nodeID == uuid.Nil {
			continue
		}

		if _, exists := seen[nodeID]; exists {
			continue
		}

		seen[nodeID] = struct{}{}
		unique = append(unique, nodeID)
	}

	return unique
}
