package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
)

func (s *NodeStore) scheduleUpdatedNode(
	ctx context.Context,
	transaction fdb.Transaction,
	current *node.Node,
	relationshipChanges []node.RelationshipChanges,
) error {
	if s.searchWork {
		now := s.clock.Now()
		if _, err := scheduleSearchChange(
			ctx,
			transaction,
			now,
			current.OrgID,
			current.ID,
			searchChangeContent,
		); err != nil {
			return err
		}

		if err := scheduleRelatedSearchWork(
			ctx,
			transaction,
			now,
			relationshipChanges,
		); err != nil {
			return err
		}
	}

	return nil
}
