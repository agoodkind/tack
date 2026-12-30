package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// nodeTarget returns the audit target of one node record.
func nodeTarget(current *node.Node) audit.Target {
	return nodeIdentityTarget(current.ID, current.NodeType, current.Name)
}

// nodeIdentityTarget returns the audit target of the node with nodeID, its
// node type, and its name.
func nodeIdentityTarget(nodeID uuid.UUID, nodeType, name string) audit.Target {
	return audit.Target{
		Kind:         audit.TargetKindNode,
		NodeType:     nodeType,
		Reference:    "",
		Name:         name,
		URI:          "",
		RelationType: "",
		ID:           nodeID,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
}

// relationshipTarget returns the audit target of one relationship.
func relationshipTarget(sourceID uuid.UUID, relationType string, targetID uuid.UUID) audit.Target {
	return audit.Target{
		Kind:         audit.TargetKindRelationship,
		NodeType:     "",
		Reference:    "",
		Name:         "",
		URI:          "",
		RelationType: relationType,
		ID:           uuid.Nil,
		SourceID:     sourceID,
		TargetID:     targetID,
	}
}

// applyRelationshipChanges processes each set in changesList in order inside
// tr. For each set, it removes relationships before adding relationships. It
// reads the stored values before each group of removals or additions and
// records each change in changes after clearing or writing the relationship.
func applyRelationshipChanges(
	ctx context.Context,
	transaction fdb.Transaction,
	changesList []node.RelationshipChanges,
	changes *mutationAudit,
) error {
	for _, set := range changesList {
		if err := removeRelationships(ctx, transaction, set.Remove, changes); err != nil {
			return err
		}

		if err := addRelationships(ctx, transaction, set.Add, changes); err != nil {
			return err
		}
	}

	return nil
}

// removeRelationships clears each relationship inside tr and records its
// stored value as a deletion. It does not record a change when the
// relationship does not exist.
func removeRelationships(
	ctx context.Context,
	transaction fdb.Transaction,
	removed []*node.Relationship,
	changes *mutationAudit,
) error {
	stored, err := readRelationshipValues(ctx, transaction, removed)
	if err != nil {
		return err
	}

	for position, relationship := range removed {
		transaction.Clear(
			fdb.Key(
				relationshipKey(
					relationship.OrgID,
					relationship.SourceID,
					relationship.RelationType,
					relationship.TargetID,
				),
			),
		)
		transaction.Clear(
			fdb.Key(
				relationshipReverseKey(
					relationship.OrgID,
					relationship.TargetID,
					relationship.RelationType,
					relationship.SourceID,
				),
			),
		)
		target := relationshipTarget(
			relationship.SourceID,
			relationship.RelationType,
			relationship.TargetID,
		)
		if err := changes.record(target, stored[position], nil); err != nil {
			return nodeOperationFailure(ctx, "record a removed relationship", err)
		}
	}

	return nil
}

// addRelationships writes each relationship inside tr and records the
// stored value before the write and the written value.
func addRelationships(
	ctx context.Context,
	transaction fdb.Transaction,
	added []*node.Relationship,
	changes *mutationAudit,
) error {
	stored, err := readRelationshipValues(ctx, transaction, added)
	if err != nil {
		return err
	}

	for position, relationship := range added {
		metadata, err := json.Marshal(relationship)
		if err != nil {
			wrapped := fmt.Errorf(
				"marshal relationship %s %s %s: %w",
				relationship.SourceID,
				relationship.RelationType,
				relationship.TargetID,
				err,
			)
			telemetry.L(ctx).ErrorContext(
				ctx,
				"node.relationship.marshal_failed",
				slog.String("err", wrapped.Error()),
				slog.String("source_id", relationship.SourceID.String()),
				slog.String("target_id", relationship.TargetID.String()),
			)

			return loggedSearchError{err: wrapped}
		}

		transaction.Set(
			fdb.Key(
				relationshipKey(
					relationship.OrgID,
					relationship.SourceID,
					relationship.RelationType,
					relationship.TargetID,
				),
			),
			metadata,
		)
		transaction.Set(
			fdb.Key(
				relationshipReverseKey(
					relationship.OrgID,
					relationship.TargetID,
					relationship.RelationType,
					relationship.SourceID,
				),
			),
			[]byte{},
		)
		target := relationshipTarget(
			relationship.SourceID,
			relationship.RelationType,
			relationship.TargetID,
		)
		if err := changes.record(target, stored[position], metadata); err != nil {
			return nodeOperationFailure(ctx, "record an added relationship", err)
		}
	}

	return nil
}
