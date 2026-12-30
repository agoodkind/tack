package foundationdb

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/telemetry"
)

// Delete removes a node, its indexes, and its relationships using bounded
// FoundationDB transactions. When the node has more than maxDeleteEdgePage
// relationships in either direction, Delete drains excess edges in bounded
// page transactions before clearing the node in a final transaction.
func (s *NodeStore) Delete(ctx context.Context, orgID, nodeID uuid.UUID) (err error) {
	defer telemetry.FDBOp(ctx, "store.node.delete")(&err)
	changes, err := beginMutationAudit(ctx, orgID)
	if err != nil {
		return err
	}

	current, err := s.Get(ctx, orgID, nodeID)
	if err != nil || current == nil {
		return err
	}

	deleter := NewNodeDeleteStore(s)
	if err := deleter.drainNodeEdges(ctx, orgID, nodeID, changes); err != nil {
		return err
	}

	transactionErr := runNodeMutation(
		ctx,
		s.db,
		"node.delete",
		func(tr fdb.Transaction) error {
			changes.startAttempt()
			if _, err := s.fenceAttempt(ctx, tr, orgID, nodeID); err != nil {
				return err
			}

			if err := s.clearNode(ctx, tr, current, changes); err != nil {
				return err
			}

			return changes.append(ctx, tr)
		},
	)
	if transactionErr != nil {
		if searchFailureWasLogged(transactionErr) {
			return transactionErr
		}

		err = fmt.Errorf("delete node %s: %w", nodeID, transactionErr)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.delete_failed",
			slog.String("err", err.Error()),
			slog.String("node_id", nodeID.String()),
		)

		return err
	}

	changes.finish(ctx)

	return nil
}

// drainNodeEdges clears incoming and outgoing edges in bounded page
// transactions until at most maxDeleteEdgePage remain in each direction.
func (s *NodeDeleteStore) drainNodeEdges(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	changes *mutationAudit,
) error {
	for {
		drained := false
		err := runNodeMutation(
			ctx,
			s.nodes.db,
			"node.delete_drain_edges",
			func(tr fdb.Transaction) error {
				changes.startAttempt()
				incoming, readErr := readDeleteEdges(ctx, tr, orgID, nodeID, "", true)
				if readErr != nil {
					return readErr
				}

				outgoing, readErr := readDeleteEdges(ctx, tr, orgID, nodeID, "", false)
				if readErr != nil {
					return readErr
				}

				if len(incoming) <= maxDeleteEdgePage && len(outgoing) <= maxDeleteEdgePage {
					return nil
				}

				drained = true
				page := make([]deleteEdge, 0, maxDeleteEdgePage+maxDeleteEdgePage)
				page = append(page, incoming[:min(len(incoming), maxDeleteEdgePage)]...)
				page = append(page, outgoing[:min(len(outgoing), maxDeleteEdgePage)]...)
				if clearErr := s.clearDeleteEdges(ctx, tr, orgID, page, changes); clearErr != nil {
					return clearErr
				}

				return changes.append(ctx, tr)
			},
		)
		if err != nil {
			return err
		}

		if !drained {
			return nil
		}
	}
}

// clearNode clears the records, indexes, references, and relationships of
// current inside tr. When search work is enabled, it also schedules the
// retirement of the node's pages and access work for each node at the other
// end of a cleared relationship. It reads the stored node record and each
// stored relationship value inside tr and records each as removed in changes.
func (s *NodeStore) clearNode(
	ctx context.Context,
	tr fdb.Transaction,
	current *node.Node,
	changes *mutationAudit,
) error {
	orgID, nodeID := current.OrgID, current.ID
	encoded, err := tr.Get(fdb.Key(nodeInstanceKey(orgID, current.NodeType, nodeID))).Get()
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
			tr,
			s.clock.Now(),
			orgID,
			nodeID,
			searchChangeDeletion,
		)
		if err != nil {
			return err
		}
	}

	tr.Clear(fdb.Key(nodeInstanceKey(orgID, current.NodeType, nodeID)))
	tr.Clear(fdb.Key(nodeViewKey(orgID, current.NodeType, nodeID)))
	tr.Clear(fdb.Key(nodeResolveKey(nodeID)))
	sources, err := clearSourceRelationships(ctx, tr, orgID, nodeID, changes)
	if err != nil {
		return err
	}

	targets, err := clearTargetRelationships(ctx, tr, orgID, nodeID, changes)
	if err != nil {
		return err
	}

	if s.searchWork {
		if err := scheduleDeletedFanout(
			ctx,
			tr,
			deletion,
			append(sources, targets...),
		); err != nil {
			return err
		}
	}

	for propName, value := range current.Props {
		tr.Clear(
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

	return clearReferenceKeys(tr, orgID, nodeID)
}

// clearSourceRelationships clears every relationship from nodeID, records
// each stored value as removed in changes, and returns the target of each
// cleared relationship.
func clearSourceRelationships(
	ctx context.Context,
	tr fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	changes *mutationAudit,
) ([]uuid.UUID, error) {
	rangeValue, err := fdb.PrefixRange(relationshipPrefixBySource(orgID, nodeID, ""))
	if err != nil {
		return nil, relationshipRangeFailure(ctx, "source", nodeID, err)
	}

	items, err := tr.GetRange(rangeValue, fdb.RangeOptions{}).GetSliceWithError()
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
			tr.Clear(fdb.Key(relationshipReverseKey(orgID, targetID, relationType, nodeID)))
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

	tr.ClearRange(rangeValue)

	return targets, nil
}

// clearTargetRelationships clears every relationship to nodeID, records each
// stored value as removed in changes, and returns the source of each cleared
// relationship.
func clearTargetRelationships(
	ctx context.Context,
	tr fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	changes *mutationAudit,
) ([]uuid.UUID, error) {
	rangeValue, err := fdb.PrefixRange(relationshipReversePrefixByTarget(orgID, nodeID, ""))
	if err != nil {
		return nil, relationshipRangeFailure(ctx, "target", nodeID, err)
	}

	items, err := tr.GetRange(rangeValue, fdb.RangeOptions{}).GetSliceWithError()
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

	if err := removeRelationships(ctx, tr, incoming, changes); err != nil {
		return nil, err
	}

	tr.ClearRange(rangeValue)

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
