package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

// refuseHierarchyChild returns an error that wraps
// domain.ErrFailedPrecondition
// if the source of a child_of edge in incoming has the node to delete as its
// hierarchy parent.
func refuseHierarchyChild(
	ctx context.Context,
	transaction fdb.Transaction,
	plan node.DeletionPlan,
	incoming []node.RelationshipSnapshot,
) error {
	sourceIDs := make([]uuid.UUID, 0, len(incoming))
	for _, edge := range incoming {
		if edge.Relationship.RelationType == node.RelChildOf {
			sourceIDs = append(sourceIDs, edge.Relationship.SourceID)
		}
	}

	sources, err := readHierarchyNodes(
		ctx,
		transaction,
		plan.OrgID,
		sourceIDs,
		make(map[string]*node.Type),
	)
	if err != nil {
		return err
	}

	for _, source := range sources {
		if !source.Found {
			continue
		}

		isChild, err := hasHierarchyParent(ctx, transaction, plan.OrgID, source, plan.NodeID)
		if err != nil {
			return err
		}

		if isChild {
			return mutationRefusal(
				ctx,
				plan.NodeID,
				"node "+source.ID.String()+" is a hierarchy child of the node",
				domain.ErrFailedPrecondition,
			)
		}
	}

	return nil
}

// outgoingMatches reports whether expected lists exactly the relation type,
// target, and digest of each edge in stored.
func outgoingMatches(
	expected []node.RelationshipExpectation,
	stored []node.RelationshipSnapshot,
) bool {
	if len(expected) != len(stored) {
		return false
	}

	for _, edge := range stored {
		if !expectsRelationship(expected, edge) {
			return false
		}
	}

	return true
}

// incomingMatches reports whether expected lists exactly the source,
// relation type, and digest of each edge in stored.
func incomingMatches(
	expected []node.IncomingRelationshipExpectation,
	stored []node.RelationshipSnapshot,
) bool {
	if len(expected) != len(stored) {
		return false
	}

	for _, edge := range stored {
		matched := false

		for _, candidate := range expected {
			if candidate.SourceID == edge.Relationship.SourceID &&
				candidate.RelationType == edge.Relationship.RelationType &&
				candidate.Digest == edge.Digest {
				matched = true

				break
			}
		}

		if !matched {
			return false
		}
	}

	return true
}
