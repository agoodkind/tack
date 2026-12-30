package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
)

// clearNode clears the records, indexes, references, and relationships of
// current inside tr. When search work is enabled, it also schedules the
// retirement of the node's pages and access work for each node at the other
// end of a cleared relationship. It reads the stored node record and each
// stored relationship value inside tr and records each as removed in
// changes.
func (s *NodeStore) clearNode(
	ctx context.Context,
	transaction fdb.Transaction,
	current *node.Node,
	changes *mutationAudit,
) error {
	orgID, nodeID := current.OrgID, current.ID
	encoded, err := transaction.Get(fdb.Key(nodeInstanceKey(orgID, current.NodeType, nodeID))).Get()
	if err != nil {
		return searchReadFailure(ctx, "read node "+nodeID.String(), err)
	}

	if err := changes.record(nodeTarget(current), encoded, nil); err != nil {
		return nodeOperationFailure(ctx, "record the deletion of node "+nodeID.String(), err)
	}

	var deletion searchWorkRecord
	if s.searchWork {
		deletion, err = scheduleSearchChange(
			ctx,
			transaction,
			s.clock.Now(),
			orgID,
			nodeID,
			searchChangeDeletion,
		)
		if err != nil {
			return err
		}
	}

	transaction.Clear(fdb.Key(nodeInstanceKey(orgID, current.NodeType, nodeID)))
	transaction.Clear(fdb.Key(nodeViewKey(orgID, current.NodeType, nodeID)))
	transaction.Clear(fdb.Key(nodeResolveKey(nodeID)))
	sources, err := clearSourceRelationships(ctx, transaction, orgID, nodeID, changes)
	if err != nil {
		return err
	}

	targets, err := clearTargetRelationships(ctx, transaction, orgID, nodeID, changes)
	if err != nil {
		return err
	}

	if s.searchWork {
		if err := scheduleDeletedFanout(
			ctx,
			transaction,
			deletion,
			append(sources, targets...),
		); err != nil {
			return err
		}
	}

	for propName, value := range current.Props {
		transaction.Clear(
			fdb.Key(
				nodeByPropertyKey(
					orgID,
					current.NodeType,
					propName,
					encodePropertyValue(value),
					nodeID,
				),
			),
		)
	}

	return clearReferenceKeys(transaction, orgID, nodeID)
}
