package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
	"goodkind.io/tack/core/telemetry"
)

// maxSummaryBatch bounds the node IDs one summary operation reads.
const maxSummaryBatch = 100

// NodeSummaryStore reads current node identity from FoundationDB and
// compiles each node's current opaque access keys.
type NodeSummaryStore struct {
	db       fdb.Database
	policies *searchaccess.PolicySet
}

var _ searchdomain.SummaryReader = (*NodeSummaryStore)(nil)

// NewNodeSummaryStore creates the node summary reader.
//
// The reader uses the supplied access policies.
//
//   - The reader can request summaries for two IDs together.
func NewNodeSummaryStore(db fdb.Database, policies *searchaccess.PolicySet) *NodeSummaryStore {
	return &NodeSummaryStore{db: db, policies: policies}
}

// Summaries returns one result per requested ID in input order.
//
// One read transaction reads every view and compiles every node's current
// access keys from its current ancestry. It returns a deleted result for a
// node without a resolve record or view. A node with a hierarchy defect is
// found with no access keys, and no caller key permits it. A failed read
// returns an error.
//
//   - A request for B then A returns B before A.
func (s *NodeSummaryStore) Summaries(
	ctx context.Context,
	nodeIDs []uuid.UUID,
	maxNameBytes int,
) ([]node.SummaryResult, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_summary.read")(&operationErr)
	results, operationErr := s.summaries(ctx, nodeIDs, maxNameBytes)

	return results, operationErr
}

func (s *NodeSummaryStore) summaries(
	ctx context.Context,
	nodeIDs []uuid.UUID,
	maxNameBytes int,
) ([]node.SummaryResult, error) {
	var results []node.SummaryResult
	var err error
	if len(nodeIDs) > maxSummaryBatch || maxNameBytes < 1 {
		return nil, summaryFailure(
			ctx,
			fmt.Errorf(
				"%d node IDs or name bound %d %w",
				len(nodeIDs),
				maxNameBytes,
				errAreOutsideTheSummaryBounds,
			),
		)
	}

	views := make([]*node.View, len(nodeIDs))
	var accesses map[searchaccess.OrgNode]searchaccess.ResourceAccess
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"read node summaries",
		func(transaction fdb.Transaction) error {
			if readErr := readSummaryViews(transaction, nodeIDs, views); readErr != nil {
				return readErr
			}

			resources := summaryResources(nodeIDs, views)

			var accessErr error
			accesses, accessErr = s.policies.BatchResourceKeys(
				ctx,
				newSummaryHierarchy(transaction),
				resources,
			)
			if accessErr != nil {
				return searchReadFailure(
					ctx,
					"compile current access of the summary batch",
					accessErr,
				)
			}

			return nil
		},
	)
	if err != nil {
		return nil, summaryFailure(ctx, err)
	}

	results = make([]node.SummaryResult, 0, len(nodeIDs))
	for position, nodeID := range nodeIDs {
		view := views[position]
		if view == nil {
			results = append(
				results,
				node.SummaryResult{
					NodeID:     nodeID,
					Status:     node.SummaryDeleted,
					Summary:    node.Summary{ID: nodeID, NodeType: "", Name: ""},
					AccessKeys: nil,
				},
			)

			continue
		}

		access := accesses[searchaccess.OrgNode{OrgID: view.OrgID, NodeID: nodeID}]
		if access.Defect != nil {
			telemetry.L(ctx).ErrorContext(
				ctx,
				"search.summary.withheld",
				slog.String("node_id", nodeID.String()),
				slog.String("reason", access.Defect.Error()),
			)
		}

		summary := node.Summary{
			ID:       nodeID,
			NodeType: view.NodeType,
			Name:     node.TruncateUTF8(view.Name, maxNameBytes),
		}
		results = append(
			results,
			node.SummaryResult{
				NodeID:     nodeID,
				Status:     node.SummaryFound,
				Summary:    summary,
				AccessKeys: access.Keys,
			},
		)
	}

	return results, nil
}
