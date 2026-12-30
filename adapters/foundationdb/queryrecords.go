package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// NewInspectStore returns a read-only inspector over the shared FDB handle.
//
// The inspector compares primary records with their related rows.
//
//   - A missing reverse edge leaves ReverseRowPresent false.
func NewInspectStore(db fdb.Database) *InspectStore {
	return &InspectStore{db: db}
}

// QueryNodeRecords returns every core record-family row that currently
// matches nodeID.
//
// Families without a nodeID-addressable prefix are scanned and filtered.
//
//   - An outgoing edge can have ReverseRowPresent set to false.
func (s *InspectStore) QueryNodeRecords(
	ctx context.Context,
	nodeID uuid.UUID,
) (*NodeInspectionReport, error) {
	report := &NodeInspectionReport{
		NodeID:                  nodeID,
		Resolve:                 nil,
		NodeInstances:           nil,
		NodeViews:               nil,
		PropertyIndexRows:       nil,
		Relationships:           nil,
		RelationshipReverseRows: nil,
	}
	err := readWithRetries(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if resolveBytes, readErr := transaction.Get(
				fdb.Key(nodeResolveKey(nodeID)),
			).Get(); readErr != nil {
				wrapped := fmt.Errorf("read node_resolve for %s: %w", nodeID, readErr)
				slog.ErrorContext(
					ctx,
					"foundationdb.query_node_records_failed",
					slog.Any("err", wrapped),
				)

				return wrapped
			} else if len(resolveBytes) > 0 {
				var resolve node.Resolve
				if err := json.Unmarshal(resolveBytes, &resolve); err != nil {
					wrapped := fmt.Errorf("unmarshal node_resolve for %s: %w", nodeID, err)
					slog.ErrorContext(
						ctx,
						"foundationdb.query_node_records_failed",
						slog.Any("err", wrapped),
					)

					return wrapped
				}

				report.Resolve = &resolve
			}

			instances, err := queryNodeInstances(transaction, nodeID)
			if err != nil {
				return err
			}

			report.NodeInstances = instances
			views, err := queryNodeViews(transaction, nodeID)
			if err != nil {
				return err
			}

			report.NodeViews = views
			propertyRows, err := queryPropertyRows(transaction, nodeID)
			if err != nil {
				return err
			}

			report.PropertyIndexRows = propertyRows
			orgIDs := collectOrgIDs(report)
			relRows, reverseRows, err := queryRelationshipRows(transaction, nodeID, orgIDs)
			if err != nil {
				return err
			}

			report.Relationships = relRows
			report.RelationshipReverseRows = reverseRows

			return nil
		},
	)
	if err != nil {
		return nil, nodeOperationFailure(ctx, "inspect node "+nodeID.String(), err)
	}

	sortInspectionReport(report)

	return report, nil
}
