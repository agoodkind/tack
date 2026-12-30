package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/searchaccess"
)

// summaryHierarchy reads hierarchy state inside the one read transaction of
// a summary batch. It issues the reads of one level before it waits on any
// of them and reads each node type once per organization and type key.
type summaryHierarchy struct {
	tr    fdb.Transaction
	kinds map[orgTypeKey]*node.Type
}

type orgTypeKey struct {
	orgID   uuid.UUID
	typeKey string
}

var _ searchaccess.HierarchyReader = (*summaryHierarchy)(nil)

func newSummaryHierarchy(tr fdb.Transaction) *summaryHierarchy {
	return &summaryHierarchy{tr: tr, kinds: map[orgTypeKey]*node.Type{}}
}

// Ancestors reads each node's resolve record and view, its node type, and,
// below an entry point, every child_of target.
//
// The caller can use these records to check the parent chain.
//
//   - An ancestor chain can include a project and a workspace.
func (h *summaryHierarchy) Ancestors(
	ctx context.Context,
	nodes []searchaccess.OrgNode,
) (map[searchaccess.OrgNode]searchaccess.AncestorState, error) {
	ids := ancestorIDs(nodes)

	views := make([]*node.View, len(nodes))
	if err := readSummaryViews(h.tr, ids, views); err != nil {
		return nil, err
	}

	states := make(map[searchaccess.OrgNode]searchaccess.AncestorState, len(nodes))

	edges := make([]fdb.RangeResult, len(nodes))
	for position, key := range nodes {
		view := views[position]
		if view == nil {
			states[key] = searchaccess.AncestorState{
				Exists:   false,
				OrgID:    uuid.Nil,
				TypeKey:  "",
				Type:     nil,
				ChildOfs: nil,
			}

			continue
		}

		if view.OrgID != key.OrgID {
			states[key] = searchaccess.AncestorState{
				Exists:   true,
				OrgID:    view.OrgID,
				TypeKey:  "",
				Type:     nil,
				ChildOfs: nil,
			}

			continue
		}

		kind, err := h.nodeType(ctx, key.OrgID, view.NodeType)
		if err != nil {
			return nil, err
		}

		states[key] = searchaccess.AncestorState{
			Exists:   true,
			OrgID:    view.OrgID,
			TypeKey:  view.NodeType,
			Type:     kind,
			ChildOfs: nil,
		}
		if kind == nil || kind.Features.Has(node.FeatureIsEntryPoint) {
			continue
		}

		keyRange, err := fdb.PrefixRange(
			relationshipPrefixBySource(key.OrgID, key.NodeID, node.RelChildOf),
		)
		if err != nil {
			return nil, searchReadFailure(
				ctx,
				"create child_of range of node "+key.NodeID.String(),
				err,
			)
		}

		edges[position] = h.tr.GetRange(keyRange, fdb.RangeOptions{})
	}

	for position, key := range nodes {
		state, found := states[key]
		if !found || state.Type == nil || state.Type.Features.Has(node.FeatureIsEntryPoint) {
			continue
		}

		items, err := edges[position].GetSliceWithError()
		if err != nil {
			return nil, searchReadFailure(
				ctx,
				"read child_of edges of node "+key.NodeID.String(),
				err,
			)
		}

		state.ChildOfs = make([]uuid.UUID, 0, len(items))
		for _, item := range items {
			targetID, err := edgeEnd(ctx, item.Key)
			if err != nil {
				return nil, err
			}

			state.ChildOfs = append(state.ChildOfs, targetID)
		}

		states[key] = state
	}

	return states, nil
}
