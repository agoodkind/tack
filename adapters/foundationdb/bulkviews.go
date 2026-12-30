package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/searchaccess"
	"goodkind.io/tack/core/telemetry"
)

// readSummaryViews issues every resolve read before it waits on any of them.
// It then waits on each resolve read in order and issues that node's view
// read after the resolve record decodes. It waits on the view reads after it
// has issued all of them.
func readSummaryViews(
	transaction fdb.Transaction,
	nodeIDs []uuid.UUID,
	views []*node.View,
) error {
	resolves := make([]fdb.FutureByteSlice, len(nodeIDs))
	for position, nodeID := range nodeIDs {
		resolves[position] = transaction.Get(fdb.Key(nodeResolveKey(nodeID)))
	}

	pending := make([]fdb.FutureByteSlice, len(nodeIDs))

	for position, future := range resolves {
		encoded, err := future.Get()
		if err != nil {
			return sessionStepError{
				operation: "read resolve record of node " + nodeIDs[position].String(),
				err:       err,
			}
		}

		if len(encoded) == 0 {
			continue
		}

		var resolved node.Resolve
		if err := json.Unmarshal(encoded, &resolved); err != nil {
			return sessionStepError{
				operation: "decode resolve record of node " + nodeIDs[position].String(),
				err:       err,
			}
		}

		pending[position] = transaction.Get(
			fdb.Key(nodeViewKey(resolved.OrgID, resolved.NodeType, nodeIDs[position])),
		)
	}

	for position, future := range pending {
		views[position] = nil
		if future == nil {
			continue
		}

		encoded, err := future.Get()
		if err != nil {
			return sessionStepError{
				operation: "read view of node " + nodeIDs[position].String(),
				err:       err,
			}
		}

		if len(encoded) == 0 {
			continue
		}

		var view node.View
		if err := json.Unmarshal(encoded, &view); err != nil {
			return sessionStepError{
				operation: "decode view of node " + nodeIDs[position].String(),
				err:       err,
			}
		}

		views[position] = &view
	}

	return nil
}

// summaryFailure wraps err with the summary operation. It also wraps
// [searchdomain.ErrEngineUnavailable] when err is FoundationDB error 1031 or
// [context.DeadlineExceeded].
func summaryFailure(ctx context.Context, err error) error {
	wrapped := fmt.Errorf("read node summaries: %w", classifySearchTimeout(err))
	if searchFailureWasLogged(err) {
		return wrapped
	}

	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.summary.read_failed",
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}

func summaryResources(nodeIDs []uuid.UUID, views []*node.View) []searchaccess.OrgNode {
	resources := make([]searchaccess.OrgNode, 0, len(nodeIDs))
	for position, nodeID := range nodeIDs {
		if views[position] != nil {
			resources = append(
				resources,
				searchaccess.OrgNode{OrgID: views[position].OrgID, NodeID: nodeID},
			)
		}
	}

	return resources
}
