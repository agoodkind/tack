package ops

import (
	"context"
	"fmt"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

type repairedReferenceKey struct {
	View *node.View
	Key  node.ReferenceKey
}

// writeAllReferenceKeys reasserts rendered reference keys for an org. It
// returns only claims that were absent or belonged to another node before
// the write. Reasserting a node's existing claim does not require a mutation
// event.
func writeAllReferenceKeys(
	ctx context.Context,
	env *Env,
	orgID uuid.UUID,
) ([]ReferenceKeyWrite, error) {
	keys, err := enumerateReferenceKeys(ctx, env, orgID, nil)
	if err != nil {
		return nil, err
	}

	claimed, err := unheldReferenceKeys(ctx, env.Stores.Nodes, orgID, keys)
	if err != nil {
		return nil, err
	}

	keysByNode := make(map[uuid.UUID][]node.ReferenceKey)

	for _, key := range keys {
		keysByNode[key.View.ID] = append(keysByNode[key.View.ID], key.Key)
	}

	written, err := writeReferenceKeysByNode(ctx, env.Stores.Nodes, orgID, keysByNode)
	if err != nil {
		// Return exactly the new claims from successful writes for audit recording.
		// Include partial changes without reporting writes that failed (TACK-452).
		return claimedOnWrittenNodes(claimed, written), err
	}

	return claimed, nil
}

// claimedOnWrittenNodes selects claims from nodes with successful writes.
func claimedOnWrittenNodes(
	claimed []ReferenceKeyWrite,
	written map[uuid.UUID]bool,
) []ReferenceKeyWrite {
	applied := make([]ReferenceKeyWrite, 0, len(claimed))
	for _, key := range claimed {
		if written[key.NodeID] {
			applied = append(applied, key)
		}
	}

	return applied
}

type referenceKeyWriter interface {
	SetReferenceKeys(
		ctx context.Context,
		orgID uuid.UUID,
		nodeID uuid.UUID,
		keys []node.ReferenceKey,
	) error
}

// writeReferenceKeysByNode reports successful writes, including partial work
// before a failure.
func writeReferenceKeysByNode(
	ctx context.Context,
	writer referenceKeyWriter,
	orgID uuid.UUID,
	keysByNode map[uuid.UUID][]node.ReferenceKey,
) (map[uuid.UUID]bool, error) {
	nodeIDs := make([]uuid.UUID, 0, len(keysByNode))
	for nodeID := range keysByNode {
		nodeIDs = append(nodeIDs, nodeID)
	}

	sort.Slice(
		nodeIDs,
		func(i, j int) bool {
			return nodeIDs[i].String() < nodeIDs[j].String()
		},
	)

	written := make(map[uuid.UUID]bool, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		if err := writer.SetReferenceKeys(ctx, orgID, nodeID, keysByNode[nodeID]); err != nil {
			wrapped := fmt.Errorf("write reference keys for node %s: %w", nodeID, err)
			telemetry.L(ctx).WarnContext(
				ctx,
				"repair.reference_uniqueness.keys_write_failed",
				slog.String("node_id", nodeID.String()),
				slog.String("err", wrapped.Error()),
			)

			return written, wrapped
		}

		written[nodeID] = true
	}

	return written, nil
}
