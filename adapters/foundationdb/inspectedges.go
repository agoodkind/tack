package foundationdb

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func queryRelationshipRows(
	transaction fdb.ReadTransaction,
	nodeID uuid.UUID,
	orgIDs []uuid.UUID,
) ([]InspectRelationshipRow, []InspectRelationshipReverseRow, error) {
	forwardRows := make([]InspectRelationshipRow, 0)
	reverseRows := make([]InspectRelationshipReverseRow, 0)

	for _, orgID := range orgIDs {
		forward, err := inspectForward(transaction, nodeID, orgID)
		if err != nil {
			return nil, nil, err
		}

		forwardRows = append(forwardRows, forward...)
		reverse, err := inspectReverse(transaction, nodeID, orgID)
		if err != nil {
			return nil, nil, err
		}

		reverseRows = append(reverseRows, reverse...)
	}

	return forwardRows, reverseRows, nil
}

func inspectForward(
	transaction fdb.ReadTransaction,
	nodeID uuid.UUID,
	orgID uuid.UUID,
) ([]InspectRelationshipRow, error) {
	var forwardRows []InspectRelationshipRow
	forwardPrefix := relationshipPrefixBySource(orgID, nodeID, "")
	forwardRange, err := fdb.PrefixRange(forwardPrefix)
	if err != nil {
		wrapped := fmt.Errorf("prefix relationship source %s: %w", nodeID, err)
		slog.Error("foundationdb.inspect_forward_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	forwardKVs, err := transaction.GetRange(forwardRange, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		wrapped := fmt.Errorf("scan relationship source %s: %w", nodeID, err)
		slog.Error("foundationdb.inspect_forward_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	for _, entry := range forwardKVs {
		fields, err := tuple.Unpack(stripPrefix(entry.Key))
		if err != nil || len(fields) != relationshipFields {
			continue
		}

		targetID, err := uuid.Parse(asString(fields, relationshipPeerIndex))
		if err != nil {
			continue
		}

		reverseValue, err := transaction.Get(
			fdb.Key(
				relationshipReverseKey(
					orgID,
					targetID,
					asString(fields, relationshipTypeIndex),
					nodeID,
				),
			),
		).Get()
		if err != nil {
			wrapped := fmt.Errorf(
				"read relationship reverse companion %s -> %s: %w",
				nodeID,
				targetID,
				err,
			)
			slog.Error("foundationdb.inspect_forward_failed", slog.Any("err", wrapped))

			return nil, wrapped
		}

		var rel node.Relationship
		if err := json.Unmarshal(entry.Value, &rel); err != nil {
			wrapped := fmt.Errorf("unmarshal relationship %s -> %s: %w", nodeID, targetID, err)
			slog.Error("foundationdb.inspect_forward_failed", slog.Any("err", wrapped))

			return nil, wrapped
		}

		forwardRows = append(
			forwardRows,
			InspectRelationshipRow{
				OrgID:             orgID,
				SourceID:          nodeID,
				RelationType:      asString(fields, relationshipTypeIndex),
				TargetID:          targetID,
				ReverseRowPresent: reverseValue != nil,
				Value:             &rel,
			},
		)
	}

	return forwardRows, nil
}

func inspectReverse(
	transaction fdb.ReadTransaction,
	nodeID uuid.UUID,
	orgID uuid.UUID,
) ([]InspectRelationshipReverseRow, error) {
	var reverseRows []InspectRelationshipReverseRow
	reversePrefix := relationshipReversePrefixByTarget(orgID, nodeID, "")
	reverseRange, err := fdb.PrefixRange(reversePrefix)
	if err != nil {
		wrapped := fmt.Errorf("prefix relationship_reverse target %s: %w", nodeID, err)
		slog.Error("foundationdb.inspect_reverse_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	reverseKVs, err := transaction.GetRange(reverseRange, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		wrapped := fmt.Errorf("scan relationship_reverse target %s: %w", nodeID, err)
		slog.Error("foundationdb.inspect_reverse_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	for _, entry := range reverseKVs {
		fields, err := tuple.Unpack(stripPrefix(entry.Key))
		if err != nil || len(fields) != relationshipFields {
			continue
		}

		sourceID, err := uuid.Parse(asString(fields, relationshipPeerIndex))
		if err != nil {
			continue
		}

		forwardValue, err := transaction.Get(
			fdb.Key(
				relationshipKey(orgID, sourceID, asString(fields, relationshipTypeIndex), nodeID),
			),
		).Get()
		if err != nil {
			wrapped := fmt.Errorf(
				"read relationship forward companion %s -> %s: %w",
				sourceID,
				nodeID,
				err,
			)
			slog.Error("foundationdb.inspect_reverse_failed", slog.Any("err", wrapped))

			return nil, wrapped
		}

		reverseRows = append(
			reverseRows,
			InspectRelationshipReverseRow{
				OrgID:             orgID,
				TargetID:          nodeID,
				RelationType:      asString(fields, relationshipTypeIndex),
				SourceID:          sourceID,
				ForwardRowPresent: forwardValue != nil,
			},
		)
	}

	return reverseRows, nil
}
