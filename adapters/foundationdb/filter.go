package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// ListByProperty scans a secondary index and reads the matching node
// records.
//
// The property value selects the range of index keys.
//
//   - A query can select nodes with a priority of 2.
func (s *NodeStore) ListByProperty(
	ctx context.Context,
	orgID uuid.UUID,
	nodeType string,
	propName string,
	value json.RawMessage,
) ([]*node.Node, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.list_by_property")(&operationErr)
	nodes, operationErr := s.listByProperty(ctx, orgID, nodeType, propName, value)

	return nodes, operationErr
}

func readIndexedNodes(
	ctx context.Context,
	transaction fdb.Transaction,
	keyRange fdb.Range,
	orgID uuid.UUID,
	nodeType string,
) ([]*node.Node, error) {
	indexItems, err := transaction.GetRange(keyRange, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		wrapped := fmt.Errorf("read property index range: %w", err)

		return nil, nodeOperationFailure(ctx, "read property index", wrapped)
	}

	result := make([]*node.Node, 0, len(indexItems))
	for _, item := range indexItems {
		values, unpackErr := tuple.Unpack(stripPrefix(item.Key))
		if unpackErr != nil || len(values) < 6 {
			continue
		}

		nodeIDText, _ := values[5].(string)
		nodeID, parseErr := uuid.Parse(nodeIDText)
		if parseErr != nil {
			continue
		}

		encodedNode, readErr := transaction.Get(
			fdb.Key(nodeInstanceKey(orgID, nodeType, nodeID)),
		).Get()
		if readErr != nil {
			wrapped := fmt.Errorf("read indexed node %s: %w", nodeID, readErr)

			return nil, nodeOperationFailure(ctx, "read indexed node", wrapped)
		}

		if len(encodedNode) == 0 {
			continue
		}

		var current node.Node
		if decodeErr := json.Unmarshal(encodedNode, &current); decodeErr != nil {
			continue
		}

		result = append(result, &current)
	}

	return result, nil
}

func (s *NodeStore) listByProperty(
	ctx context.Context,
	orgID uuid.UUID,
	nodeType string,
	propName string,
	value json.RawMessage,
) ([]*node.Node, error) {
	keyRange, err := fdb.PrefixRange(
		nodeByPropertyValuePrefix(orgID, nodeType, propName, encodePropertyValue(value)),
	)
	if err != nil {
		wrapped := fmt.Errorf("create property index range: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.list_by_property_range_failed",
			slog.String("err", wrapped.Error()),
			slog.String("org_id", orgID.String()),
		)

		return nil, wrapped
	}

	var result []*node.Node
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"node.list_by_property",
		func(tr fdb.Transaction) error {
			var readErr error
			result, readErr = readIndexedNodes(ctx, tr, keyRange, orgID, nodeType)

			return readErr
		},
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return nil, err
		}

		wrapped := fmt.Errorf("fdb list by property: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.list_by_property_failed",
			slog.String("err", wrapped.Error()),
		)

		return nil, wrapped
	}

	return result, nil
}
