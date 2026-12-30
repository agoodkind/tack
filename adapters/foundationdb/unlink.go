package foundationdb

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// clearSourceRelationships clears every relationship from nodeID, records
// each stored value as removed in changes, and returns the target of each
// cleared relationship.
func clearSourceRelationships(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	changes *mutationAudit,
) ([]uuid.UUID, error) {
	rangeValue, err := fdb.PrefixRange(relationshipPrefixBySource(orgID, nodeID, ""))
	if err != nil {
		return nil, relationshipRangeFailure(ctx, "source", nodeID, err)
	}

	items, err := transaction.GetRange(rangeValue, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(
			ctx,
			"read source relationships for node "+nodeID.String(),
			err,
		)
	}

	targets := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		values, unpackErr := tuple.Unpack(stripPrefix(item.Key))
		if unpackErr != nil || len(values) < 5 {
			continue
		}

		relationType, _ := values[3].(string)
		targetText, _ := values[4].(string)
		targetID, parseErr := uuid.Parse(targetText)
		if parseErr == nil {
			transaction.Clear(
				fdb.Key(relationshipReverseKey(orgID, targetID, relationType, nodeID)),
			)
			targets = append(targets, targetID)
			if err := changes.record(
				relationshipTarget(nodeID, relationType, targetID),
				item.Value,
				nil,
			); err != nil {
				return nil, nodeOperationFailure(
					ctx,
					"record a removed relationship of node "+nodeID.String(),
					err,
				)
			}
		}
	}

	transaction.ClearRange(rangeValue)

	return targets, nil
}

// clearTargetRelationships clears every relationship to nodeID, records each
// stored value as removed in changes, and returns the source of each cleared
// relationship.
func clearTargetRelationships(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	changes *mutationAudit,
) ([]uuid.UUID, error) {
	rangeValue, err := fdb.PrefixRange(relationshipReversePrefixByTarget(orgID, nodeID, ""))
	if err != nil {
		return nil, relationshipRangeFailure(ctx, "target", nodeID, err)
	}

	items, err := transaction.GetRange(rangeValue, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(
			ctx,
			"read target relationships for node "+nodeID.String(),
			err,
		)
	}

	incoming := make([]*node.Relationship, 0, len(items))
	for _, item := range items {
		values, unpackErr := tuple.Unpack(stripPrefix(item.Key))
		if unpackErr != nil || len(values) < 5 {
			continue
		}

		relationType, _ := values[3].(string)
		sourceText, _ := values[4].(string)
		sourceID, parseErr := uuid.Parse(sourceText)
		if parseErr == nil {
			incoming = append(
				incoming,
				&node.Relationship{
					OrgID:        orgID,
					SourceID:     sourceID,
					RelationType: relationType,
					TargetID:     nodeID,
					CreatedBy:    uuid.Nil,
					CreatedAt:    time.Time{},
					Props:        nil,
				},
			)
		}
	}

	if err := removeRelationships(ctx, transaction, incoming, changes); err != nil {
		return nil, err
	}

	transaction.ClearRange(rangeValue)

	sources := make([]uuid.UUID, 0, len(incoming))
	for _, relationship := range incoming {
		sources = append(sources, relationship.SourceID)
	}

	return sources, nil
}

func relationshipRangeFailure(
	ctx context.Context,
	direction string,
	nodeID uuid.UUID,
	err error,
) error {
	wrapped := fmt.Errorf("create %s relationship range for node %s: %w", direction, nodeID, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"node.relationship.range_failed",
		slog.String("err", wrapped.Error()),
		slog.String("node_id", nodeID.String()),
	)

	return loggedSearchError{err: wrapped}
}
