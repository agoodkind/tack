package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/searchaccess"
)

func ancestorIDs(nodes []searchaccess.OrgNode) []uuid.UUID {
	ids := make([]uuid.UUID, len(nodes))
	for position, key := range nodes {
		ids[position] = key.NodeID
	}

	return ids
}

// nodeType returns the node type of orgID that uses typeKey, or nil when no
// node type uses it. It returns an error when several node types use it.
func (h *summaryHierarchy) nodeType(
	ctx context.Context,
	orgID uuid.UUID,
	typeKey string,
) (*node.Type, error) {
	cacheKey := orgTypeKey{orgID: orgID, typeKey: typeKey}
	if kind, read := h.kinds[cacheKey]; read {
		return kind, nil
	}

	typeIDs, err := indexedIDs(ctx, h.tr, nodeTypeByKeyPrefix(orgID, typeKey))
	if err != nil {
		return nil, err
	}

	if len(typeIDs) > 1 {
		return nil, searchReadFailure(
			ctx,
			"read node type "+typeKey,
			fmt.Errorf("node type key %q %w", typeKey, errIsUsedBySeveralNodeTypes),
		)
	}

	var kind *node.Type
	if len(typeIDs) == 1 {
		kind, err = h.decodeNodeType(ctx, orgID, typeIDs[0], typeKey)
		if err != nil {
			return nil, err
		}
	}

	h.kinds[cacheKey] = kind

	return kind, nil
}

func (h *summaryHierarchy) decodeNodeType(
	ctx context.Context,
	orgID uuid.UUID,
	typeID uuid.UUID,
	typeKey string,
) (*node.Type, error) {
	encoded, err := h.tr.Get(fdb.Key(nodeTypeDefKey(orgID, typeID))).Get()
	if err != nil {
		return nil, searchReadFailure(ctx, "read node type "+typeID.String(), err)
	}

	if len(encoded) == 0 {
		return nil, nil
	}

	var kind node.Type
	if err := json.Unmarshal(encoded, &kind); err != nil {
		return nil, searchReadFailure(ctx, "decode node type "+typeKey, err)
	}

	if kind.TypeKey != typeKey {
		return nil, nil
	}

	return &kind, nil
}
