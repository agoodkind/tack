package tools

import (
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func parentViews(
	views map[uuid.UUID]*node.View,
	parents map[uuid.UUID]uuid.UUID,
	query node.ListQuery,
) []*node.View {
	var result []*node.View

	for sourceID, parentID := range parents {
		var targetID uuid.UUID
		if query.BySourceRelation != nil {
			if query.BySourceRelation.RelationType != node.RelChildOf ||
				query.BySourceRelation.NodeID != sourceID {
				continue
			}

			targetID = parentID
		} else {
			if query.ByTargetRelation.RelationType != node.RelChildOf ||
				query.ByTargetRelation.NodeID != parentID {
				continue
			}

			targetID = sourceID
		}

		view := views[targetID]
		if view == nil || (query.NodeType != "" && view.NodeType != query.NodeType) {
			continue
		}

		result = append(result, view)
	}

	return result
}
